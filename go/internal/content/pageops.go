// Page operations: each write to pages as one function, which the
// browser's routes and the MCP tools share, so a page is checked, kept and
// committed the same way whichever door the write came through. An
// operation takes the user and does every check itself; a refusal is a
// *refusalError (package refusal), which the routes turn into a status or a
// dialog's message, the tools into a tool error. suffix follows a commit's message (the MCP
// tools' summary and "(MCP)"). Here the door every write goes through
// (WriteFiles) and what a write keeps first (KeepPending); the operations
// are in pageopsedit.go, pageopsrename.go, pageopsimport.go and
// pageopsundo.go.

package content

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
)

// WritablePage: the file of an existing page user may change; refused as
// missing otherwise, as a page user may not see is; the store's error
// where it couldn't say whether the page is there.
func (cn *Content) WritablePage(user access.Asker, slug string) (string, error) {
	p := ""
	if cn.CanWrite(user, slug) {
		p = cn.SafePath(slug)
	}
	there := false
	if p == "" {
		if err := cn.pathUnjudged(user, slug, slug); err != nil {
			return "", err
		}
	} else {
		var err error
		if there, err = cn.pageThere(context.Background(), slug); err != nil {
			return "", err
		}
	}
	if !there {
		return "", cn.RefuseNotWritable(user, slug, msgNoPage.With(slug))
	}
	return p, nil
}

// RefuseNotWritable: the refusal of a change to slug user may not make: a
// viewer's to a shared page says so (RefusedReadOnly), anything else
// answers as missing, with msg.
func (cn *Content) RefuseNotWritable(user access.Asker, slug string, msg said) error {
	if cn.ReadOnly(user, slug) && cn.SafePath(slug) != "" {
		return refusal.RefuseSaid(refusal.RefusedReadOnly, cn.ReadOnlyWhy(user, slug))
	}
	return refusal.RefuseSaid(refusal.RefusedNotFound, msg)
}

// FileWrites: all an operation writes of the wiki's files (WriteFiles).
type FileWrites struct {
	moves [][2]string           // files moved as they are (from, to), before anything is written
	Files []pagefiles.FileWrite // then written or taken away, in this order
	// First: what is done once the write may be made, before anything is
	// written: the text the files held uncommitted kept (keepPending), the
	// other users' drafts committed (CommitOthersDrafts).
	First func() error
	// asked: the operation asked GuidePullsRefused itself, of every state
	// its writes leave, before its first write (SetAsideOp: two writes, two
	// commits): not asked again here, against what a write before it left.
	asked bool
	// tasks: the task files landed with the files (landFiles: their
	// writes first, their stamps, the view held while placed), planned
	// under the task files' lock (TaskFiles.PlanLocked).
	tasks taskfiles.TaskLanding
	// whole: a file that isn't mayFail failing takes the operation back as
	// if it had been refused (err): the files written before it get their
	// texts back, and the moves are taken back (a move's moved pages that
	// must show their copies, moveWithLinks).
	whole bool
}

// WriteFiles is the one door every operation writes the wiki's pages
// through: a save, a restore, a delete, a rename or a folder's move with
// the links they re-point, a note appended, a tag's or a list's rename, an
// import, an undo. All the files it writes are asked at once, before any is
// written (GuidePullsRefused): one that would have the wiki's guide pull in
// a page user doesn't see and write where it is refuses the whole of it,
// with nothing written (err). Then first, then the moves (one that fails
// takes those made back, and the rest isn't done: err), then the files.
// written: the files written or taken away; failed: why one wasn't (a
// pagefiles.FileErr each), the first that isn't mayFail stopping the rest, or, for
// a write that is whole, taking back all it did (err). Zonewiki's own writes (the
// upgrade, a new wiki's home at its start) don't come through here.
func (cn *Content) WriteFiles(user access.Asker, w FileWrites) (written []string, failed, err error) {
	over, err := writesOver(w)
	if err != nil {
		return nil, nil, err
	}
	if err := cn.beforeWrites(user, w, over); err != nil {
		return nil, nil, err
	}
	defer func() { cn.ForgetGuideReadings(slices.Collect(maps.Keys(over))) }() // once written, the moves' both ends too
	var made []string                                                          // the folders the moves made, to go again when they are taken back
	moveBack := func(upto int) {
		for j := upto - 1; j >= 0; j-- { // nothing moved, as the refusals promise
			if back := atomicfile.Rename(w.moves[j][1], w.moves[j][0]); back != nil {
				oplog.Logf("moving %s back after a failed move: %v", w.moves[j][1], back)
			}
		}
		removeFolders(made)
	}
	for i, m := range w.moves {
		dirs, err := makeFolders(filepath.Dir(m[1])) // those on the way too, the deepest first
		made = append(dirs, made...)
		if err == nil {
			err = atomicfile.Rename(m[0], m[1])
		}
		if err != nil {
			moveBack(i)
			return nil, nil, err
		}
	}
	var errs []error
	var before []pagefiles.FileWrite // for a whole write: what the files it wrote held
	texts := cn.stagedTexts(w.Files)
	defer texts.drop()
	for i, f := range w.Files {
		var err error
		if f.Text == nil {
			err = removeFile(f.Path)
		} else {
			if was := heldBefore(f.Path, w.whole); was != nil {
				before = append(before, *was)
			}
			err = texts.write(i, f)
		}
		if err == nil {
			written = append(written, f.Path)
			continue
		}
		errs = append(errs, &pagefiles.FileErr{Path: f.Path, Err: err})
		if !f.MayFail && w.whole {
			back := slices.DeleteFunc(before, func(b pagefiles.FileWrite) bool { return !slices.Contains(written, b.Path) })
			_, _, _ = cn.WriteFiles(user, FileWrites{Files: back, asked: true})
			moveBack(len(w.moves))
			return nil, nil, &pagefiles.FileErr{Path: f.Path, Err: err}
		}
		if !f.MayFail {
			break
		}
	}
	return written, errors.Join(errs...), nil
}

// fileLand: a file landFiles writes: its path, the text it is to hold
// or the bytes (body, size of them: an upload's, storage.Write's Body;
// both nil: taken away), and the stamp of the read the write rests on
// (the zero Stamp: no file is to be there).
type fileLand struct {
	path string
	text *string
	body func(w io.Writer) error
	size int64
	at   storage.Stamp
	// from: the file moved to path as it is (storage.Write.From), at the
	// stamp it was read at (fromAt), path expecting at; mayFail: its
	// failure doesn't stop the rest (storage.Write.MayFail: filesLanded's
	// failed).
	from    string
	fromAt  storage.Stamp
	mayFail bool
}

// landFiles: the door of the writes the git store places itself
// (store.Landing's Writes): what WriteFiles asks first, of all files at
// once (GuidePullsRefused unless before asked it, then before.First),
// then l with files as its Writes, in their order, each with its Expect
// (at), landed in one (LandWrites): all or none. written: the files in
// place, also where the error says they are uncommitted
// (storage.ErrNotCommitted, which is pagefiles.WrittenAnyway: never
// "nothing written"); any other error (storage.ErrChanged where a file
// isn't as it was read) leaves none written. landed: each file written's
// stamp as placed, what a write after it rests on (SetAsideOp), and the
// version made.
func (cn *Content) landFiles(user access.Asker, files []fileLand, before FileWrites, l store.Landing) (written []string, landed filesLanded, err error) {
	w := FileWrites{First: before.First, asked: before.asked}
	for _, f := range files {
		if f.body == nil && f.from == "" { // an upload's bytes are no page a guide pulls in; a move is asked by its caller
			w.Files = append(w.Files, pagefiles.FileWrite{Path: f.path, Text: f.text})
		}
	}
	over, _ := writesOver(w) // no moves: nothing to read
	if err := cn.beforeWrites(user, w, over); err != nil {
		return nil, landed, err
	}
	defer func() { cn.ForgetGuideReadings(slices.Collect(maps.Keys(over))) }()
	paths := map[string]string{} // each file's path by its rel
	writes, expect := slices.Clip(before.tasks.Writes), append(slices.Clip(before.tasks.Expect), l.Expect...)
	for _, f := range files {
		w, err := cn.fileWrite(f, paths)
		if err != nil {
			return nil, landed, err
		}
		if w.From != "" {
			expect = append(expect, storage.Expect{Rel: w.From, At: f.fromAt})
		}
		writes, expect = append(writes, w), append(expect, storage.Expect{Rel: w.Rel, At: f.at})
	}
	l.Writes, l.Expect = writes, expect
	if before.tasks.Placing != nil {
		l.Placing = before.tasks.Placing
	}
	cn.PageStore() // opened, as a write may be the first thing cn does
	d, err := cn.LandWrites(context.Background(), l)
	path := func(rel string) string { // a rel of l's own Writes (a task file's) by the wiki's folder
		if p, ok := paths[rel]; ok {
			return p
		}
		return filepath.Join(cn.WikiRoot(), filepath.FromSlash(rel))
	}
	for _, rel := range d.Written {
		written = append(written, path(rel))
	}
	landed = filesLanded{at: map[string]storage.Stamp{}, version: string(d.Version), d: d}
	for rel, stamp := range d.At {
		landed.at[path(rel)] = stamp
	}
	var failed []error
	for _, f := range d.Failed {
		failed = append(failed, &pagefiles.FileErr{Path: path(f.Rel), Err: f.Err})
	}
	landed.failed = errors.Join(failed...)
	return written, landed, err
}

// fileWrite: f as the store's write (storage.Write), its rel's path
// (and its move's source's) noted in paths; an error where one is
// outside the wiki.
func (cn *Content) fileWrite(f fileLand, paths map[string]string) (storage.Write, error) {
	w := storage.Write{Text: f.text, Body: f.body, Size: f.size, MayFail: f.mayFail}
	for _, x := range []struct {
		path string
		rel  *string
	}{{f.path, &w.Rel}, {f.from, &w.From}} {
		if x.path == "" {
			continue
		}
		rel, ok := cn.WikiRel(x.path)
		if !ok || !filepath.IsLocal(rel) {
			return w, fmt.Errorf("nothing was written: %s is outside the wiki", x.path)
		}
		*x.rel = filepath.ToSlash(rel)
		paths[*x.rel] = x.path
	}
	return w, nil
}

// filesLanded: what landFiles placed: each file's stamp by its path, the
// version made ("" for none), the MayFail writes that failed (a
// pagefiles.FileErr each), and what the store returned (d).
type filesLanded struct {
	at      map[string]storage.Stamp
	version string
	failed  error
	d       storage.Landed
}

// textBatch: the texts WriteFiles writes, staged (atomicfile.StageSynced)
// where ZONE_SYNC is on (Config.Sync): file i's at i, or why it has none.
type textBatch struct {
	staged []*atomicfile.Staged
	errs   []error
}

// stagedTexts: where ZONE_SYNC is on, the texts of files (those not taken
// away) staged, all of them synced to disk, many at a time, before the
// first is under its name (textBatch.write): one wait for the disk, not
// one a file, for an import of a thousand pages. After a crash of the
// host each file is its old text or its new one whole, as with a synced
// write each, since none is under its name before its bytes are on disk;
// the write's Land syncs the folders before git commits. nil where it is
// off.
func (cn *Content) stagedTexts(files []pagefiles.FileWrite) *textBatch {
	if !cn.Cfg.Sync {
		return nil
	}
	var at []int
	var paths, texts []string
	for i, f := range files {
		if f.Text != nil {
			at, paths, texts = append(at, i), append(paths, f.Path), append(texts, *f.Text)
		}
	}
	staged, errs := atomicfile.StageSynced(paths, texts)
	b := &textBatch{staged: make([]*atomicfile.Staged, len(files)), errs: make([]error, len(files))}
	for j, i := range at {
		b.staged[i], b.errs[i] = staged[j], errs[j]
	}
	return b
}

// write: file i's text (f's) under its name: its staged temp put there,
// or, with nothing staged (ZONE_SYNC off), written.
func (b *textBatch) write(i int, f pagefiles.FileWrite) error {
	if b == nil {
		return pagefiles.WriteText(f.Path, *f.Text, false)
	}
	if b.errs[i] != nil {
		return b.errs[i]
	}
	s := b.staged[i]
	b.staged[i] = nil
	return s.Place()
}

// drop: the staged temps never put under their names (a write stopped
// before them) taken away.
func (b *textBatch) drop() {
	if b == nil {
		return
	}
	for _, s := range b.staged {
		if s != nil {
			s.Drop()
		}
	}
}

// writesOver: the texts the files of w will hold once written, nil for one
// taken away (a move's source too); an error where a moved file can't be
// read.
func writesOver(w FileWrites) (map[string]*string, error) {
	over := map[string]*string{}
	for _, m := range w.moves {
		text, err := pagefiles.ReadText(m[0])
		if err != nil {
			return nil, err
		}
		over[m[0]], over[m[1]] = nil, &text
	}
	for _, f := range w.Files {
		over[f.Path] = f.Text
	}
	return over, nil
}

// beforeWrites: what WriteFiles does before its first write: the guide's
// pulls asked of every file it writes (over), unless w asked them, then
// w.first.
func (cn *Content) beforeWrites(user access.Asker, w FileWrites, over map[string]*string) error {
	if !w.asked {
		if err := cn.GuidePullsRefused(user, over); err != nil {
			return err
		}
	}
	if w.First != nil {
		if err := w.First(); err != nil {
			return err
		}
	}
	return nil
}

// removeFolders: each of folders taken away, only when nothing else is in
// it.
func removeFolders(folders []string) {
	for _, d := range folders {
		_ = os.Remove(d) // only when nothing else is in it
	}
}

// removeFile: the file at path taken away; one not there is no error.
func removeFile(path string) error {
	err := atomicfile.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// heldBefore: for a whole write, what the file at path holds before it is
// written, as it is, its line ends too (not ReadText); nil for none.
func heldBefore(path string, whole bool) *pagefiles.FileWrite {
	if was, rerr := os.ReadFile(path); whole && rerr == nil {
		raw := string(was)
		return &pagefiles.FileWrite{Path: path, Text: &raw}
	}
	return nil
}

// uncommitted: the files the history calls unversioned (undoLookups); nil
// asks the history for each (isUnversioned).
type uncommitted map[string]bool

func (u uncommitted) has(cn *Content, rel, path string) (bool, error) {
	if u == nil {
		held, err := cn.IsUncommitted(path)
		if err != nil {
			return false, pendingUnknown(err)
		}
		return held, nil
	}
	return u[rel], nil
}

// keepPending: before a write that replaces or removes the page at path,
// what it holds uncommitted (an auto-save left, an edit on disk) is
// committed first by whoever wrote it ("Save <slug>"; Zonewiki if not known),
// the writer's own draft too: so the write never loses text that was never
// in git, and its own commit holds only its change. True when it did.
// (A write that continues the text, an auto-save or a checkbox, commits
// only another user's draft: commitOthersDraft.) A commit that fails
// stops the write: the text would be lost; so does a page the store
// couldn't say is there.
func (cn *Content) KeepPending(path, slug string) (bool, error) {
	if path == "" {
		return false, nil
	}
	rel, ok := cn.WikiRel(path)
	if !ok || !filepath.IsLocal(rel) {
		return false, pagefiles.WriteFailed("nothing was changed: "+slug+" couldn't be looked up", errors.New("not a page's path"))
	}
	if there, err := cn.pageThere(context.Background(), strings.TrimSuffix(rel, ".md")); err != nil || !there {
		return false, err
	}
	if files, err := cn.unversionedFiles(context.Background(), storage.UnversionedAsk{Rel: rel}); err != nil || len(files) == 0 {
		return false, pendingUnknown(err)
	}
	if err := cn.commitThere(cn.commitAuthorOf(path, ""), commitwords.PageSaved.Say(slug), path); err != nil {
		return false, pagefiles.WriteFailed(fmt.Sprintf("nothing was changed: %s has text not in git yet, which couldn't be committed first", slug), err)
	}
	return true, nil
}

// pendingUnknown: the refusal of a write where git couldn't say which
// pages hold text not in git yet (err; nil: none), its words in the log
// alone: git status reads the whole wiki, so they may name any file of it.
func pendingUnknown(err error) error {
	if err == nil {
		return nil
	}
	oplog.Logf("which pages have text not in git yet: %v", err)
	return pagefiles.WriteFailed("nothing was changed: which pages have text not in git yet couldn't be read", errors.New("see Zonewiki's log"))
}

// ErrOrElse: err, or other when there is none.
func ErrOrElse(err, other error) error {
	if err != nil {
		return err
	}
	return other
}

// KeepPendingPages: keepPending for a write to many pages: those with
// uncommitted changes are committed first, one commit per author, as
// "Save <what>". Returns how many were; a commit that fails stops the
// write, and so does a git that can't say which are pending: the write's
// own commit would take their text as its author's.
func (cn *Content) KeepPendingPages(paths []string, what string) (int, error) {
	files, err := cn.unversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Whole()})
	if err != nil {
		return 0, pendingUnknown(err)
	}
	pending := map[string]bool{}
	for _, f := range files {
		pending[filepath.Join(cn.Cfg.Data, f.Rel)] = true
	}
	// One commit per author, in the order they first come.
	var authors []string
	byAuthor := map[string][]string{}
	n := 0
	for _, p := range paths {
		if pending[p] {
			a := cn.commitAuthorOf(p, "")
			if byAuthor[a] == nil {
				authors = append(authors, a)
			}
			byAuthor[a] = append(byAuthor[a], p)
			n++
		}
	}
	for _, a := range authors {
		if err := cn.commitThere(a, commitwords.PageSaved.Say(what), byAuthor[a]...); err != nil {
			return 0, pagefiles.WriteFailed("nothing was changed: pages with text not in git yet couldn't be committed first", err)
		}
	}
	return n, nil
}

// PendingNote: what a tool's answer says when keepPending committed text
// the user may still be editing.
func PendingNote(slug string, kept bool) string {
	if !kept {
		return ""
	}
	return "\nNote: " + slug + " had changes that weren't committed yet (the user may be editing it " +
		"in the browser); they were committed first, as \"Save " + slug + "\", and kept."
}

// PendingPagesNote: PendingNote for KeepPendingPages.
func PendingPagesNote(n int, what string) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("\nNote: %d of the pages had changes that weren't committed yet (the user may be "+
		"editing them in the browser); they were committed first, as \"Save %s\", and kept.", n, what)
}

// EnsurePrivateHome makes the home of user's private space name (their
// personal space's for "") when it is missing (committed in their name),
// with PrivateHomeText or PrivateSpaceHomeText; returns its slug, "" where they have no such space.
func (cn *Content) EnsurePrivateHome(user access.Asker, name string) (string, error) {
	slug := cn.PrivateSpaceHome(user, name)
	if slug == "" {
		return "", nil
	}
	p := cn.SafePath(slug)
	if p == "" {
		// A file where the home's folder would be is no home made: said
		// (pathUnjudged), not the slug of a page that isn't there.
		if err := cn.pathUnjudged(user, slug, slug); err != nil {
			return "", err
		}
		return slug, nil
	}
	text := access.PrivateHomeText
	if name != "" {
		text = access.PrivateSpaceHomeText(cn.PrivateSpaceTitle(user, name))
	}
	err := cn.EnsureHomeOp(user, slug, text)
	if err != nil && !pagefiles.WrittenAnyway(err) {
		return "", err
	}
	return slug, err
}

// MakeHomeOp makes the page slug, a home (a space's, the wiki's, an
// import's), with text where it isn't there, committed in user's name
// ("Create <slug>"); one there is left as it is. Whose home it is, and
// whether user may make it, is asked by the caller. Whether it is there
// is asked of the store, a look it can't make refusing it (never "not
// there"); a page made after the look is not written over (the write's
// zero Expect: landPage refuses it as there). made: it was written,
// also where the error says it is not committed.
func (cn *Content) MakeHomeOp(user access.Asker, slug, text string) (made bool, err error) {
	return cn.makeHomeIn(user, slug, text, cn.PageStore(), false)
}

// EnsureHomeOp: MakeHomeOp for a visit that opens the home after it (a
// private space's, a made space's): a home made by hand after the look
// is the home to open, no refusal (it is never written over).
func (cn *Content) EnsureHomeOp(user access.Asker, slug, text string) error {
	_, err := cn.makeHomeIn(user, slug, text, cn.PageStore(), true)
	return err
}

// makeHomeIn: MakeHomeOp, whether the home is there asked of pages (the
// wiki's PageStore; another only in a test, to look otherwise); ensure:
// EnsureHomeOp's.
func (cn *Content) makeHomeIn(user access.Asker, slug, text string, pages storage.Pages, ensure bool) (made bool, err error) {
	file := cn.SafePath(slug)
	if file == "" {
		return false, cn.unsafeRefusal(user, slug)
	}
	if there, err := storage.Exists(context.Background(), pages, path.Clean(slug)); err != nil || there {
		return false, err
	}
	_, err = cn.landPage(user, slug, fileLand{path: file, text: &text}, FileWrites{}, commitwords.PageCreated.Say(slug), doorBrowser, false)
	if r, ok := refusal.RefusalOf(err); ok && ensure && r.Kind == refusal.RefusedExists {
		return false, nil // made meanwhile: the home to open
	}
	if err != nil && !pagefiles.WrittenAnyway(err) {
		return false, err
	}
	cn.Added(int64(len(text)))
	return true, err
}
