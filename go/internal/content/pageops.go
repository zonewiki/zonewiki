// Page operations: each write to pages as one function, which the
// browser's routes and the MCP tools share, so a page is checked, kept and
// committed the same way whichever door the write came through. An
// operation takes the user and does every check itself; a refusal is a
// *refusalError (package refusal), which the routes turn into a status or a
// dialog's message, the tools into a tool error. suffix follows a commit's message (the MCP
// tools' summary and "(MCP)").

package content

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/mdimport"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// WritablePage: the file of an existing page user may change; refused as
// missing otherwise, as a page user may not see is.
func (cn *Content) WritablePage(user access.Asker, slug string) (string, error) {
	p := ""
	if cn.CanWrite(user, slug) {
		p = cn.SafePath(slug)
	}
	if p == "" || !pagefiles.Exists(p) {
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

// WriteFile: WriteFiles of one file, path, to hold text (nil: taken away),
// first done before it: an error when it isn't written.
func (cn *Content) WriteFile(user access.Asker, path string, text *string, first func() error) error {
	_, failed, err := cn.WriteFiles(user, FileWrites{Files: []pagefiles.FileWrite{{Path: path, Text: text}}, First: first})
	return errors.Join(err, failed)
}

// DeletePageOp deletes the page, what it held uncommitted committed first
// (keepPending: Deleted Pages brings back its last text). kept: it did.
func (cn *Content) DeletePageOp(user access.Asker, slug, suffix string) (kept bool, err error) {
	path, err := cn.WritablePage(user, slug)
	if err != nil {
		return false, err
	}
	if cn.IsProtected(slug) {
		return false, refusal.RefuseAs(refusal.RefusedProtected, msgPageHomeNotDeleted, slug)
	}
	keep := func() (err error) {
		kept, err = cn.KeepPending(path, slug)
		return err
	}
	if err := cn.WriteFile(user, path, nil, keep); err != nil {
		return kept, err
	}
	cn.ForgetUsage()
	_, err = cn.Land(store.Landing{User: user.Name, Message: commitwords.PageDeleted.Say(slug) + suffix, Paths: []string{path}})
	return kept, pagefiles.NotCommitted(err)
}

// RestorePageOp writes the page's text as of version sha (a commit in its
// log, PageLog, and no other: one from before the page came into its
// space answers as one it never had; a deleted page comes back from the
// version before its deletion), what it held uncommitted committed
// first. old: its text before, nil when it was deleted.
func (cn *Content) RestorePageOp(user access.Asker, slug, sha, suffix string) (old *string, kept bool, err error) {
	if !cn.Cfg.GitEnabled {
		return nil, false, refusal.RefuseAs(refusal.RefusedNotFound, msgPageNoHistory)
	}
	path := ""
	if cn.CanWrite(user, slug) {
		path = cn.SafePath(slug)
	}
	if path == "" {
		return nil, false, cn.RefuseNotWritable(user, slug, msgNoPage.With(slug))
	}
	short := mdtext.RunePrefix(sha, 7)
	log, err := cn.PageLog(user, path)
	if err != nil {
		return nil, false, err
	}
	content, deleted, ok := cn.VersionText(path, log, sha)
	if !ok || deleted {
		return nil, false, refusal.RefuseAs(refusal.RefusedNotFound, msgPageVersionHasNoText, short, slug)
	}
	return cn.restoreText(user, path, slug, content, short, suffix)
}

// RestoreDeletedOp brings back the page slug that the commit sha took out
// of its place, as it was last (DeletedVersion): Deleted Pages' Restore,
// for a page that is gone, which its history may no longer reach (a page
// renamed to its name since follows its own past). Refused as
// RestorePageOp refuses, for who may not write there, for a commit that
// took no page of that name away, and while a page is at the name (its
// History restores a version of it).
func (cn *Content) RestoreDeletedOp(user access.Asker, slug, sha, suffix string) (kept bool, err error) {
	if !cn.Cfg.GitEnabled {
		return false, refusal.RefuseAs(refusal.RefusedNotFound, msgPageNoHistory)
	}
	path := ""
	if cn.CanWrite(user, slug) {
		path = cn.SafePath(slug)
	}
	if path == "" {
		return false, cn.RefuseNotWritable(user, slug, msgNoPage.With(slug))
	}
	if pagefiles.Exists(path) {
		return false, refusal.RefuseAs(refusal.RefusedExists, msgPageExists, slug)
	}
	version, content, ok := cn.DeletedVersion(user, slug, sha)
	if !ok {
		return false, refusal.RefuseAs(refusal.RefusedNotFound, msgPageVersionHasNoText, mdtext.RunePrefix(sha, 7), slug)
	}
	_, kept, err = cn.restoreText(user, path, slug, content, mdtext.RunePrefix(version, 7), suffix)
	return kept, err
}

// restoreText writes content, the version short of the page slug (its
// file path), as user's restore: RestorePageOp's write.
func (cn *Content) restoreText(user access.Asker, path, slug, content, short, suffix string) (old *string, kept bool, err error) {
	if old, err = pagefiles.CurrentText(path); err != nil {
		return nil, false, err
	}
	if old != nil && *old == content {
		return old, false, refusal.RefuseAs(refusal.RefusedUnchanged, msgPageAlreadyVersion, slug, short)
	}
	keep := func() (err error) {
		kept, err = cn.KeepPending(path, slug)
		return err
	}
	if err := cn.WriteFile(user, path, &content, keep); err != nil {
		return old, kept, err
	}
	_, err = cn.Land(store.Landing{User: user.Name, Message: commitwords.PageRestored.Say(slug, short) + suffix, Paths: []string{path}})
	return old, kept, pagefiles.NotCommitted(err)
}

// CreatePageOp makes the page slug with content; refused when it
// exists, or can't be made there by user (another user's folder answers
// as missing): WritePagesOp with one new page.
func (cn *Content) CreatePageOp(user access.Asker, slug, content, suffix string) error {
	_, err := cn.WritePagesOp(user, PagesWrite{
		Pages:   []PageWrite{{Slug: slug, Text: content, IsNew: true}},
		Message: commitwords.PageCreated.Say(slug) + suffix,
	})
	return err
}

// PageNewText: a page and the text it is to hold (ReplacePagesOp).
type PageNewText struct{ Slug, Text string }

// ReplacePagesOp writes each page's new text, all in one commit message:
// WritePagesOp with pages that are all there already. what names the
// pages in the note about text kept first (KeepPendingPages). Returns how
// many pages had text kept.
func (cn *Content) ReplacePagesOp(user access.Asker, pages []PageNewText, message, what string) (kept int, err error) {
	w := PagesWrite{Message: message, What: what}
	for _, p := range pages {
		w.Pages = append(w.Pages, PageWrite{Slug: p.Slug, Text: p.Text})
	}
	return cn.WritePagesOp(user, w)
}

// PageWrite: a page WritePagesOp writes, the text it is to hold, and
// whether it is to be new (not there yet) or there already.
type PageWrite struct {
	Slug, Text string
	IsNew      bool
}

// PagesWrite: what WritePagesOp writes, in one commit.
type PagesWrite struct {
	Pages   []PageWrite
	Message string   // the commit's message, its suffix included
	What    string   // names the pages in "Save <what>", the commit of text kept first
	also    []string // other files to commit along, written by the caller (an import's uploads)
	quiet   bool     // who the pages name is told nothing (mentions.go): an import's text was written elsewhere
}

// WritePagesOp writes pages, each new or there already, in one commit:
// the rules of making and of replacing a page, said once. A new page must
// have a path (SafePath), be user's to write (CanWrite) and not be there
// yet; one there already must be user's to write (WritablePage). One page
// that isn't as it was said to be, or is named twice, refuses the whole of
// it, with nothing written; so does a wiki without room for the new pages'
// text (CheckRoom; replacing a page's text never asks). What the pages
// there already held uncommitted is committed first (KeepPendingPages:
// what, as the note about it names the pages), so the commit holds only
// this write; also's files go into it too. Returns how many pages had text
// kept.
func (cn *Content) WritePagesOp(user access.Asker, w PagesWrite) (kept int, err error) {
	paths := make([]string, len(w.Pages))
	var there []string
	var room int64
	seen := map[string]bool{}
	for i, p := range w.Pages {
		if p.IsNew {
			path := cn.SafePath(p.Slug)
			switch {
			case path == "":
				return 0, pagefiles.UnsafeRefusal(p.Slug, false)
			case !cn.CanWrite(user, p.Slug):
				return 0, cn.RefuseNotWritable(user, p.Slug, msgPageFolderNotYours.With(p.Slug, cn.NotYoursFolder(p.Slug)))
			case pagefiles.Exists(path):
				return 0, refusal.RefuseAs(refusal.RefusedExists, msgPageExists, p.Slug)
			}
			paths[i] = path
			room += int64(len(p.Text))
		} else {
			path, err := cn.WritablePage(user, p.Slug)
			if err != nil {
				return 0, err
			}
			paths[i] = path
			there = append(there, path)
		}
		if seen[paths[i]] {
			return 0, refusal.Refuse(msgPageNamedTwice, p.Slug)
		}
		seen[paths[i]] = true
	}
	if err := cn.CheckRoom(room); err != nil {
		return 0, err
	}
	files := make([]pagefiles.FileWrite, len(w.Pages))
	for i := range w.Pages {
		files[i] = pagefiles.FileWrite{Path: paths[i], Text: &w.Pages[i].Text}
	}
	keep := func() (err error) {
		if len(there) > 0 {
			kept, err = cn.KeepPendingPages(there, w.What)
		}
		return err
	}
	written, failed, err := cn.WriteFiles(user, FileWrites{Files: files, First: keep})
	for i, p := range w.Pages {
		if p.IsNew && slices.Contains(written, paths[i]) {
			cn.Added(int64(len(p.Text)))
		}
	}
	if err = errors.Join(err, failed); err != nil {
		return kept, err
	}
	_, err = cn.Land(store.Landing{User: user.Name, Message: w.Message, Paths: append(paths, w.also...), Quiet: w.quiet})
	return kept, pagefiles.NotCommitted(err)
}

// SetAsideOp: the editor's text mine, which lost to theirs (what the page
// holds: a conflict's Reload theirs), is committed as user's and the page
// put back as it is, so what was typed is in the page's history and not
// lost: two commits, "Set aside an edit of <slug>" and "Reload <slug>".
// What the page held that was never in git is committed first. Both
// writes are asked as one, before the first (GuidePullsRefused, of each
// text against the page as it is now), so a refusal leaves nothing
// committed, and putting back what the page held is never refused for the
// text set aside before it. A commit that fails stops it there: putting
// theirs back would lose the text.
func (cn *Content) SetAsideOp(user access.Asker, slug, mine, theirs string) error {
	path, err := cn.WritablePage(user, slug)
	if err != nil {
		return err
	}
	for _, text := range []*string{&mine, &theirs} {
		if err := cn.GuidePullsRefused(user, map[string]*string{path: text}); err != nil {
			return err
		}
	}
	keep := func() error {
		_, err := cn.KeepPending(path, slug)
		return err
	}
	write := func(text *string, first func() error) error {
		_, failed, err := cn.WriteFiles(user, FileWrites{Files: []pagefiles.FileWrite{{Path: path, Text: text}}, First: first, asked: true})
		return errors.Join(err, failed)
	}
	if err := write(&mine, keep); err != nil {
		return err
	}
	if _, err := cn.Land(store.Landing{User: user.Name, Message: commitwords.PageSetAside.Say(slug), Paths: []string{path}}); err != nil {
		return err
	}
	if err := write(&theirs, nil); err != nil {
		return err
	}
	if _, err := cn.Land(store.Landing{User: user.Name, Message: commitwords.PageReloaded.Say(slug), Paths: []string{path}}); err != nil {
		return err
	}
	cn.DropDraft(user.Name, path)
	return nil
}

// KeepMineOp: the editor's Keep mine after a conflict: whatever the page
// holds is replaced, but never what was never in git, which is committed
// first (keepPending), once the write may be made; then the text is the
// user's draft, as any save (WriteDraft).
func (cn *Content) KeepMineOp(user access.Asker, slug, path string, current *string, text string) error {
	keep := func() error {
		_, err := cn.KeepPending(path, slug)
		return err
	}
	return cn.writeDraft(user, slug, path, current, text, false, keep)
}

// LinkNewOp: the page slug, which isn't there yet and would be a shared one,
// is to be made in the folder of the page on instead (on: one of user's
// private pages, or a page of a group they are in, with a link to slug: the
// link that led to the new page's editor). Every link to slug on that page
// points at the page in the folder from now (one commit); the page itself
// is made when its editor first saves. Returns that page's slug.
func (cn *Content) LinkNewOp(user access.Asker, on, slug string) (target string, err error) {
	on, slug = mdtext.ToSlug(on), mdtext.ToSlug(slug)
	p := cn.PlaceOf(on)
	if on == "" || slug == "" || !cn.CanSee(user, on) || p.Shared() {
		return "", refusal.RefuseAs(refusal.RefusedNotFound, msgNoPage, on)
	}
	if target, _ = cn.SharedNewOffer(user, slug, access.NewFrom(p)); target == "" {
		return "", refusal.Refuse(msgPageNothingToMake)
	}
	if !cn.CanWrite(user, target) {
		return "", cn.RefuseNotWritable(user, target, msgNoPage.With(target))
	}
	return target, cn.pointLinksOp(user, on, slug, target)
}

// RelinkOp: the missing page slug, opened from a link on the page on, was
// meant to be target, a page of the same name user sees elsewhere
// (SameNamePages: the editor's Did you mean). Every link to slug on that
// page points at target from now (one commit).
func (cn *Content) RelinkOp(rq *Req, on, slug, target string) error {
	on, slug, target = mdtext.ToSlug(on), mdtext.ToSlug(slug), mdtext.ToSlug(target)
	if on == "" || slug == "" || !cn.CanSee(rq.User, on) {
		return refusal.RefuseAs(refusal.RefusedNotFound, msgNoPage, on)
	}
	if p := cn.SafePath(slug); p == "" || pagefiles.Exists(p) || !slices.Contains(cn.SameNamePages(rq, slug, MaxSameName), target) {
		return refusal.Refuse(msgPageNotLookedFor, target, slug)
	}
	return cn.pointLinksOp(rq.User, on, slug, target)
}

// MaxSameName: how many pages of a missing page's name the editor offers.
const MaxSameName = 5

// pointLinksOp: every link to slug on the page on points at target from now,
// in one commit "Link to <target> on <on>". A link keeps its words:
// [[Garden]] reads Garden, not the new path. Refused when on has no link
// to slug.
func (cn *Content) pointLinksOp(user access.Asker, on, slug, target string) error {
	_, _, _, err := cn.ChangePageOp(user, on, "Link to "+target+" on", "", func(old string) (string, error) {
		masked, stash := mdtext.MaskCode(old)
		masked = mdtext.WikilinkRE.ReplaceAllStringFunc(masked, func(m string) string {
			l := mdtext.ParseWikilink(m)
			if page := strings.TrimSpace(l.Page); !l.HasLabel && !l.HasSection && mdtext.ToSlug(page) == slug {
				l.Label, l.HasLabel = page, true
				return l.String()
			}
			return m
		})
		text := cn.RewritePageLinks(mdtext.UnmaskCode(masked, stash), slug, target, on, "")
		if text == old {
			return "", refusal.Refuse(msgPageNoLinkTo, on, slug)
		}
		return text, nil
	})
	return err
}

// WriteDraft writes the editor's text to the page (current: what it holds,
// nil for none; the same text isn't written again): an auto-save or a
// ticked checkbox stays a draft, not committed; Done's save (commit)
// commits it as "Update <slug>", also when only the file was dirty.
// Either continues the writer's text, so only another user's draft there
// is committed first (commitOthersDraft), not the writer's own. A page's
// first save makes it, so it needs room (CheckRoom); an edit never does.
func (cn *Content) WriteDraft(user access.Asker, slug, path string, current *string, text string, commit bool) error {
	return cn.writeDraft(user, slug, path, current, text, commit, nil)
}

// writeDraft: WriteDraft, first done (where not nil) once the write may be
// made, before another user's draft is committed.
func (cn *Content) writeDraft(user access.Asker, slug, path string, current *string, text string, commit bool, first func() error) error {
	if !cn.CanWrite(user, slug) || cn.SafePath(slug) != path {
		return cn.RefuseNotWritable(user, slug, msgNoPage.With(slug))
	}
	if current == nil {
		if err := cn.CheckRoom(int64(len(text))); err != nil {
			return err
		}
	}
	others := func() error {
		if first != nil {
			if err := first(); err != nil {
				return err
			}
		}
		return cn.CommitOthersDraft(user, slug, path)
	}
	if current == nil || *current != text {
		if err := cn.WriteFile(user, path, &text, others); err != nil {
			return err
		}
		if current == nil {
			cn.Added(int64(len(text)))
		}
	} else if err := others(); err != nil {
		return err
	}
	if commit {
		_, err := cn.Land(store.Landing{User: user.Name, Message: commitwords.PageUpdated.Say(slug), Paths: []string{path}})
		return pagefiles.NotCommitted(err)
	} else {
		cn.NoteDraft(path, user.Name)
	}
	return nil
}

// ChangePageOp writes the page's text as change makes it from the text it
// has, in one commit "<action> <slug><suffix>"; what it held uncommitted is
// committed first (keepPending), so the commit holds only this change. A
// refusal from change leaves everything as it was. Returns the text before
// and after.
func (cn *Content) ChangePageOp(user access.Asker, slug, action, suffix string, change func(old string) (string, error)) (old, text string, kept bool, err error) {
	path, err := cn.WritablePage(user, slug)
	if err != nil {
		return "", "", false, err
	}
	if old, err = pagefiles.ReadText(path); err != nil {
		return "", "", false, err
	}
	if text, err = change(old); err != nil {
		return old, "", false, err
	}
	keep := func() (err error) {
		kept, err = cn.KeepPending(path, slug)
		return err
	}
	if err := cn.WriteFile(user, path, &text, keep); err != nil {
		return old, text, kept, err
	}
	_, err = cn.Land(store.Landing{User: user.Name, Message: action + " " + slug + suffix, Paths: []string{path}})
	return old, text, kept, pagefiles.NotCommitted(err)
}

// CheckRename: why user can't rename slug to newSlug, if not; else the
// files of both. The MCP tool asks it before it asks for the guides. yes:
// the digest of the question of a move to another space the door put and
// was told yes to, "" for none (checkReaders).
func (cn *Content) CheckRename(user access.Asker, slug, newSlug, yes string) (path, newPath string, err error) {
	if path, err = cn.WritablePage(user, slug); err != nil {
		return "", "", err
	}
	switch newPath = cn.SafePath(newSlug); {
	case cn.IsProtected(slug):
		err = refusal.RefuseAs(refusal.RefusedProtected, msgPageHomeNotRenamed, slug)
	case newSlug == slug:
		err = refusal.RefuseAs(refusal.RefusedUnchanged, msgPageAlreadyCalled, slug)
	default:
		err = cn.checkTarget(user, slug, newSlug, yes)
	}
	return path, newPath, err
}

// checkTarget: why the page slug, which user may write (the door asked),
// can't move to newSlug, a new name for it, if not: a folder Zonewiki
// skips, a place user doesn't write in (another user's personal space, a
// made space they aren't in, which says nothing of whether there is such a
// space, a guide's name not theirs to write), a page there already, or a
// move to another space the door hasn't asked about yet (checkReaders: an
// AskError then).
func (cn *Content) checkTarget(user access.Asker, slug, newSlug, yes string) error {
	newPath := cn.SafePath(newSlug)
	switch {
	case newPath == "":
		return pagefiles.UnsafeRefusal(newSlug, false)
	case cn.ReadOnly(user, newSlug):
		return refusal.RefuseSaid(refusal.RefusedReadOnly, cn.ReadOnlyWhy(user, newSlug))
	case !cn.CanWrite(user, newSlug):
		return refusal.Refuse(msgPageFolderNotYours, newSlug, cn.NotYoursFolder(newSlug))
	case pagefiles.Exists(newPath):
		return refusal.RefuseAs(refusal.RefusedExists, msgPageExists, newSlug)
	}
	if err := cn.MovePullsRefused(user, map[string]string{slug: newSlug}); err != nil {
		return err
	}
	if err := cn.UploadsRefused(map[string]string{slug: newSlug}); err != nil {
		return err
	}
	return cn.checkReaders(map[string]string{slug: newSlug}, yes)
}

// RenamePageOp renames the page, links to it following (movePage); what
// it held uncommitted is committed first, once the rename may be made, so
// the rename's commit only moves it and a refused one commits nothing. changed: the files whose links were re-pointed, of those user
// sees (the links on everyone's pages follow, but what user is told of
// counts nothing they may not see).
func (cn *Content) RenamePageOp(user access.Asker, slug, newSlug, suffix, yes string) (changed []string, kept bool, err error) {
	path, newPath, err := cn.CheckRename(user, slug, newSlug, yes)
	if err != nil {
		return nil, false, err
	}
	keep := func() (err error) {
		kept, err = cn.KeepPending(path, slug)
		return err
	}
	changed, err = cn.movePage(user, path, newPath, slug, newSlug, commitwords.PageRenamed.Say(slug, newSlug)+suffix, keep)
	return cn.SeenFiles(user, changed), kept, err
}

// CheckFolderMove: why user can't move folder to newFolder, if not; else
// the files of the pages in it. A space's own folder or one above it
// (SpaceTop) isn't moved: Move folder… doesn't offer it, and rename_page
// is refused it here (folderTopRefused). Then CheckFolderPages.
func (cn *Content) CheckFolderMove(user access.Asker, folder, newFolder, yes string) ([]string, error) {
	if cn.SpaceTop(user, folder) {
		return nil, cn.folderTopRefused(user, folder)
	}
	return cn.CheckFolderPages(user, folder, newFolder, yes)
}

// folderTopRefused: why the folder, a space's own or one above it
// (SpaceTop), isn't moved: user's own private space's says what moves it.
func (cn *Content) folderTopRefused(user access.Asker, folder string) error {
	if !access.SpaceTopByName(folder) {
		return refusal.Refuse(msgFolderPrivateTop, folder)
	}
	return refusal.Refuse(msgFolderSpaceTop, folder)
}

// CheckFolderPages: CheckFolderMove of a folder that isn't a space's own:
// why not, if not; else the files of the pages. Each page is asked where
// it is and where it lands (CanWrite of both; one of a place they see but don't write, a space
// they read alone, refused as that place says: ReadOnlyWhy); a move to
// another space is asked once for them all (checkReaders, yes as for
// CheckRename).
func (cn *Content) CheckFolderPages(user access.Asker, folder, newFolder, yes string) ([]string, error) {
	switch {
	case newFolder == folder:
		return nil, refusal.RefuseAs(refusal.RefusedUnchanged, msgFolderAlreadyCalled, folder)
	case strings.HasPrefix(newFolder, folder+"/"):
		return nil, refusal.Refuse(msgFolderIntoItself, folder)
	case cn.SafePath(newFolder+"/page") == "":
		return nil, pagefiles.UnsafeRefusal(newFolder, true)
	case cn.SafePath(folder+"/page") == "":
		return nil, refusal.RefuseAs(refusal.RefusedNotFound, msgNoFolder, folder) // a name with a line break, as SafePath
	}
	var paths, taken []string
	moved, hidden := map[string]string{}, false
	for _, p := range cn.SortedPages() {
		if !strings.HasPrefix(p.Slug, folder+"/") {
			continue
		}
		// A page user doesn't see is no page to them: a folder of a space
		// they aren't in is refused as one that isn't there.
		if !cn.CanSee(user, p.Slug) {
			hidden = true
			continue
		}
		n := newFolder + p.Slug[len(folder):]
		for _, s := range []string{p.Slug, n} {
			// One they see and may not change says why (a space they read
			// alone); anywhere else the refusal names no place.
			if cn.ReadOnly(user, s) && cn.SafePath(s) != "" {
				return nil, refusal.RefuseSaid(refusal.RefusedReadOnly, cn.ReadOnlyWhy(user, s))
			} else if !cn.CanWrite(user, s) {
				return nil, refusal.Refuse(MsgFolderMoveNotYours, folder)
			}
		}
		np := cn.SafePath(n)
		if np == "" {
			return nil, refusal.Refuse(msgFolderMoveCantBePage, n)
		}
		if pagefiles.Exists(np) {
			taken = append(taken, n)
		}
		paths = append(paths, p.Path)
		moved[p.Slug] = n
	}
	switch {
	case len(paths) == 0:
		return nil, refusal.RefuseAs(refusal.RefusedNotFound, msgNoFolder, folder)
	case hidden:
		// spaces/ itself, say: it holds the spaces of others too.
		return nil, refusal.Refuse(MsgFolderMoveNotYours, folder)
	}
	if len(taken) > 0 {
		return nil, refusal.RefuseAs(refusal.RefusedExists, msgFolderMovePagesExist, strings.Join(taken, ", "))
	}
	if err := cn.MovePullsRefused(user, moved); err != nil {
		return nil, err
	}
	if err := cn.UploadsRefused(moved); err != nil {
		return nil, err
	}
	if err := cn.checkReaders(moved, yes); err != nil {
		if pe, ok := refusal.RefusalOf(err); ok {
			return nil, refusal.Refuse(msgFolderNothingMoved, pe)
		}
		return nil, err
	}
	return paths, nil
}

// MoveFolderOp moves every page in the folder, links following, in one
// commit (MoveFolder); what they held uncommitted is committed first, once
// the move may be made.
// Returns the (slug, new slug) moves, the files whose links changed of
// those user sees (as RenamePageOp), and how many pages had text kept.
func (cn *Content) MoveFolderOp(user access.Asker, folder, newFolder, suffix, yes string) (moves [][2]string, changed []string, kept int, err error) {
	paths, err := cn.CheckFolderMove(user, folder, newFolder, yes)
	if err != nil {
		return nil, nil, 0, err
	}
	return cn.MoveFolderPages(user, folder, newFolder, suffix, paths)
}

// MoveFolderPages: MoveFolderOp of the pages' files (paths) its check gave.
func (cn *Content) MoveFolderPages(user access.Asker, folder, newFolder, suffix string, paths []string) (moves [][2]string, changed []string, kept int, err error) {
	keep := func() (err error) {
		kept, err = cn.KeepPendingPages(paths, folder+"/")
		return err
	}
	moves, changed, err = cn.MoveFolder(user, folder, newFolder, commitwords.FolderMoved.Say(folder, newFolder)+suffix, keep)
	return moves, cn.SeenFiles(user, changed), kept, err
}

// tagPlan: what renaming a tag would change.
type tagPlan struct {
	Old, name string // old lowercase, name as it will be written
	merges    bool   // the new name is in use (the two become one)
	owners    []access.Owner
	pages     []tagPage
}

// tagPage: a page whose text the rename changes.
type tagPage struct {
	pagefiles.PageFile
	text string
}

// VisibleSlugs: the pages of the plan user may see.
func (p *tagPlan) VisibleSlugs(cn *Content, user access.Asker) []string {
	var out []string
	for _, page := range p.pages {
		if cn.CanSee(user, page.Slug) {
			out = append(out, page.Slug)
		}
	}
	return out
}

// tagChange: a task's tags, title and description with the tag renamed;
// changed: any differs.
func tagChange(t *access.Task, old, name string) (changed bool) {
	tags, tagged := tasklogic.RenamedTags(t.Tags, old, name)
	t.Tags, changed = tags, tagged
	for _, field := range []*string{&t.Title, &t.Description} {
		if n := tasksyntax.RenameTagInText(*field, old, name); n != *field {
			*field, changed = n, true
		}
	}
	return changed
}

// CheckTagRename: why user can't rename the tag, if not; else what it changes.
// A tag user sees on anything shared (a task, an embed on a page) is one
// name for all, so the rename reaches every place user writes in
// (OwnersWritten, CanWrite): their own, the main space and the made spaces
// they are in. Nothing of a place they aren't in is written: its tasks and
// pages keep the old tag, and whether it has the tag changes nothing of
// what the rename does. A tag only user sees stays theirs: another user's
// private tag of that name is another tag. A tag user doesn't see at all
// is refused as one that doesn't exist, and what user is told counts only
// what they see.
func (cn *Content) CheckTagRename(user access.Asker, tag, newName string, merge bool) (*tagPlan, error) {
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	return cn.checkTagRenameLocked(user, tag, newName, merge)
}

// checkTagRenameLocked: CheckTagRename, under the task files' lock, which
// the caller holds (and RenameTagOp holds on to while it writes, so where
// user writes is asked as it is when the files are written).
func (cn *Content) checkTagRenameLocked(user access.Asker, tag, newName string, merge bool) (*tagPlan, error) {
	old, name, err := cleanTagRename(tag, newName)
	if err != nil {
		return nil, err
	}
	notFound := refusal.RefuseAs(refusal.RefusedNotFound, msgTagRenameNoTag)
	files, err := cn.readTagFiles()
	if err != nil {
		return nil, err
	}
	seen, shared, taken := cn.tagSeenInTasks(user, files, old, name)
	pages := cn.IterPages()
	texts, pageSeen, pageShared, err := cn.tagSeenInPages(user, pages, old)
	if err != nil {
		return nil, err
	}
	seen, shared = seen || pageSeen, shared || pageShared
	if !seen {
		return nil, notFound
	}
	plan := &tagPlan{Old: old, name: name, owners: cn.TagOwners(user, shared)}
	plan.merges = taken && strings.ToLower(name) != old
	if plan.merges && !merge {
		return nil, refusal.RefuseAs(refusal.RefusedExists, msgTagRenameMerges, name, old)
	}
	if !cn.tagPlanChanges(user, plan, pages, texts, files, shared) {
		return nil, refusal.RefuseAs(refusal.RefusedUnchanged, msgTagRenameUnchanged, name)
	}
	return plan, nil
}

// cleanTagRename: the tag to rename, lower case, and its new name, or why
// either can't be.
func cleanTagRename(tag, newName string) (old, name string, err error) {
	olds, names := taskmodel.CleanTags([]string{tag}), taskmodel.CleanTags([]string{newName})
	if len(olds) == 0 {
		return "", "", refusal.Refuse(msgTagRenameWhich)
	}
	if len(names) == 0 {
		return "", "", refusal.Refuse(msgTagRenameNewEmpty)
	}
	// What would end an embed's value, or a line (mdtext.HasLineBreak: the
	// clean-up makes a hyphen of some, not of U+001C-U+001E), in every page
	// the name is written into.
	if strings.ContainsAny(names[0], "[],|=") || mdtext.HasLineBreak(newName) {
		return "", "", refusal.Refuse(msgTagRenameBadName)
	}
	return strings.ToLower(olds[0]), names[0], nil
}

// tagFileTasks: the tasks of one owner's file, as a tag's rename reads them.
type tagFileTasks struct {
	owner access.Owner
	tasks []*access.Task
}

// readTagFiles: every owner's tasks, strictly read, for a tag's rename.
func (cn *Content) readTagFiles() ([]tagFileTasks, error) {
	var files []tagFileTasks
	all, err := cn.TaskFiles.Files(cn.TaskFiles.EveryOwner())
	if err != nil {
		return nil, unlistedTaskFiles(err)
	}
	for _, f := range all {
		tasks, err := taskfiles.ReadStrict(f.Path)
		if err != nil {
			return nil, err
		}
		files = append(files, tagFileTasks{f.Owner, tasks})
	}
	return files, nil
}

// tagSeenInTasks: whether user sees the tag old on a task (seen), on a task
// not of a personal owner (shared), and the new name on one (taken).
func (cn *Content) tagSeenInTasks(user access.Asker, files []tagFileTasks, old, name string) (seen, shared, taken bool) {
	for _, f := range files {
		for _, t := range f.tasks {
			// By the file's owner (a task read from its file doesn't say whose
			// it is); an ended space's tasks are seen by no one (SeesTasksAt).
			tags, visible := tasksyntax.TaskTagsLower(t), cn.SeesTasksAt(user, cn.OwnerPlace(f.owner))
			seen = seen || visible && tags[old]
			shared = shared || visible && !f.owner.Personal() && tags[old]
			taken = taken || visible && tags[strings.ToLower(name)]
		}
	}
	return seen, shared, taken
}

// tagSeenInPages: the pages' texts, and whether user sees an embed of the
// tag old on one (seen), on one not their own (shared).
func (cn *Content) tagSeenInPages(user access.Asker, pages []pagefiles.PageFile, old string) (texts []string, seen, shared bool, err error) {
	texts = make([]string, len(pages))
	for i, p := range pages {
		text, err := pagefiles.ReadText(p.Path)
		if err != nil {
			oplog.Logf("rename of tag #%s: %v", old, err)
			return nil, false, false, refusal.Refuse(msgRenamePageUnreadable)
		}
		texts[i] = text
		// A group's page shows shared tasks, as a shared page does: only a
		// user's own page makes a tag theirs alone.
		at := cn.PlaceOf(p.Slug)
		private := !at.Shared() && !at.ForMembers()
		for _, params := range pagefiles.PageTasksEmbeds(text) {
			if tasksyntax.EmbedUsesTag(params, old) && cn.CanSee(user, p.Slug) {
				seen, shared = true, shared || !private
			}
		}
	}
	return texts, seen, shared, nil
}

// tagOwners: whose tasks a rename of a tag user sees writes.
func (cn *Content) TagOwners(user access.Asker, shared bool) []access.Owner {
	owners := []access.Owner{taskmodel.SharedOwner}
	if cn.PrivateFolder(user) != "" {
		// A tag of their own alone: their own tasks, personal and their
		// private spaces', if those are there for them (the store's owners).
		owners = nil
		if cn.HasPrivate(user) {
			owners = slices.DeleteFunc(cn.TaskFiles.Owners(user), func(o access.Owner) bool { return !o.Private() })
		}
	}
	if shared {
		owners = cn.OwnersWritten(user)
	}
	return owners
}

// tagPlanChanges: the plan's pages and its owners' tasks with the tag
// renamed; whether anything changes.
func (cn *Content) tagPlanChanges(user access.Asker, plan *tagPlan, pages []pagefiles.PageFile, texts []string, files []tagFileTasks, shared bool) bool {
	old, name := plan.Old, plan.name
	for i, p := range pages {
		if (shared || cn.OwnPrivate(user, p.Slug)) && cn.CanWrite(user, p.Slug) {
			if n := tasksyntax.RenameTagInText(texts[i], old, name); n != texts[i] {
				plan.pages = append(plan.pages, tagPage{p, n})
			}
		}
	}
	changes := len(plan.pages) > 0
	for _, f := range files {
		if slices.Contains(plan.owners, f.owner) {
			for _, t := range f.tasks {
				changes = tagChange(t, old, name) || changes
			}
		}
	}
	return changes
}

// tagRename: what a rename did, as far as its user may see: the tasks
// changed and the pages' slugs.
type tagRename struct {
	Name   string
	Merged bool
	Tasks  int
	Pages  []string
}

// RenameTagOp renames a tag: on tasks (open, closed, archived), in
// [[tasks: …]] embeds (tag=, new=) and in links to /tasks (?tag=), in one
// commit. Not a list, which is no tag (RenameListOp). merge: go on
// when the new name is in use. Every tasks file is read before anything is
// written, so one that can't be read changes nothing; text not yet in git is
// committed first. Not the tags in pages' frontmatter: those sort pages.
func (cn *Content) RenameTagOp(user access.Asker, tag, newName string, merge bool, suffix string) (*tagRename, error) {
	if err := cn.MayWriteTasks(user); err != nil { // a tag's rename writes tasks: whoever may write them
		return nil, err
	}
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	plan, err := cn.checkTagRenameLocked(user, tag, newName, merge)
	if err != nil {
		return nil, err
	}
	done := &tagRename{Name: plan.name, Merged: plan.merges, Pages: plan.VisibleSlugs(cn, user)}
	type taskWrite struct {
		path  string
		tasks []*access.Task
	}
	var writes []taskWrite
	all, err := cn.TaskFiles.Files(plan.owners)
	if err != nil {
		return nil, unlistedTaskFiles(err)
	}
	for _, f := range all {
		tasks, err := taskfiles.ReadStrict(f.Path)
		if err != nil {
			return nil, err
		}
		n := 0
		for _, t := range tasks {
			if tagChange(t, plan.Old, plan.name) {
				n++
			}
		}
		if n > 0 {
			writes = append(writes, taskWrite{f.Path, tasks})
			if cn.SeesFile(user, f.Path) { // not another user's, nor a list's for some user is none of
				done.Tasks += n
			}
		}
	}
	paths := make([]string, len(plan.pages))
	for i, p := range plan.pages {
		paths[i] = p.Path
	}
	files := make([]pagefiles.FileWrite, len(plan.pages))
	for i, p := range plan.pages {
		files[i] = pagefiles.FileWrite{Path: p.Path, Text: &p.text}
	}
	keep := func() error {
		_, err := cn.KeepPendingPages(paths, "pages before renaming #"+plan.Old)
		return err
	}
	written, failed, err := cn.WriteFiles(user, FileWrites{Files: files, First: keep})
	if err != nil {
		return nil, err
	}
	for _, w := range writes {
		if failed != nil {
			break
		}
		if failed = cn.TaskFiles.WriteHeld(w.path, w.tasks); failed == nil {
			written = append(written, w.path)
		}
	}
	msg := commitwords.TagRenamed.Say(plan.Old, plan.name) + suffix
	if plan.merges {
		msg = commitwords.TagMerged.Say(plan.Old, plan.name) + suffix
	}
	// Every file is written: readers of tasks don't wait for git (CommitFiles).
	cn.TaskFiles.Release()
	if len(written) > 0 {
		_, err := cn.Land(store.Landing{User: user.Name, Message: msg, Paths: written})
		failed = errors.Join(failed, pagefiles.NotCommitted(err))
	}
	return done, failed
}

// ImportInto: where an import into a folder goes (checkImportFolder): the
// folder, the home page of its place, which gets the line that links the
// folder's index, and the place whose uploads take the files.
type ImportInto struct {
	folder, home string
	Up           place.Place
}

// checkImportFolder: folder is one user may import notes into (the
// markdown import, ImportOp): a folder of pages they may write (the shared
// wiki, their private folder, a group's they are in; a viewer or a
// read-only connection nowhere), inside its place but not the place's own
// folder (spaces/~/alice itself holds her home), whose uploads they may add
// to (UploadPlace), and not there yet, so nothing an import writes clashes
// with what is there. One that isn't theirs answers as missing, as
// RefuseNotWritable does.
func (cn *Content) checkImportFolder(user access.Asker, folder string) (ImportInto, error) {
	for _, part := range strings.Split(folder, "/") {
		if part == "" || part == "." || part == ".." {
			return ImportInto{}, refusal.Refuse(msgImportFolderBadName, folder)
		}
	}
	probe := folder + "/index"
	file := cn.SafePath(probe)
	if file == "" {
		return ImportInto{}, pagefiles.UnsafeRefusal(folder, false)
	}
	// Said first, of the folder's place, whether or not they see it: who
	// changes nothing is told so wherever they would import (and a member
	// of an ended space that it has ended).
	if err := cn.CapRefused(user, cn.PlaceOf(probe)); err != nil {
		return ImportInto{}, err
	}
	if !cn.CanWrite(user, probe) {
		return ImportInto{}, cn.RefuseNotWritable(user, probe, msgPageFolderNotYours.With(folder, cn.NotYoursFolder(folder)))
	}
	up, ok := cn.UploadPlace(user, probe)
	if !ok {
		return ImportInto{}, refusal.RefuseAs(refusal.RefusedNotFound, msgPageFolderNotYours, folder, cn.NotYoursFolder(folder))
	}
	to := ImportInto{folder: folder, home: up.Home(), Up: up}
	if strings.EqualFold(folder, up.Folder()) {
		return ImportInto{}, refusal.Refuse(msgImportFolderIsPlace, folder)
	}
	if _, err := os.Lstat(filepath.Dir(file)); !errors.Is(err, os.ErrNotExist) && !isEmptyFolder(filepath.Dir(file)) {
		return ImportInto{}, refusal.RefuseAs(refusal.RefusedExists, msgImportFolderExists, folder)
	}
	return to, nil
}

// isEmptyFolder: dir is a folder (not a link) that holds no file, only
// empty folders if any: what an undone import or deleted pages leave,
// where nothing can clash.
func isEmptyFolder(dir string) bool {
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return false
	}
	empty := true
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			empty = false
			return fs.SkipAll
		}
		return nil
	})
	return empty
}

// ImportOptions: what the converter needs to plan an import into folder
// for user (mdimport.Options), the folder checked first (checkImportFolder):
// a page's part as SafePath takes it (pagefiles.PagePart), a note's name not a
// folder's guide's (AGENTS.md, CLAUDE.md: guidePage), a file's name one an
// upload can have (UploadName) that is free in the place's uploads and not
// given to another file of this import (freeImportName), and its link the
// place's (uploadURL).
func (cn *Content) ImportOptions(user access.Asker, folder string) (mdimport.Options, error) {
	to, err := cn.checkImportFolder(user, folder)
	if err != nil {
		return mdimport.Options{}, err
	}
	given := map[string]bool{}
	return mdimport.Options{
		Folder:   folder,
		PagePart: pagefiles.PagePart,
		// A note named AGENTS.md or CLAUDE.md would become a folder's
		// guide: an admin's, made on purpose, never by an import.
		NoteRefused: func(part string) string {
			if access.GuideFiles[part+".md"] {
				return "a page of that name would be a guide for assistants"
			}
			return ""
		},
		FileName: func(want string) string {
			name := cn.freeImportName(to.Up, pagefiles.UploadName(want), given)
			if name != "" {
				given[strings.ToLower(name)] = true
			}
			return name
		},
		FileURL: func(name string) string { return pagefiles.UploadURL(to.Up, name) },
	}, nil
}

// importNameTries: how many names freeImportName tries for a file.
const importNameTries = 1000

// freeImportName: name, or with a number before its extension (deck-2.pdf,
// deck-3.pdf …), as FreeUploadName gives it: free in the place's uploads
// (UploadPath, no file there) and not given (by its lower case: two names
// that differ only in case are one file where file names ignore it). ""
// for name "" or none found.
func (cn *Content) freeImportName(up place.Place, name string, given map[string]bool) string {
	if name == "" {
		return ""
	}
	ext := pagefiles.Suffix(name)
	stem := strings.TrimSuffix(name, ext)
	for n := 1; n <= importNameTries; n++ {
		try := name
		if n > 1 {
			try = stem + "-" + strconv.Itoa(n) + ext
		}
		if given[strings.ToLower(try)] {
			continue
		}
		if p, ok := cn.UploadPath(up, try); ok {
			if _, err := os.Lstat(p); errors.Is(err, os.ErrNotExist) {
				return try
			}
		}
	}
	return ""
}

// ImportOp writes an import's plan (the converter's, of the folder src)
// into folder, which isn't there yet (checkImportFolder): the files into
// the place's uploads, then the pages and the folder's index as new pages,
// and a line on the place's home page that links the index (every new page
// needs a link, and the index links the others), in one commit, "Import
// 214 pages and 87 files from my-vault" (from: what was imported; the
// folder's name if ""). Undo takes it back whole: the pages and files
// away, the line off the home. The home's text not yet in git is
// committed first (WritePagesOp); a home not there yet is made first, in
// its own commit, as a visit makes it, so the import's undo never deletes
// a home (it stays, should WritePagesOp then refuse the pages).
//
// It is refused whole, with nothing written, for a page outside folder, a
// file's name that is no upload's, named twice or taken now (the plan's
// names are in its pages' links, so one uploaded meanwhile refuses the
// import rather than being overwritten or the file renamed), a source that
// is no file, and a wiki without room for the files and the pages together
// (CheckRoom). Files written for pages WritePagesOp then refuses are
// removed again. Returns how many pages had text kept (the home).
func (cn *Content) ImportOp(user access.Asker, folder string, plan *mdimport.Plan, src fs.FS, from, suffix string) (kept int, err error) {
	to, err := cn.checkImportFolder(user, folder)
	if err != nil {
		return 0, err
	}
	if plan == nil || plan.Index.Slug == "" {
		return 0, refusal.Refuse(msgImportNothing)
	}
	var pages []PageWrite
	var room int64
	for _, p := range append(slices.Clone(plan.Pages), plan.Index) {
		if !strings.HasPrefix(p.Slug, folder+"/") {
			return 0, refusal.Refuse(msgImportPageOutside, p.Slug, folder)
		}
		pages = append(pages, PageWrite{Slug: p.Slug, Text: p.Text, IsNew: true})
		room += int64(len(p.Text))
	}
	// The uploads' lock (after PagesMu and the task files' lock, before
	// CommitMu) from the names' check to the commit: no upload takes one
	// meanwhile.
	cn.UploadMu.Lock()
	defer cn.UploadMu.Unlock()
	var files []importUpload
	names := map[string]bool{}
	for _, f := range plan.Files {
		dest, ok := cn.UploadPath(to.Up, f.Name)
		if !ok || names[strings.ToLower(f.Name)] {
			return 0, refusal.Refuse(msgImportBadUploadName, f.Name)
		}
		names[strings.ToLower(f.Name)] = true
		if _, err := os.Lstat(dest); !errors.Is(err, os.ErrNotExist) {
			return 0, refusal.RefuseAs(refusal.RefusedExists, msgImportUploadedMeanwhile, f.Name)
		}
		if !fs.ValidPath(f.Src) {
			return 0, refusal.Refuse(msgImportNoSuchFile, f.Src)
		}
		st, err := fs.Stat(src, f.Src)
		if err != nil || !st.Mode().IsRegular() {
			return 0, refusal.Refuse(msgImportNoSuchFile, f.Src)
		}
		files = append(files, importUpload{f.Src, dest})
		room += st.Size()
	}
	if err := cn.CheckRoom(room); err != nil {
		return 0, err
	}
	home, err := cn.importHome(user, to)
	if err != nil {
		return 0, err
	}
	dir := cn.uploadDir(to.Up)
	madeDir := !pagefiles.Exists(dir)
	written, err := cn.copyNewFiles(src, files)
	removeFiles := func() {
		for _, p := range written {
			_ = os.Remove(p)
		}
		if madeDir {
			_ = os.Remove(dir) // only when empty: nothing else was put there
		}
		cn.ForgetUsage()
	}
	if err != nil {
		removeFiles()
		return 0, err
	}
	pages = append(pages, PageWrite{Slug: to.home, Text: WithLineAdded(home, ImportLine(folder, plan.Index.Slug, from))})
	if from == "" {
		from = pagefiles.BaseName(folder)
	}
	message := history.Counted(len(plan.Pages), "page", "pages")
	if len(files) > 0 {
		message += " and " + history.Counted(len(files), "file", "files")
	}
	kept, err = cn.WritePagesOp(user, PagesWrite{Pages: pages, Message: commitwords.PagesImported.Say(message, from) + suffix, What: to.home, also: written, quiet: true})
	if err != nil && !pagefiles.WrittenAnyway(err) {
		removeFiles()
	}
	return kept, err
}

// importHome: the text of the import's home page, made first when it
// isn't there, as a visit makes it (EnsurePrivateHome, groupRoute,
// ensureHomePage), in its own commit "Create <slug>".
func (cn *Content) importHome(user access.Asker, to ImportInto) (string, error) {
	file := cn.SafePath(to.home)
	if file == "" || !cn.CanWrite(user, to.home) {
		return "", cn.RefuseNotWritable(user, to.home, msgNoPage.With(to.home))
	}
	if !pagefiles.Exists(file) {
		text := access.HomeText(to.Up)
		if err := cn.WriteFile(user, file, &text, nil); err != nil {
			return "", err
		}
		cn.Added(int64(len(text)))
		if _, err := cn.Land(store.Landing{User: user.Name, Message: commitwords.PageCreated.Say(to.home), Paths: []string{file}}); err != nil {
			return "", pagefiles.NotCommitted(err)
		}
	}
	text, err := pagefiles.CurrentText(file)
	if err != nil {
		return "", err
	}
	if text == nil {
		return "", errors.New(to.home + " is gone")
	}
	return *text, nil
}

// importLine: the line on the home page that links an import's index
// ("- [[my-vault/index|My Vault]]"): its words what was imported (from),
// without what would end the link, or else the folder's name.
func ImportLine(folder, index, from string) string {
	label := strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case mdtext.LineBreak(r): // NEL, U+2028 and U+2029 too: the label stays on the home page's line
			return ' '
		case strings.ContainsRune("[]|", r) || r < ' ' || r == 0x7f:
			return -1
		}
		return r
	}, from))
	if label == "" {
		label = pagefiles.BaseName(folder)
	}
	return "- [[" + index + "|" + label + "]]"
}

// WithLineAdded: text with line added at its end: a list's next item after a
// list, after a blank line after anything else.
func WithLineAdded(text, line string) string {
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	if last != "" && !strings.HasPrefix(last, "- ") && !strings.HasSuffix(text, "\n\n") {
		text += "\n"
	}
	return text + line + "\n"
}

// importUpload: a file an import copies: its name in the source, and
// where it goes.
type importUpload struct{ src, dest string }

// copyNewFiles copies each of files from src to its dest, which must not
// be there (an upload is never overwritten), each whole before it is
// named: first all of them into temp files beside their dests, synced to
// disk where ZONE_SYNC is on, many at a time (atomicfile.StageNew), then
// each named in turn, so that an import waits for the disk about once,
// not once a file, and a crash of the host never leaves a name on bytes
// not on disk. Returns the dests named, those named before a failure too
// (err), for the caller to take away; no temp file is left.
func (cn *Content) copyNewFiles(src fs.FS, files []importUpload) (written []string, err error) {
	paths := make([]string, len(files))
	for i, f := range files {
		if err := os.MkdirAll(filepath.Dir(f.dest), 0o777); err != nil {
			return nil, err
		}
		paths[i] = f.dest
	}
	staged, errs := atomicfile.StageNew(paths, func(i int) (io.ReadCloser, error) { return src.Open(files[i].src) }, cn.Cfg.Sync)
	for i, s := range staged {
		err = cmp.Or(err, errs[i])
		switch {
		case s == nil:
		case err != nil:
			s.Drop()
		default:
			if err = s.Place(); err == nil {
				written = append(written, paths[i])
				cn.Added(s.Size)
			}
		}
	}
	return written, err
}

// UndoMost: how many changes one undo takes.
const UndoMost = 50

// UndoChangesOp undoes changes of the wiki, commits by their versions:
// every page they changed is as it was before them, and every task, in one
// commit ("Undo <version>: <what it said>", "Undo N changes: …"), which is
// a change like any other and can be undone too. Its uploads too: one it
// added is taken away, one it replaced or deleted written back, byte for
// byte (GitBlob). A change is undone whole or not at all, and only where
// that loses nothing and is the user's to do:
//   - it changed only pages, uploads (UploadOf) and tasks' files
//     (taskfiles.Store.FileOwner; not a list's registry, a task's files),
//     each one user sees (a change user doesn't see all of is no change to
//     them: refused as missing; so is one with no file of its own, an
//     empty commit or a merge), each page one they may write, each upload
//     one they may upload there (mayUndoUpload);
//   - it moved no page (a rename is undone by renaming back, which asks
//     who may: checkReaders), and isn't the upgrade's re-pointing of the
//     links to the folders it moved into spaces/ (repointedAtUpgrade);
//   - it is among the wiki's latest history.UndoWindow commits, as Changes offers
//     it (undoRefusal says these rules, for both);
//   - no page or upload it changed was changed since by a commit that
//     isn't among those undone, or holds what isn't committed yet: the undo
//     would take that along;
//   - what the uploads written back add fits the wiki (CheckRoom);
//   - each task it changed is as the changes left it, and is the user's to
//     put back (taskUndoLocked, mayUndoTask).
//
// check, when given, is asked with the pages before anything is written
// (the MCP tool's guides).
func (cn *Content) UndoChangesOp(user access.Asker, versions []string, suffix string, check func(slugs []string) error) (*history.Undone, error) {
	plan, err := cn.undoPlanOf(user, versions)
	if err != nil {
		return nil, err
	}
	if check != nil {
		if err := check(plan.Done.Pages()); err != nil {
			return nil, err
		}
	}
	if err := cn.CheckRoom(plan.Grows); err != nil {
		return nil, err
	}
	return cn.ApplyUndo(user, plan, suffix)
}

// undoPlanOf: what undoing the changes versions name takes, as user asks
// it (undoAsked, planUndo), or why it can't be done.
func (cn *Content) undoPlanOf(user access.Asker, versions []string) (*undoPlan, error) {
	if !cn.Cfg.GitEnabled {
		return nil, refusal.RefuseAs(refusal.RefusedNotFound, msgPageNoHistory)
	}
	if len(versions) == 0 || len(versions) > UndoMost {
		return nil, refusal.Refuse(msgUndoHowMany, UndoMost)
	}
	asked, err := cn.UndoAsked(user, versions)
	if err != nil {
		return nil, err
	}
	return cn.PlanUndo(asked)
}

// CheckUndo: why UndoChangesOp of the same changes would be refused now,
// nil when it would go on; nothing is written. Changes says an undo's
// refusal again from it, of the changes' versions alone.
func (cn *Content) CheckUndo(user access.Asker, versions []string) error {
	plan, err := cn.undoPlanOf(user, versions)
	if err != nil {
		return err
	}
	if err := cn.CheckRoom(plan.Grows); err != nil {
		return err
	}
	if len(plan.Tasks) > 0 {
		cn.TaskFiles.Lock()
		defer cn.TaskFiles.Unlock()
		tw, err := cn.taskUndoLocked(user, plan.Tasks)
		if err != nil {
			return err
		}
		if len(plan.Steps) == 0 && len(tw.Back)+len(tw.Gone)+len(tw.Returned) == 0 {
			return refusal.RefuseAs(refusal.RefusedUnchanged, msgUndoAlreadyPagesAndTasks)
		}
	}
	return nil
}

// undoCommit: a change an undo was asked to undo.
type undoCommit struct{ sha, subject string }

// undoAsk: what an undo was asked for, read and checked (undoAsked): the
// changes, the pages and uploads they changed with how each change changed
// each, and the task files each change changed. All of it is the user's to
// undo; whether it can be undone without losing anything is the plan's to
// say (planUndo).
type undoAsk struct {
	Commits []undoCommit
	Files   []string                        // the pages and uploads the changes changed, as first found
	How     map[string]map[string]byte      // file → commit → A, M or D
	uploads map[string]place.Place          // of files, the uploads, with their places
	Tasks   map[string][]history.FileChange // commit → the task files it changed
}

// shas: the changes, by their commits.
func (a *undoAsk) shas() []string {
	shas := make([]string, len(a.Commits))
	for i, c := range a.Commits {
		shas[i] = c.sha
	}
	return shas
}

// undoAsked: the changes versions name, as what user asks to undo: each a
// change there is that user may undo (undoRefusal). A change named twice
// counts once.
func (cn *Content) UndoAsked(user access.Asker, versions []string) (*undoAsk, error) {
	a := &undoAsk{How: map[string]map[string]byte{}, uploads: map[string]place.Place{}, Tasks: map[string][]history.FileChange{}}
	recent := cn.LatestShas(history.UndoWindow)
	for _, v := range versions {
		if err := a.take(cn, user, v, recent); err != nil {
			return nil, err
		}
	}
	return a, nil
}

// take: the change the version v names, added to what is asked, or why
// user can't undo it (undoRefusal; recent: the wiki's latest history.UndoWindow
// commits).
func (a *undoAsk) take(cn *Content, user access.Asker, v string, recent map[string]bool) error {
	sha, subject, ok := cn.CommitOf(strings.ToLower(strings.TrimSpace(v)))
	if !ok {
		return refusal.RefuseAs(refusal.RefusedNotFound, msgUndoNoChange, v)
	}
	if slices.ContainsFunc(a.Commits, func(c undoCommit) bool { return c.sha == sha }) {
		return nil
	}
	changes := cn.CommitChanges(sha)
	if err := cn.undoRefusal(user, v, sha, subject, changes, recent[sha]); err != nil {
		return err
	}
	for _, c := range changes {
		if _, isTasks := cn.TaskFiles.FileOwner(c.Path); isTasks {
			a.Tasks[sha] = append(a.Tasks[sha], c)
			continue
		}
		if cn.CarriedWith(user, c.Path, changes) {
			continue // the task's undo takes it back where the task goes
		}
		if p, _, isUpload := cn.UploadOf(c.Path); isUpload {
			a.uploads[c.Path] = p
		}
		if a.How[c.Path] == nil {
			a.How[c.Path] = map[string]byte{}
			a.Files = append(a.Files, c.Path)
		}
		a.How[c.Path][sha] = c.Kind
	}
	a.Commits = append(a.Commits, undoCommit{sha, subject})
	return nil
}

// SpacesLinksMessage: the second commit's message of the move into
// spaces/ (spacesCommits), the links re-pointed.
var SpacesLinksMessage = commitwords.FoldersRepointed.Say()

// repointedAtUpgrade: the commit whose subject is subject is the
// upgrade's second (spacesCommits), the links re-pointed to the folders
// moved into spaces/: no undo takes it back, which would point them where
// no page is. By its subject alone: one of a user's own that says just
// that can't be undone either, which loses nothing.
func repointedAtUpgrade(subject string) bool { return subject == SpacesLinksMessage }

// undoRefusal: why user may not undo the commit sha (v: the version it was
// asked by; subject: its first line; changes: every file it changed;
// recent: it is among the wiki's latest history.UndoWindow commits), nil when they
// may. The one answer Changes' Undo (undoable) and an undo asked directly
// (undoAsk.take) both give, so the button shows where the ask gets past
// it; the operation's task rules (mayUndoTask) may still refuse what the
// button offers: a commit that made a task someone else created is
// offered, and its undo, which would delete the task, refused where user
// may not delete it (mayDeleteTask).
// A commit with a file user doesn't see (as an undo writes it, on
// disk: CanSeePath; a task's file that went with its task, CarriedWith,
// goes back with it), or with none (an empty commit, a merge), is no
// change to them: answered as one that isn't there; but one whose every
// such file they see in its past (CanSeeInHistoryAt: a task's files, of
// one not theirs to see there now) is refused in words, as Changes shows them
// all of it. Then it may be no upgrade's re-pointing
// of links, among the latest commits (an older one
// no list finds, and what changed since it isn't known cheaply: a page's
// History restores any version), of
// pages user may write, uploads they may put back (mayUndoUpload) and
// task files of places they write tasks in (MayWriteTasksAt), and moving
// no page. Whether undoing would lose anything (a file changed since or
// not committed, a task not as the change left it, one user may not put
// back where it was) is no part of it: the operation asks that exactly
// (planUndo, taskUndoLocked), the list from what it knows (undoneTogether).
func (cn *Content) undoRefusal(user access.Asker, v, sha, subject string, changes []history.FileChange, recent bool) error {
	none := refusal.RefuseAs(refusal.RefusedNotFound, msgUndoNoChange, v)
	if len(changes) == 0 {
		return none
	}
	gone, seen := cn.undoSeen(user, sha, changes)
	if !seen {
		return none
	}
	short := mdtext.RunePrefix(sha, 7)
	switch {
	case gone:
		return refusal.Refuse(msgUndoTaskGone, short)
	case repointedAtUpgrade(subject):
		return refusal.Refuse(msgUndoUpgrade, short)
	case !recent:
		return refusal.Refuse(msgUndoTooOld, short, history.UndoWindow)
	}
	kinds := ""
	for _, c := range changes {
		page, err := cn.UndoFileRefusal(user, v, short, c, changes, none)
		if err != nil {
			return err
		}
		if page {
			kinds += string(c.Kind)
		}
	}
	if strings.Contains(kinds, "A") && strings.Contains(kinds, "D") {
		return refusal.Refuse(msgUndoMovedPage, short)
	}
	return nil
}

// undoSeen: whether user sees every file of the commit sha's changes (as
// an undo writes it, or carried with its task), and gone: one of them in
// its past alone (only a task's files are read so: seesTaskFilesPast).
// seen false: one they see nowhere, checked no further.
func (cn *Content) undoSeen(user access.Asker, sha string, changes []history.FileChange) (gone, seen bool) {
	for _, c := range changes {
		if !cn.CanSeePath(user, c.Path) && !cn.CarriedWith(user, c.Path, changes) {
			if !cn.CanSeeInHistoryAt(user, c.Path, sha) {
				return gone, false
			}
			gone = true
		}
	}
	return gone, true
}

// undoFileRefusal: why user may not undo the change c of a commit (short:
// its short hash; none: the refusal of a change that isn't there), nil
// when they may; page: c is a page's, whose kind tells a page moved.
func (cn *Content) UndoFileRefusal(user access.Asker, v, short string, c history.FileChange, changes []history.FileChange, none error) (page bool, err error) {
	if owner, isTasks := cn.TaskFiles.FileOwner(c.Path); isTasks {
		return false, cn.MayWriteTasksAt(user, cn.OwnerPlace(owner))
	}
	if cn.CarriedWith(user, c.Path, changes) {
		return false, nil
	}
	slug, isPage := strings.CutSuffix(c.Path, ".md")
	if p, _, isUpload := cn.UploadOf(c.Path); isUpload {
		if !cn.Writes(p, user) {
			return false, refusal.RefuseSaid(refusal.RefusedReadOnly, cn.WriteRefused(user, p))
		}
		if !cn.mayUndoUpload(user, c.Path) {
			return false, none
		}
		return false, nil // its A and D are no page moved
	} else if !isPage || cn.SafePath(slug) == "" {
		what := msgUndoWhatFiles.With()
		if tasksyntax.IsTaskFile(c.Path) {
			what = msgUndoWhatTaskFiles.With()
		}
		return false, refusal.Refuse(msgUndoOtherFiles, short, what)
	} else if !cn.CanWrite(user, slug) {
		return false, cn.RefuseNotWritable(user, slug, msgUndoNoChange.With(v))
	}
	return true, nil
}

// undoStep: a page or an upload an undo writes: its text or bytes before
// the changes, or nothing where they made it.
type undoStep struct {
	Slug, Path string
	Text       *string // nil: the page or upload is taken away
	upload     string  // an upload: its path in the wiki, and its
	newest     string  // latest commit, one of these changes
}

// undoPlan: what an undo will do, worked out and not yet done (planUndo):
// the pages and uploads to write, what the uploads written back add to the
// wiki, the tasks to put back (taskUndoPlan: whether each still is as the
// changes left it is asked when it is written, under the task files' lock)
// and what the undo will say it did. Making it writes nothing, so it can
// be looked at; applyUndo does it.
type undoPlan struct {
	commits []undoCommit
	Steps   []undoStep
	Grows   int64
	Tasks   []*tasklogic.TaskUndo
	Done    *history.Undone
}

// shas: the changes, by their commits.
func (p *undoPlan) shas() []string {
	shas := make([]string, len(p.commits))
	for i, c := range p.commits {
		shas[i] = c.sha
	}
	return shas
}

// message: the undo's commit message, without what the door adds to it.
func (p *undoPlan) Message() string {
	if len(p.commits) == 1 {
		return commitwords.ChangeUndone.Say(mdtext.RunePrefix(p.commits[0].sha, 7), p.commits[0].subject)
	}
	shas := p.shas()
	for i, sha := range shas {
		shas[i] = mdtext.RunePrefix(sha, 7)
	}
	return commitwords.ChangesUndone.Say(strconv.Itoa(len(p.commits)), strings.Join(shas, " "))
}

// planUndo: what undoing the changes asked for takes: each page and upload
// as it was before the oldest of them that changed it, where nothing but
// these changes changed it since and it holds nothing uncommitted; each
// task as before the first of them that changed it, read from the history
// (taskUndoPlan). Refused where there is nothing left to put back. Nothing
// is written.
func (cn *Content) PlanUndo(a *undoAsk) (*undoPlan, error) {
	plan := &undoPlan{commits: a.Commits, Done: &history.Undone{}}
	history, dirty, err := cn.undoLookups(a.shas(), len(a.Files))
	if err != nil {
		return nil, err
	}
	for _, rel := range a.Files {
		if err := plan.file(cn, a, rel, history, dirty); err != nil {
			return nil, err
		}
	}
	if len(a.Tasks) > 0 {
		var shas []string
		for _, c := range a.Commits {
			if a.Tasks[c.sha] != nil {
				shas = append(shas, c.sha)
			}
		}
		var err error
		if plan.Tasks, err = cn.taskUndoPlan(shas, a.Tasks); err != nil {
			return nil, err
		}
	}
	if len(plan.Steps) == 0 && len(plan.Tasks) == 0 {
		if len(a.Tasks) > 0 {
			return nil, refusal.RefuseAs(refusal.RefusedUnchanged, msgUndoAlreadyPagesAndTasks)
		}
		return nil, refusal.RefuseAs(refusal.RefusedUnchanged, msgUndoAlreadyPages)
	}
	return plan, nil
}

// file: the page or upload rel in the plan: nothing but the changes asked
// for changed it since the oldest of them, nothing in it is uncommitted,
// and then what it was before that one (page, upload).
func (p *undoPlan) file(cn *Content, a *undoAsk, rel string, history history.FileHistory, dirty uncommitted) error {
	slug, path := strings.TrimSuffix(rel, ".md"), filepath.Join(cn.Cfg.Data, rel)
	at, isUpload := a.uploads[rel]
	if isUpload {
		slug = rel // what the refusals name
		var ok bool
		if path, ok = cn.UploadPath(at, pagefiles.BaseName(rel)); !ok {
			return refusal.Refuse(msgUndoNotAnUpload, rel)
		}
	}
	ours := a.How[rel]
	last := cn.HistoryOf(history, rel, len(ours))
	for _, sha := range last {
		if _, is := ours[sha]; !is {
			return refusal.RefuseAs(refusal.RefusedConflict, msgUndoChangedSince, slug)
		}
	}
	if len(last) != len(ours) {
		return refusal.RefuseAs(refusal.RefusedConflict, msgUndoHistoryLost, slug)
	}
	if held, err := dirty.has(cn, rel, path); err != nil {
		return err
	} else if held {
		if isUpload {
			return refusal.RefuseAs(refusal.RefusedConflict, msgUndoFileUncommitted, rel)
		}
		return refusal.RefuseAs(refusal.RefusedConflict, msgUndoPageUncommitted, slug)
	}
	oldest := last[len(last)-1]
	if isUpload {
		return p.upload(cn, rel, path, last[0], oldest, ours[oldest] == 'A')
	}
	return p.page(cn, slug, path, oldest, ours[oldest] == 'A')
}

// upload: the upload rel (at path) as it was before the change oldest:
// gone again where the changes added it, else its bytes from before,
// unless it already is so. The bytes, as they are and as they were: no
// text is read.
func (p *undoPlan) upload(cn *Content, rel, path, newest, oldest string, added bool) error {
	current, err := os.ReadFile(path)
	there := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	s := undoStep{Slug: rel, Path: path, upload: rel, newest: newest}
	if added {
		if !there {
			return nil
		}
		p.Steps = append(p.Steps, s)
		p.Done.FilesGone = append(p.Done.FilesGone, rel)
		return nil
	}
	before, ok := cn.GitBlob(oldest+"^", rel)
	if !ok {
		return refusal.RefuseAs(refusal.RefusedConflict, msgUndoFileUnreadable, rel)
	}
	if there && bytes.Equal(current, before) {
		return nil
	}
	text := string(before)
	s.Text = &text
	p.Steps = append(p.Steps, s)
	p.Grows += int64(len(before) - len(current))
	p.Done.FilesBack = append(p.Done.FilesBack, rel)
	return nil
}

// page: the page slug (at path) as it was before the change oldest: gone
// again where the changes made it, else its text from before, unless it
// already is so.
func (p *undoPlan) page(cn *Content, slug, path, oldest string, made bool) error {
	current, err := pagefiles.CurrentText(path)
	if err != nil {
		return err
	}
	if made {
		if current == nil {
			return nil
		}
		if cn.IsProtected(slug) {
			return refusal.RefuseAs(refusal.RefusedProtected, msgPageHomeNotDeleted, slug)
		}
		p.Steps = append(p.Steps, undoStep{Slug: slug, Path: path})
		p.Done.Gone = append(p.Done.Gone, slug)
		return nil
	}
	before, ok := cn.GitShow(oldest+"^", path)
	if !ok {
		return refusal.RefuseAs(refusal.RefusedConflict, msgUndoTextUnreadable, slug)
	}
	if current != nil && *current == before {
		return nil
	}
	p.Steps = append(p.Steps, undoStep{Slug: slug, Path: path, Text: &before})
	p.Done.Back = append(p.Done.Back, slug)
	return nil
}

// applyUndo does what plan says, in one commit: the tasks checked and put
// back under the task files' lock, the uploads checked once more under
// theirs, then every page and upload written.
func (cn *Content) ApplyUndo(user access.Asker, plan *undoPlan, suffix string) (*history.Undone, error) {
	done, message := plan.Done, plan.Message()
	var tw *tasklogic.TaskUndoWrite
	if len(plan.Tasks) > 0 {
		// The task files' lock before the first page is written (PagesMu,
		// then TaskFiles.Lock, then CommitMu): the tasks are checked
		// exactly, and the pages go into the tasks' commit.
		cn.TaskFiles.Lock()
		defer cn.TaskFiles.Unlock()
		var err error
		if tw, err = cn.taskUndoLocked(user, plan.Tasks); err != nil {
			return nil, err
		}
		if len(plan.Steps) == 0 && len(tw.Back)+len(tw.Gone)+len(tw.Returned) == 0 {
			return nil, refusal.RefuseAs(refusal.RefusedUnchanged, msgUndoAlreadyPagesAndTasks)
		}
		done.TasksBack, done.TasksGone, done.TasksReturned = tw.Back, tw.Gone, tw.Returned
	}
	if uploads := len(done.FilesBack) + len(done.FilesGone); uploads > 0 {
		// An upload isn't written under PagesMu but under uploadMu (after
		// the task files' lock, before CommitMu, as StoreUpload takes it
		// before its commit): each still as these changes left it, so one
		// uploaded meanwhile isn't overwritten.
		cn.UploadMu.Lock()
		defer cn.UploadMu.Unlock()
		if err := cn.uploadsAsLeft(plan, uploads); err != nil {
			return nil, err
		}
	}
	paths, err := plan.write(cn, user)
	if err != nil {
		return nil, err
	}
	if len(plan.Steps) > 0 {
		cn.ForgetUsage()
	}
	// The undo's commit as git named it when it made it, under CommitMu:
	// HEAD by now may be another's commit, made right after.
	var sha string
	if tw != nil {
		sha, err = cn.TaskFiles.WriteBothCommitted(user, tw.Active, tw.Closed, message+suffix, paths...)
	} else {
		sha, err = cn.Land(store.Landing{User: user.Name, Message: message + suffix, Paths: paths})
		err = pagefiles.NotCommitted(err)
	}
	if err == nil && sha != "" {
		done.Sha, _, _ = cn.CommitOf(sha)
	}
	return done, err
}

// write: the plan's pages and uploads written or taken away by user
// (WriteFiles); the paths it was to write, for the commit.
func (p *undoPlan) write(cn *Content, user access.Asker) ([]string, error) {
	paths := make([]string, len(p.Steps))
	files := make([]pagefiles.FileWrite, len(p.Steps))
	for i, s := range p.Steps {
		paths[i], files[i] = s.Path, pagefiles.FileWrite{Path: s.Path, Text: s.Text}
	}
	if _, failed, err := cn.WriteFiles(user, FileWrites{Files: files}); err != nil || failed != nil {
		return nil, errors.Join(err, failed)
	}
	return paths, nil
}

// uploadsAsLeft: ApplyUndo's check, under UploadMu, that each upload of
// plan is still as these changes left it (refused where one changed
// since, or holds what isn't committed, or git can't say).
func (cn *Content) uploadsAsLeft(plan *undoPlan, uploads int) error {
	history, dirty, err := cn.undoLookups(plan.shas(), uploads)
	if err != nil {
		return err
	}
	for _, s := range plan.Steps {
		if s.upload == "" {
			continue
		}
		held, err := dirty.has(cn, s.upload, s.Path)
		if err != nil {
			return err
		}
		if last := cn.HistoryOf(history, s.upload, 1); len(last) != 1 || last[0] != s.newest || held {
			return refusal.RefuseAs(refusal.RefusedConflict, msgUndoChangedSince, s.upload)
		}
	}
	return nil
}

// undoBatch: from how many files on an undo asks git about all of them at
// once (HistorySince, UncommittedSet) rather than file by file: an import
// undone is thousands of files, two git processes each; an old change of
// a few files would have its log read from it to HEAD for nothing.
const undoBatch = 20

// undoLookups: how UndoChangesOp asks, for files of the changes shas,
// what changed each since and whether it holds what isn't committed: at
// once for more than undoBatch files, else file by file (nil history,
// nil set). Where git can't say what isn't committed, an error: the undo
// is refused, nothing written (it would write over that text).
func (cn *Content) undoLookups(shas []string, files int) (history.FileHistory, uncommitted, error) {
	if files <= undoBatch {
		return nil, nil, nil
	}
	history, ok := cn.HistorySince(cn.OldestCommit(shas))
	if !ok {
		history = nil
	}
	set, err := cn.UncommittedSet()
	if err != nil {
		return nil, nil, pendingUnknown(err)
	}
	return history, set, nil
}

// uncommitted: the files git status calls changed (UncommittedSet); nil
// asks git for each (IsUncommitted).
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
// stops the write: the text would be lost.
func (cn *Content) KeepPending(path, slug string) (bool, error) {
	rel, ok := cn.WikiRel(path)
	if path == "" || !ok || !pagefiles.Exists(path) {
		return false, nil
	}
	if files, err := cn.GitUncommitted(rel); err != nil || len(files) == 0 {
		return false, pendingUnknown(err)
	}
	if _, err := cn.Land(store.Landing{User: cn.commitAuthorOf(path, ""), Message: commitwords.PageSaved.Say(slug), Paths: []string{path}}); err != nil {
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
	files, err := cn.GitUncommitted()
	if err != nil {
		return 0, pendingUnknown(err)
	}
	pending := map[string]bool{}
	for _, f := range files {
		pending[filepath.Join(cn.Cfg.Data, f.Filepath)] = true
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
		if _, err := cn.Land(store.Landing{User: a, Message: commitwords.PageSaved.Say(what), Paths: byAuthor[a]}); err != nil {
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
	if p == "" || pagefiles.Exists(p) {
		return slug, nil
	}
	text := access.PrivateHomeText
	if name != "" {
		text = access.PrivateSpaceHomeText(cn.PrivateSpaceTitle(user, name))
	}
	if err := cn.WriteFile(user, p, &text, nil); err != nil {
		return "", err
	}
	_, err := cn.Land(store.Landing{User: user.Name, Message: commitwords.PageCreated.Say(slug), Paths: []string{p}})
	return slug, pagefiles.NotCommitted(err)
}
