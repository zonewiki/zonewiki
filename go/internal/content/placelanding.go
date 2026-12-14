// The landing, shared by pages and tasks: files of pages and a task
// landing put into one store.Landing, all or none (landFiles); the
// landing of one other place as Zonewiki's (landPlace, landApart); where
// text follows a move (followsInto) and which files of other places it
// re-points (repointedApart); the drafts kept before a landing
// (KeepPendingPages); and the reads of every task file a move or an
// append writes (taskFilesRewritten).

package content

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

// fileWrites: what a landing does before its writes (landFiles).
type fileWrites struct {
	// first: what is done once the write may be made, before anything is
	// written: the text the files held uncommitted kept (keepPending), the
	// other users' drafts committed (CommitOthersDrafts).
	first func() error
	// asked: the operation asked GuidePullsRefused itself, of every state
	// its writes leave, before its first write (SetAsideOp: two writes, two
	// commits; a move, a list's rename or move: every place's): not asked
	// again here, against what a write before it left.
	asked bool
	// tasks: the task files landed with the files (landFiles: their
	// writes first, their stamps, the view held while placed), planned
	// under the task files' lock (TaskFiles.PlanLocked).
	tasks taskfiles.TaskLanding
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
// isn't as it was read) leaves none written. landed: each file written's
// stamp as placed, what a write after it rests on (SetAsideOp), and the
// version made.
func (cn *Content) landFiles(user access.Asker, files []fileLand, before fileWrites, l store.Landing) (written []string, landed filesLanded, err error) {
	over := map[string]*string{} // the texts the pages will hold, nil for one taken away
	for _, f := range files {
		if f.body == nil && f.from == "" { // an upload's bytes are no page a guide pulls in; a move is asked by its caller
			over[f.path] = f.text
		}
	}
	if err := cn.beforeWrites(user, before, over); err != nil {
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
	if len(before.tasks.Touched) > 0 { // the tasks it changes named in its trailers, as a task write's
		l.Message = history.WithTrailers(l.Message, history.TaskTrailers(before.tasks.Touched))
	}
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

// beforeWrites: what landFiles does before its first write: the guide's
// pulls asked of every file it writes (over), unless w asked them, then
// w.first.
func (cn *Content) beforeWrites(user access.Asker, w fileWrites, over map[string]*string) error {
	if !w.asked {
		if err := cn.GuidePullsRefused(user, over); err != nil {
			return err
		}
	}
	if w.first != nil {
		if err := w.first(); err != nil {
			return err
		}
	}
	return nil
}

// theirPlace: what landTheirs, or a list's op (landApart), lands in one
// place: its pages, its task files and its registries pending
// (WriteListsOf).
type theirPlace struct {
	pages []pagefiles.FileWrite
	tasks []taskfiles.File
	regs  []string
}

// landPlace: the landing of one place's links (landTheirs, landApart):
// its pages, each expecting its read's stamp (at), its task files whose
// tasks change (PlanFilesLocked, by change) and its registries pending
// (WithPendingLocked), in one landing of Zonewiki's with message, which
// asks no room (it re-points what is there, as an edit); none where
// nothing changes. A task file's text not yet in a version is committed
// first in its writer's name (catchUpTaskFiles), never as Zonewiki's.
// written: the files placed, also where the error says
// they are uncommitted (pagefiles.WrittenAnyway); unread: the task files
// that couldn't be read, left as they lie.
func (cn *Content) landPlace(p *theirPlace, at map[string]storage.Stamp, message string, change func(access.Owner, *taskfiles.Task) bool) (written []string, unread, err error) {
	tasks, unread, err := cn.TaskFiles.PlanFilesLocked(p.tasks, change)
	if err == nil {
		err = cn.catchUpTaskFiles(tasks)
	}
	if err == nil {
		tasks, err = cn.TaskFiles.WithPendingLocked(tasks, p.regs...)
	}
	if err != nil {
		return nil, unread, err
	}
	if len(tasks.Writes) == 0 && len(p.pages) == 0 {
		return nil, unread, nil
	}
	var files []fileLand
	for _, f := range p.pages {
		files = append(files, fileLand{path: f.Path, text: f.Text, at: at[f.Path]})
	}
	written, landed, err := cn.landFiles(access.Asker{}, files, fileWrites{asked: true, tasks: tasks}, store.Landing{Message: message, Quiet: true, AsksNoRoom: true})
	if tasks.Settle != nil {
		tasks.Settle(landed.d, err)
	}
	return written, unread, err
}

// placeLanding: what Zonewiki lands in one place after a list's op
// (landApart): the place, its files (theirPlace) and the stamps its
// pages were read at.
type placeLanding struct {
	place place.Place
	theirPlace
	at map[string]storage.Stamp
}

// pinsApart: theirs (listFilesApart), the registries pending of a list's
// creation or deletion (users' pins), as landApart's places.
func pinsApart(theirs []placeFiles) []placeLanding {
	out := make([]placeLanding, len(theirs))
	for i, t := range theirs {
		out[i] = placeLanding{place: t.place, theirPlace: theirPlace{regs: t.files}}
	}
	return out
}

// landApart lands each place of theirs as Zonewiki's (landPlace: its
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
func (cn *Content) landApart(user access.Asker, message string, theirs []placeLanding, change func(access.Owner, *taskfiles.Task) bool) error {
	var told []error
	notSaved := false
	for _, t := range theirs {
		_, unread, err := cn.landPlace(&t.theirPlace, t.at, message, change)
		for _, e := range []error{unread, err} {
			if e == nil {
				continue
			}
			oplog.Logf("%s: %v", message, e)
			if !cn.Sees(t.place, user) {
				continue
			}
			if !errors.Is(e, storage.ErrNotCommitted) && !errors.Is(e, storage.ErrTakeBack) {
				e, notSaved = pagefiles.WriteFailed(msgListsNotSaved.With().String(), e), true
			}
			told = append(told, e)
		}
	}
	if notSaved {
		return pagefiles.MadeInPart(msgListsMadeInPart.With().String(), errors.Join(told...))
	}
	return pagefiles.NotCommitted(errors.Join(told...))
}

// followsInto: linksInto's rule for what is now in the places to (where
// moved pages are, where a renamed or moved list is): whether the text of
// a place names it there, written by mover's move or rename.
func (cn *Content) followsInto(mover access.Asker, to []place.Place) func(place.Place) bool {
	narrowed, s := cn.ReachesLess(mover), cn.SettingsUnder(mover)
	seen := map[place.Place]bool{}
	return func(q place.Place) bool {
		in, ok := seen[q]
		if !ok {
			in = mover.Name != "" && cn.Own(q, mover) ||
				(!narrowed || cn.Sees(q, mover)) && !s.ReadByNoOne(q) &&
					!slices.ContainsFunc(to, func(p place.Place) bool { return !s.WithinIn(q, p) })
			seen[q] = in
		}
		return in
	}
}

// repointedApart: of the files a move or an append wrote (absolute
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
func (cn *Content) repointedApart(user access.Asker, to []place.Place, own, files []string) (mine []string, theirs []placeFiles) {
	for _, f := range files {
		rel, ok := cn.WikiRel(f)
		if !ok || slices.Contains(own, f) {
			mine = append(mine, f)
			continue
		}
		p, isTasks := cn.placeOfFile(rel)
		writes := isTasks && cn.CanSeePath(user, rel) && cn.MayWriteTasksAt(user, p) == nil ||
			!isTasks && cn.CanWrite(user, strings.TrimSuffix(rel, ".md"))
		if writes && slices.Contains(to, p) {
			mine = append(mine, f)
			continue
		}
		i := slices.IndexFunc(theirs, func(t placeFiles) bool { return t.place == p })
		if i < 0 {
			theirs, i = append(theirs, placeFiles{place: p}), len(theirs)
		}
		theirs[i].files = append(theirs[i].files, f)
	}
	return mine, theirs
}

// placeOfFile: the place whose readers see the file rel (its path from
// the wiki's folder, as git names it) that a move or an append re-points
// links on, or a list's op writes: a task file's or a registry's owner's
// (isTasks), a page's.
func (cn *Content) placeOfFile(rel string) (p place.Place, isTasks bool) {
	if owner, ok := cn.TaskFiles.FileOwner(rel); ok {
		return cn.OwnerPlace(owner), true
	}
	if owner, ok := cn.TaskFiles.ListsOwner(rel); ok {
		return cn.OwnerPlace(owner), true
	}
	return cn.PlaceOf(strings.TrimSuffix(rel, ".md")), false
}

// placeFiles: files of one place (repointedApart).
type placeFiles struct {
	place place.Place
	files []string
}

// catchUpTaskFiles: the task store's CatchUp (catchUpTasks) of the task
// files tasks writes, planned (TaskFiles.PlanFilesLocked: a tag's
// rename, the links a move re-points) by an operation under the task
// files' lock, as every task write does before it writes (writeLocked):
// another writer's text not yet in a version is committed in their name
// first, never taken into this operation's commit. Nothing asked where
// no task file is written; refused where the writers can't be read. The
// catch-up commits a file as it lies, so the stamp the plan expects
// stays.
func (cn *Content) catchUpTaskFiles(tasks taskfiles.TaskLanding) error {
	var paths []string
	for _, w := range tasks.Writes {
		paths = append(paths, filepath.Join(cn.Cfg.Data, filepath.FromSlash(w.Rel))) // as WikiRel reads it
	}
	if cn.TaskFiles.CatchUp == nil || len(paths) == 0 {
		return nil
	}
	return cn.TaskFiles.CatchUp(paths)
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
			a, err := cn.commitAuthorOf(p, "")
			if err != nil {
				return 0, pendingUnknown(err)
			}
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

// commitThere: what the files at paths hold uncommitted (a draft, an
// edit on disk), committed as they are as user's with message, under the
// commit lock (a Landing of Also, the pages' store opened first): the
// one way content commits text it didn't write itself. Who user is, and
// what may go into one commit, its callers decide (a draft's author, a
// private folder's owner, Zonewiki for a group's place the writer
// doesn't see).
func (cn *Content) commitThere(user, message string, paths ...string) error {
	cn.PageStore()
	_, err := cn.LandWrites(context.Background(), store.Landing{User: user, Message: message, Also: paths})
	return err
}

// commitAuthorOf: whom a commit of path's uncommitted text names: who
// wrote it if the store knows (Writer), else fallback; an error where it
// can't say, never fallback in its place.
func (cn *Content) commitAuthorOf(path, fallback string) (string, error) {
	author, err := cn.pathWriter(path)
	if author == "" && err == nil {
		author = fallback
	}
	return author, err
}

// pathWriter: Writer of the file at path ("" outside the wiki).
func (cn *Content) pathWriter(path string) (string, error) {
	rel, ok := cn.WikiRel(path)
	if !ok {
		return "", nil
	}
	return cn.Writer(rel)
}

// taskFilesRewritten: the task files rewrite changes the text of (given
// the files' owner): every owner's, a removed private space's too
// (closedPrivateOwners), none written: what a move or an append writes of
// the tasks, known before it writes (writtenBy, for othersFirst). One
// that can't be read, or a folder that can't be listed, is left out
// here: the landings that write them tell it (landTheirs, moverTasks),
// never read as no tasks there.
func (cn *Content) taskFilesRewritten(rewrite func(owner access.Owner, text string) string) []string {
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	var changed []string
	all, _ := cn.everyTaskFile()
	for _, f := range all {
		tasks, err := cn.TaskFiles.ReadStrict(f.Path)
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

// everyTaskFile: the task files of every owner, a removed private
// space's too (closedPrivateOwners), for the links a page's move or a
// note's append re-points in every task (taskFilesRewritten, landTheirs), and an
// error where a folder couldn't be listed (its files left out).
func (cn *Content) everyTaskFile() ([]taskfiles.File, error) {
	every := cn.TaskFiles.EveryOwner()
	return cn.TaskFiles.Files(append(every, cn.closedPrivateOwners(every)...))
}

// closedPrivateOwners: the private spaces of the users whose task folder
// is there though every (EveryOwner) leaves them out, their file gone
// (removed) or unreadable: their lists are closed, kept as they were for
// Only me of the name to bring back (A private space removed in
// docs/spec/spaces.md), as an ended space's are, which every holds. Only
// a folder the store holds a task folder in: one it can't list all of
// (a link on the way) gives none, logged; a user's folder it can't list
// all folders of is looked through for task folders instead
// (taskFolderParents), so one folder that can't be read hides only its own.
func (cn *Content) closedPrivateOwners(every []access.Owner) []access.Owner {
	var out []access.Owner
	ctx, pages := context.Background(), cn.PageStore()
	for _, u := range tasksyntax.SortedKeys(cn.Settings().Users) {
		folders, err := pages.Folders(ctx, place.UserFolder(u))
		if err != nil {
			oplog.Logf("the folders of %s can't all be listed: its closed task lists are looked for one by one: %v", place.UserFolder(u), err)
			folders = cn.taskFolderParents(place.UserFolder(u))
		}
		slices.Sort(folders)
		for _, f := range folders {
			o, ok := place.FolderOwner(f)
			if !ok || slices.Contains(every, o) {
				continue
			}
			held := false
			err := cn.FileStore().Entries(ctx, storage.Under(f+"/"+taskfiles.DirName), func(storage.Entry) bool {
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
func (cn *Content) taskFolderParents(under string) []string {
	var out []string
	err := cn.FileStore().Entries(context.Background(), storage.Under(under), func(e storage.Entry) bool {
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
