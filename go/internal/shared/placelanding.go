// The landing, shared by pages and tasks: files of pages and a task
// landing put into one store.Landing, all or none (LandFiles); the
// landing of one other place as Zonewiki's (LandPlace, LandApart); where
// text follows a move (FollowsInto) and which files of other places it
// re-points (RepointedApart); the drafts kept before a landing
// (KeepPendingPages); and the reads of every task file a move or an
// append writes (TaskFilesRewritten).

package shared

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasksyntax"
)

// FileWrites: what a landing does before its writes (LandFiles).
// Open to content, pages and tasks, which land their writes through it.
//
//zone:door content pages tasks
type FileWrites struct {
	// First: what is done once the write may be made, before anything is
	// written: the text the files held uncommitted kept (keepPending), the
	// other users' drafts committed (CommitOthersDrafts).
	First func() error
	// Asked: the operation Asked GuidePullsRefused itself, of every state
	// its writes leave, before its first write (SetAsideOp: two writes, two
	// commits; a move, a list's rename or move: every place's): not Asked
	// again here, against what a write before it left.
	Asked bool
	// Tasks: the task files landed with the files (LandFiles: their
	// writes first, their stamps, the view held while placed), planned
	// under the task files' lock (TaskFiles.PlanLocked).
	Tasks taskfiles.TaskLanding
	// Sequence: the words of the landing's parts where its files lie in
	// several stores (store.LandSequence, its answer in filesLanded's
	// Sequence); nil: landed as one (LandWrites), refused across stores.
	Sequence *store.Sequence
}

// FileLand: a file LandFiles writes: its path, the text it is to hold
// or the bytes (body, size of them: an upload's, storage.Write's Body;
// both nil: taken away), and the stamp of the read the write rests on
// (the zero Stamp: no file is to be there).
// Open to content, pages and tasks, which land their writes through it.
//
//zone:door content pages tasks
type FileLand struct {
	Path string
	Text *string
	Body func(w io.Writer) error
	Size int64
	At   storage.Stamp
	// From: the file moved to path, as it is or with Text its new text
	// (storage.Write.From), at the
	// stamp it was read at (FromAt), path expecting at; MayFail: its
	// failure doesn't stop the rest (storage.Write.MayFail: filesLanded's
	// failed).
	From    string
	FromAt  storage.Stamp
	MayFail bool
}

// LandFiles: the door of the writes the git store places itself
// (store.Landing's Writes), the one every operation writes the wiki's
// pages through: asked first, of all files at once, GuidePullsRefused
// (unless before asked it: one that would have the wiki's guide pull in
// a page user doesn't see refuses the whole of it, nothing written),
// then before.first,
// then l with files as its Writes, in their order, each with its Expect
// (at), landed in one (LandWrites): all or none, naming the tasks it
// changes (before.tasks.Touched) in its trailers. written: the files in
// place, also where the error says they are uncommitted
// (storage.ErrNotCommitted, which is pagefiles.WrittenAnyway: never
// "nothing written"); any other error (storage.ErrChanged where a file
// isn't as it was read) leaves none written, but ErrTasksMadeInPart (a
// move with task files made in part: not saved, the gain in place).
// With before.Sequence, each part names the tasks of its own files
// (Touches.In), unless the Sequence says its own. landed: each file written's
// stamp as placed, what a write after it rests on (SetAsideOp), and the
// version made.
func (sh *Shared) LandFiles(ph PagesHeld, user access.Asker, files []FileLand, before FileWrites, l store.Landing) (written []string, landed filesLanded, err error) {
	if err := sh.CheckHeld(ph, "LandFiles"); err != nil {
		return nil, landed, err
	}
	over := map[string]*string{} // the texts the pages will hold, nil for one taken away
	for _, f := range files {
		if f.Body == nil && f.From == "" { // an upload's bytes are no page a guide pulls in; a move is asked by its caller
			over[f.Path] = f.Text
		}
	}
	if err := sh.beforeWrites(user, before, over); err != nil {
		return nil, landed, err
	}
	defer func() { sh.ForgetGuideReadings(slices.Collect(maps.Keys(over))) }()
	paths := map[string]string{} // each file's path by its rel
	var writes []storage.Write
	expect := append(slices.Clip(before.Tasks.Expect), l.Expect...)
	for _, f := range files {
		w, err := sh.fileWrite(f, paths)
		if err != nil {
			return nil, landed, err
		}
		if w.From != "" {
			expect = append(expect, storage.Expect{Rel: w.From, At: f.FromAt})
		}
		writes, expect = append(writes, w), append(expect, storage.Expect{Rel: w.Rel, At: f.At})
	}
	l.Writes, l.Expect = tasksAndFiles(before, writes), expect
	if len(before.Tasks.Touched) > 0 { // the tasks it changes named in its trailers, as a task write's
		l.Message = history.WithTrailers(l.Message, history.TaskTrailers(before.Tasks.Touched.IDs()))
	}
	if before.Tasks.Placing != nil {
		l.Placing = before.Tasks.Placing
	}
	sh.PageStore() // opened, as a write may be the first thing cn does
	d, seq, err, stored := sh.landFileWrites(l, before)
	path := func(rel string) string { // a rel of l's own Writes (a task file's) by the wiki's folder
		if p, ok := paths[rel]; ok {
			return p
		}
		return filepath.Join(sh.WikiRoot(), filepath.FromSlash(rel))
	}
	for _, rel := range d.Written {
		written = append(written, path(rel))
	}
	landed = filesLanded{At: map[string]storage.Stamp{}, Version: string(d.Version), D: d, Sequence: seq, Err: stored}
	for rel, stamp := range d.At {
		landed.At[path(rel)] = stamp
	}
	var failed []error
	for _, f := range d.Failed {
		failed = append(failed, &pagefiles.FileErr{Path: path(f.Rel), Err: f.Err})
	}
	landed.Failed = errors.Join(failed...)
	return written, landed, err
}

// ErrTasksMadeInPart: LandFiles' answer to a move across stores
// with task files (a task or a list moved to another store's place) made
// in part (the store's pagefiles.MadeInPart: its gain landed, a later
// part left or pending for the start): not saved, in
// taskfiles.ErrChanged's words, as a task write answers it. A task or a
// list is then in its new place and its old one both (design 10.3),
// and which copy a write before the start keeps is not the move's to
// say: never told saved. Its caller may still finish what the made
// part needs (a list's links re-pointed: MoveListTo).
// Open to tasks, which tells it apart.
//
//zone:door tasks
var ErrTasksMadeInPart = fmt.Errorf("%w: made in part", taskfiles.ErrChanged)

// landFileWrites: l landed as one (LandWrites), or, with
// before.Sequence, as a sequence (LandSequence: as one where its rels lie
// in one store), each part naming the tasks of its own files
// (before.Tasks.Touched.In, unless the Sequence says its own), its parts
// merged (SequenceLanded.Merged) and handed back. A move (SequenceMove,
// SequenceTasks) made in part (SequenceLanded.InPart) with task files among its writes
// answers ErrTasksMadeInPart; a rewrite (a tag's rename, an undo: each
// part whole, no task left in two places) answers as the store did, its
// caller saying what was made; the store's error logged; stored: the store's own
// answer, what a TaskLanding's Settle is given.
func (sh *Shared) landFileWrites(l store.Landing, before FileWrites) (d storage.Landed, s store.SequenceLanded, err, stored error) {
	if before.Sequence == nil {
		d, err := sh.LandWrites(context.Background(), l)
		return d, store.SequenceLanded{}, err, err
	}
	seq := *before.Sequence
	if seq.Tasks == nil && len(before.Tasks.Touched) > 0 {
		seq.Tasks = before.Tasks.Touched.In
	}
	s, stored = sh.LandSequence(context.Background(), l, seq)
	err = stored
	moves := seq.Kind == store.SequenceMove || seq.Kind == store.SequenceTasks
	if moves && s.InPart(stored) && len(before.Tasks.Writes) > 0 {
		oplog.Logf("%s: made in part, answered not saved: %v", l.Message, stored)
		err = ErrTasksMadeInPart
	}
	return s.Merged(), s, err, stored
}

// tasksAndFiles: a landing's writes in their order: before's task writes
// (its registries first, on disk before the task files that name their
// lists), then files' writes (files); with before.Sequence files' first,
// as a sequence lands its parts in their writes' order, gains before
// losses: the task writes end with their losses.
func tasksAndFiles(before FileWrites, files []storage.Write) []storage.Write {
	if before.Sequence != nil {
		return slices.Concat(files, before.Tasks.Writes)
	}
	return slices.Concat(before.Tasks.Writes, files)
}

// fileWrite: f as the store's write (storage.Write), its rel's path
// (and its move's source's) noted in paths; an error where one is
// outside the wiki.
func (sh *Shared) fileWrite(f FileLand, paths map[string]string) (storage.Write, error) {
	w := storage.Write{Text: f.Text, Body: f.Body, Size: f.Size, MayFail: f.MayFail}
	for _, x := range []struct {
		path string
		rel  *string
	}{{f.Path, &w.Rel}, {f.From, &w.From}} {
		if x.path == "" {
			continue
		}
		rel, ok := sh.WikiRel(x.path)
		if !ok || !filepath.IsLocal(rel) {
			return w, fmt.Errorf("nothing was written: %s is outside the wiki", x.path)
		}
		*x.rel = filepath.ToSlash(rel)
		paths[*x.rel] = x.path
	}
	return w, nil
}

// filesLanded: what LandFiles placed: each file's stamp by its path, the
// version made ("" for none), the MayFail writes that failed (a
// pagefiles.FileErr each), and what the store returned (d).
type filesLanded struct {
	At      map[string]storage.Stamp
	Version string
	Failed  error
	D       storage.Landed
	// Sequence: what LandSequence did, where FileWrites.Sequence asked for
	// it (its Left and Pending: losses not made); else the zero value.
	Sequence store.SequenceLanded
	// Err: the store's own answer, where LandFiles' err says another
	// (ErrTasksMadeInPart): what a TaskLanding's Settle is given, so a
	// registry written is counted landed.
	Err error
}

// beforeWrites: what LandFiles does before its first write: the guide's
// pulls asked of every file it writes (over), unless w asked them, then
// w.first.
func (sh *Shared) beforeWrites(user access.Asker, w FileWrites, over map[string]*string) error {
	if !w.Asked {
		if err := sh.GuidePullsRefused(user, over); err != nil {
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

// TheirPlace: what landTheirs, or a list's op (LandApart), lands in one
// place: its pages, its task files and its registries pending
// (WriteListsOf).
// Open to pages, whose moves land by it.
//
//zone:door pages
type TheirPlace struct {
	Pages []pagefiles.FileWrite
	Tasks []taskfiles.File
	Regs  []string
}

// LandPlace: the landing of one place's links (landTheirs, LandApart):
// its pages, each expecting its read's stamp (at), its task files whose
// tasks change (PlanFilesLocked, by change) and its registries pending
// (WithPendingLocked), in one landing of Zonewiki's with message, which
// asks no room (it re-points what is there, as an edit); none where
// nothing changes. A task file's text not yet in a version is committed
// first in its writer's name (CatchUpTaskFiles), never as Zonewiki's.
// written: the files placed, also where the error says
// they are uncommitted (pagefiles.WrittenAnyway); unread: the task files
// that couldn't be read, left as they lie.
func (sh *Shared) LandPlace(ph PagesHeld, p *TheirPlace, at map[string]storage.Stamp, message commitwords.Subject, change func(access.Owner, *taskfiles.Task) bool) (written []string, unread, err error) {
	if err := sh.CheckHeld(ph, "LandPlace"); err != nil {
		return nil, nil, err
	}
	tasks, unread, err := sh.TaskFiles.PlanFilesLocked(p.Tasks, change)
	if err == nil {
		err = sh.CatchUpTaskFiles(tasks)
	}
	if err == nil {
		tasks, err = sh.TaskFiles.WithPendingLocked(tasks, p.Regs...)
	}
	if err != nil {
		return nil, unread, err
	}
	if len(tasks.Writes) == 0 && len(p.Pages) == 0 {
		return nil, unread, nil
	}
	var files []FileLand
	for _, f := range p.Pages {
		files = append(files, FileLand{Path: f.Path, Text: f.Text, At: at[f.Path]})
	}
	written, landed, err := sh.LandFiles(ph, access.Asker{}, files, FileWrites{Asked: true, Tasks: tasks}, store.Landing{Message: message, Quiet: true, AsksNoRoom: true})
	if tasks.Settle != nil {
		tasks.Settle(landed.D, err)
	}
	return written, unread, err
}

// PlaceLanding: what Zonewiki lands in one place after a list's op
// (LandApart): the place, its files (TheirPlace) and the stamps its
// pages were read at.
// Open to tasks, whose lists' ops land by it.
//
//zone:door tasks
type PlaceLanding struct {
	Place place.Place
	TheirPlace
	At map[string]storage.Stamp
}

// PinsApart: theirs (listFilesApart), the registries pending of a list's
// creation or deletion (users' pins), as LandApart's places.
// Open to tasks, whose lists' ops land by it.
//
//zone:door tasks
func PinsApart(theirs []PlaceFiles) []PlaceLanding {
	out := make([]PlaceLanding, len(theirs))
	for i, t := range theirs {
		out[i] = PlaceLanding{Place: t.Place, TheirPlace: TheirPlace{Regs: t.Files}}
	}
	return out
}

// LandApart lands each place of theirs as Zonewiki's (LandPlace: its
// pages, its task files rewritten by change, its registries pending),
// quiet, with message, which names nothing a reader of one of those
// places may not see, one landing per place, once the actor's own is
// made: so no commit holds files of a place only some of its readers
// see. One refused leaves its place as it was (its registries dropped
// at Unlock), said as a change not made there (a WriteError not
// written); one placed and not committed is said so; a task file that
// couldn't be read is left, said as one not changed. Each is logged, and
// returned only where user sees its place: nil for none, MadeInPart where
// one was not saved (the actor's change is made, never said as "not
// committed"), else NotCommitted.
func (sh *Shared) LandApart(ph PagesHeld, user access.Asker, message commitwords.Subject, theirs []PlaceLanding, change func(access.Owner, *taskfiles.Task) bool) error {
	if err := sh.CheckHeld(ph, "LandApart"); err != nil {
		return err
	}
	var told []error
	notSaved := false
	for _, t := range theirs {
		_, unread, err := sh.LandPlace(ph, &t.TheirPlace, t.At, message, change)
		for _, e := range []error{unread, err} {
			if e == nil {
				continue
			}
			oplog.Logf("%s: %v", message, e)
			if !sh.Sees(t.Place, user) {
				continue
			}
			if !errors.Is(e, storage.ErrNotCommitted) && !errors.Is(e, storage.ErrTakeBack) {
				e, notSaved = pagefiles.WriteFailed(MsgListsNotSaved.With().String(), e), true
			}
			told = append(told, e)
		}
	}
	if notSaved {
		return pagefiles.MadeInPart(MsgListsMadeInPart.With().String(), errors.Join(told...))
	}
	return pagefiles.NotCommitted(errors.Join(told...))
}

// FollowsInto: LinksInto's rule for what is now in the places to (where
// moved pages are, where a renamed or moved list is): whether the text of
// a place names it there, written by mover's move or rename.
func (sh *Shared) FollowsInto(mover access.Asker, to []place.Place) func(place.Place) bool {
	narrowed, s := sh.ReachesLess(mover), sh.SettingsUnder(mover)
	seen := map[place.Place]bool{}
	return func(q place.Place) bool {
		in, ok := seen[q]
		if !ok {
			in = mover.Name != "" && sh.Own(q, mover) ||
				(!narrowed || sh.Sees(q, mover)) && !s.ReadByNoOne(q) &&
					!slices.ContainsFunc(to, func(p place.Place) bool { return !s.WithinIn(q, p) })
			seen[q] = in
		}
		return in
	}
}

// RepointedApart: of the files a move or an append wrote (absolute
// paths), those of user's own commit (mine): the files of own (the
// pages it moves or appends to, the note it takes away), and the
// re-pointed pages and task files that lie where the pages are now (a
// place of to) and that user writes (a page CanWrite, a task file
// MayWriteTasksAt of its owner's place, which they see); and the others,
// by the place whose readers see them (a page's, a task file's owner's),
// in the order written, for Zonewiki's commits (landTheirs): the
// mover's own personal space and the other spaces they write too. So the
// mover's commit holds what the move itself is (what it takes away where
// the pages were, what it puts where they are) and of the links only
// those beside the pages, which every reader of the new place sees:
// what one reader of a commit is told never hangs on which pages of
// another place linked.
func (sh *Shared) RepointedApart(user access.Asker, to []place.Place, own, files []string) (mine []string, theirs []PlaceFiles) {
	for _, f := range files {
		rel, ok := sh.WikiRel(f)
		if !ok || slices.Contains(own, f) {
			mine = append(mine, f)
			continue
		}
		p, isTasks := sh.PlaceOfFile(rel)
		writes := isTasks && sh.CanSeePath(user, rel) && sh.MayWriteTasksAt(user, p) == nil ||
			!isTasks && sh.CanWrite(user, strings.TrimSuffix(rel, ".md"))
		if writes && slices.Contains(to, p) {
			mine = append(mine, f)
			continue
		}
		i := slices.IndexFunc(theirs, func(t PlaceFiles) bool { return t.Place == p })
		if i < 0 {
			theirs, i = append(theirs, PlaceFiles{Place: p}), len(theirs)
		}
		theirs[i].Files = append(theirs[i].Files, f)
	}
	return mine, theirs
}

// PlaceOfFile: the place whose readers see the file rel (its path from
// the wiki's folder, as git names it) that a move or an append re-points
// links on, or a list's op writes: a task file's or a registry's owner's
// (isTasks), a page's.
func (sh *Shared) PlaceOfFile(rel string) (p place.Place, isTasks bool) {
	if owner, ok := sh.TaskFiles.FileOwner(rel); ok {
		return sh.OwnerPlace(owner), true
	}
	if owner, ok := sh.TaskFiles.ListsOwner(rel); ok {
		return sh.OwnerPlace(owner), true
	}
	return sh.PlaceOf(strings.TrimSuffix(rel, ".md")), false
}

// PlaceFiles: files of one place (RepointedApart).
// Open to tasks, whose lists' ops land by it.
//
//zone:door tasks
type PlaceFiles struct {
	Place place.Place
	Files []string
}

// CatchUpTaskFiles: the task store's CatchUp (CatchUpTasks) of the task
// files tasks writes, planned (TaskFiles.PlanFilesLocked: a tag's
// rename, the links a move re-points) by an operation under the task
// files' lock, as every task write does before it writes (writeLocked):
// another writer's text not yet in a version is committed in their name
// first, never taken into this operation's commit. Nothing asked where
// no task file is written; refused where the writers can't be read. The
// catch-up commits a file as it lies, so the stamp the plan expects
// stays.
func (sh *Shared) CatchUpTaskFiles(tasks taskfiles.TaskLanding) error {
	var paths []string
	for _, w := range tasks.Writes {
		paths = append(paths, filepath.Join(sh.Cfg.Data, filepath.FromSlash(w.Rel))) // as WikiRel reads it
	}
	if sh.TaskFiles.CatchUp == nil || len(paths) == 0 {
		return nil
	}
	return sh.TaskFiles.CatchUp(paths)
}

// KeepPendingPages: keepPending for a write to many pages: those with
// uncommitted changes are committed first, one commit per author and
// co-writers (the draft's Writers: its last the author, the rest, in any
// order, the co-writers store.Store.LandWrites names, so no version names
// one who wrote none of its pages), and per store (the store's StoreOf:
// a commit lands in one store; on git a store per space,
// on SQLite the one store for every space, so one commit there may hold
// drafts of several spaces, naming no rel, and the doors that show it
// say each reader its part: pages' CommitSaid), as "Save <what>". Returns how many were; a
// commit that fails stops the write, and so does a git that can't say
// which are pending or who wrote them: the write's own commit would take
// their text as its author's. Only the spaces paths lie in are asked
// (partsOf): another that can't be read stops nothing. A commit lands in its store alone, so one
// that fails leaves another store's drafts as they were, or committed
// whole.
func (sh *Shared) KeepPendingPages(ph PagesHeld, paths []string, what string) (int, error) {
	if err := sh.CheckHeld(ph, "KeepPendingPages"); err != nil {
		return 0, err
	}
	files, err := sh.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: sh.partsOf(paths)})
	if err != nil {
		return 0, PendingUnknown(err)
	}
	pending := map[string]bool{}
	for _, f := range files {
		pending[filepath.Join(sh.Cfg.Data, f.Rel)] = true
	}
	// One commit per store, author and co-writers (the same writers in
	// another order, the same last, make one), in the order they first
	// come.
	var keys, authors []string
	byKey := map[string][]string{}
	n := 0
	for _, p := range paths {
		if pending[p] {
			var d storage.Unversioned
			var store storage.StoreKey
			if rel, ok := sh.WikiRel(p); ok {
				if d, err = sh.DraftHeld(ph, rel); err != nil {
					return 0, PendingUnknown(err)
				}
				// A rel in no store is never pending, so its empty key joins no store's group.
				store, _, _ = sh.StoreOf(rel)
			}
			author := d.Writer()
			others := slices.Sorted(slices.Values(d.Writers[:max(len(d.Writers)-1, 0)]))
			key := strings.Join(append([]string{string(store), author}, others...), "\n") // neither a name nor a store's key holds a line break (place.UserNameRE)
			if byKey[key] == nil {
				keys, authors = append(keys, key), append(authors, author)
			}
			byKey[key] = append(byKey[key], p)
			n++
		}
	}
	for i, key := range keys {
		if err := sh.CommitThere(ph, authors[i], commitwords.PageSaved.Say(what), true, byKey[key]...); err != nil {
			return 0, pagefiles.NotCommittedFirst("pages with text not in git yet", err)
		}
	}
	return n, nil
}

// partsOf: the parts of the wiki the files at paths are kept in, whole:
// each one's space's folder (PartOf), for what is asked of the files a
// write writes and of no other space. No file, or none in a space, the
// zero Scope.
func (sh *Shared) partsOf(paths []string) storage.Scope {
	parts := map[string]bool{}
	for _, p := range paths {
		if part, ok := sh.PartOf(p); ok {
			parts[part] = true
		}
	}
	return storage.Under(slices.Sorted(maps.Keys(parts))...)
}

// PartOf: the folder of the part of the wiki (access's EveryPart) the file
// at path is kept in, its space's on every store; false outside the wiki,
// or for a file in no space.
func (sh *Shared) PartOf(path string) (string, bool) {
	rel, ok := sh.WikiRel(path)
	if !ok {
		return "", false
	}
	key, _, ok := place.StoreOf(filepath.ToSlash(rel))
	return place.StoreFolder(key), ok
}

// CommitThere: what the files at paths hold uncommitted (a draft, an
// edit on disk), committed as they are as user's with message, under the
// commit lock (a Landing of Also, the pages' store opened first): the
// one way content commits text it didn't write itself. Who user is, and
// what may go into one commit, its callers decide (a draft's author, a
// private folder's owner, Zonewiki for a group's place the writer
// doesn't see). keep: a write over these files, or their removal, follows:
// the commit is on disk when it returns nil (Landing's Keep).
func (sh *Shared) CommitThere(ph PagesHeld, user string, message commitwords.Subject, keep bool, paths ...string) error {
	if err := sh.CheckHeld(ph, "CommitThere"); err != nil {
		return err
	}
	sh.PageStore()
	_, err := sh.LandWrites(context.Background(), store.Landing{User: user, Message: message, Also: paths, Keep: keep})
	return err
}

// CommitAuthorOf: whom a commit of path's uncommitted text names: who
// wrote it if the store knows (PathWriterHeld), else fallback; an error
// where it can't say, never fallback in its place.
func (sh *Shared) CommitAuthorOf(ph PagesHeld, path, fallback string) (string, error) {
	if err := sh.CheckHeld(ph, "CommitAuthorOf"); err != nil {
		return "", err
	}
	author, err := sh.PathWriterHeld(ph, path)
	if author == "" && err == nil {
		author = fallback
	}
	return author, err
}

// PathWriter: Writer of the file at path ("" outside the wiki), which
// forgets no note: for any reader, one without the pages lock too.
func (sh *Shared) PathWriter(path string) (string, error) {
	rel, ok := sh.WikiRel(path)
	if !ok {
		return "", nil
	}
	return sh.Writer(rel)
}

// PathWriterHeld: PathWriter, the Writer of DraftHeld under the pages lock.
func (sh *Shared) PathWriterHeld(ph PagesHeld, path string) (string, error) {
	if err := sh.CheckHeld(ph, "PathWriterHeld"); err != nil {
		return "", err
	}
	rel, ok := sh.WikiRel(path)
	if !ok {
		return "", nil
	}
	d, err := sh.DraftHeld(ph, rel)
	return d.Writer(), err
}

// DraftHeld: rel's draft for a caller under the pages lock deciding a
// commit's author (store.Store.ForgettingDraft): on git a note the file
// was read and no longer bears out is forgotten, as no Land runs
// meanwhile to keep it. Without this wiki's lock (ph not its) an error,
// nothing forgotten.
func (sh *Shared) DraftHeld(ph PagesHeld, rel string) (storage.Unversioned, error) {
	if err := sh.CheckHeld(ph, "DraftHeld"); err != nil {
		return storage.Unversioned{}, err
	}
	return sh.ForgettingDraft(rel)
}

// TaskFilesRewritten: the task files rewrite changes the text of (given
// the files' owner), of the owners whose readers into takes, a removed
// private space's too (EveryTaskFile), no other's read, none written: what a move or an append writes of
// the tasks, known before it writes (writtenBy, for othersFirst). One
// that can't be read, or a folder that can't be listed, is left out
// here: the landings that write them tell it (landTheirs, moverTasks),
// never read as no tasks there.
func (sh *Shared) TaskFilesRewritten(into func(place.Place) bool, rewrite func(owner access.Owner, text string) string) []string {
	sh.TaskFiles.Lock()
	defer sh.TaskFiles.Unlock()
	var changed []string
	all, _ := sh.EveryTaskFile(func(o access.Owner) bool { return into(sh.OwnerPlace(o)) })
	for _, f := range all {
		tasks, err := sh.TaskFiles.ReadStrict(f.Path)
		if err != nil {
			continue
		}
		rewrites := func(t *access.Task) bool {
			return slices.ContainsFunc([]string{t.Title, t.Description}, func(s string) bool { return s != "" && rewrite(f.Owner, s) != s })
		}
		if slices.ContainsFunc(tasks, rewrites) {
			changed = append(changed, f.Path)
		}
	}
	return changed
}

// EveryTaskFile: the task files of every owner take says yes to, a removed
// private space's too (closedPrivateOwners), for the links a page's move
// or a note's append re-points in every task (TaskFilesRewritten,
// landTheirs), and why, by owner, a folder of one couldn't be listed (its
// files left out). An owner take refuses is never listed.
func (sh *Shared) EveryTaskFile(take func(access.Owner) bool) (files []taskfiles.File, unlisted map[access.Owner]error) {
	every, unlisted := sh.TaskFiles.EveryOwner(), map[access.Owner]error{}
	for _, o := range append(every, sh.closedPrivateOwners(every)...) {
		if !take(o) {
			continue
		}
		own, err := sh.TaskFiles.Files([]access.Owner{o})
		if files = append(files, own...); err != nil {
			unlisted[o] = err
		}
	}
	return files, unlisted
}

// closedPrivateOwners: the private spaces of the users whose task folder
// is there though every (EveryOwner) leaves them out, their file gone
// (taken away by hand) or unreadable: their lists are no one's, kept as
// they were until the file is there again (A private space's file in
// docs/spec/spaces.md), as an ended space's are, which every holds. Only
// a folder the store holds a task folder in: one it can't list all of
// (a link on the way) gives none, logged; a user's folder it can't list
// all folders of is looked through for task folders instead
// (taskFolderParents), so one folder that can't be read hides only its own.
func (sh *Shared) closedPrivateOwners(every []access.Owner) []access.Owner {
	var out []access.Owner
	ctx, pages := context.Background(), sh.PageStore()
	for _, u := range tasksyntax.SortedKeys(sh.Settings().Users) {
		top, named := place.PrivateStoresFolder(u)
		if !named {
			continue
		}
		folders, err := pages.Folders(ctx, top)
		if err != nil {
			oplog.Logf("the folders of %s can't all be listed: its closed task lists are looked for one by one: %v", top, err)
			folders = sh.taskFolderParents(top)
		}
		slices.Sort(folders)
		for _, f := range folders {
			o, ok := place.FolderOwner(f)
			if !ok || slices.Contains(every, o) {
				continue
			}
			held := false
			err := sh.FileStore().Entries(ctx, storage.Under(f+"/"+taskfiles.DirName), func(storage.Entry) bool {
				held = true
				return false
			})
			if err != nil {
				oplog.Logf("the task folder of %s can't all be listed: its closed lists are left out: %v", f, err)
			}
			if held && err == nil {
				out = append(out, o)
			}
		}
	}
	return out
}

// taskFolderParents: the folders directly in the folder under that hold
// a task folder, as the store lists their files: what it skipped (a
// folder it can't read) is logged and left out, the rest kept; any other
// error gives none, logged.
func (sh *Shared) taskFolderParents(under string) []string {
	var out []string
	err := sh.FileStore().Entries(context.Background(), storage.Under(under), func(e storage.Entry) bool {
		name, rest, _ := strings.Cut(strings.TrimPrefix(e.Rel, under+"/"), "/")
		if f := under + "/" + name; strings.HasPrefix(rest, taskfiles.DirName+"/") && !slices.Contains(out, f) {
			out = append(out, f)
		}
		return true
	})
	switch {
	case err != nil && storage.OnlySkipped(err):
		oplog.Logf("in %s, folders that can't be read are left out of the closed task lists: %v", under, err)
	case err != nil:
		oplog.Logf("the closed task lists in %s can't be looked for: %v", under, err)
		return nil
	}
	return out
}
