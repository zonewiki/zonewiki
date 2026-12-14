// A move's own landing (MoveWithLinks): the pages it moves, their texts,
// the links beside them it re-points (pages and task files), and the
// copies of the uploads they take along, in one landing of the mover's;
// the links of every other place re-pointed after it; and Zonewiki's
// landing of one place, which a list's op shares (landPlace, landApart),
// and a list rename's own landing (landListPlace).

package content

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasksyntax"
)

// MoveWithLinks moves the pages of pairs (their files, from, to; moves:
// old → new slug; paths: new slug → its file) in one landing of user's
// with message (all or none): each page that keeps its text moved as it
// is (storage.Write.From), one whose text changes (its links re-based,
// its lists kept, its links at the copies of the uploads it takes along:
// planUploads, takenText) written at its new name and taken away at its
// old; the copies, streamed from their files (Write.Body), asking for
// room as any add; the pages and task files beside the moved pages whose
// links user writes (repointedApart; PlanLocked). Each new name expects
// nothing there and each file written over or taken away the stamp it
// was read at, so a page or a file made or changed meanwhile refuses the
// move, nothing moved (msgMoveChangedMeanwhile). A move one of whose
// pages goes where another of its pages is (a chain, a swap) is refused
// as a page there already: a new name is never a page there.
//
// GuidePullsRefused is asked once of everything the move writes, here
// and in the other places, before anything; then first and the other
// users' drafts of what it writes (othersFirst). Once the landing holds,
// the links of every other place are re-pointed (where every reader sees
// where the pages went: linksInto), one landing of Zonewiki's a place,
// "Re-point links to repointTo" (landTheirs): who reads a place learns
// nothing of another. changed: every file whose links changed; linkErr:
// what failed of those (linkErrors, a place's landing that failed
// where user sees it), the move made. err: a refusal or a failure with
// nothing moved, or (pagefiles.WrittenAnyway) moved and not committed,
// the other places then left as they were.
func (cn *Content) MoveWithLinks(user access.Asker, pairs [][2]string, moves, paths map[string]string, message, repointTo string, first func() error) (changed []string, linkErr, err error) {
	plan, err := cn.PlanUploads(moves)
	if err != nil {
		return nil, nil, err // the uploads the pages show can't go along: nothing is written
	}
	if err := movesChained(pairs, paths); err != nil {
		return nil, nil, err
	}
	into, to := cn.linksInto(user, moves), cn.placesOf(slices.Collect(maps.Values(moves))...)
	m, errs, err := cn.movedFiles(user, pairs, moves, paths, into, to, plan)
	if err != nil {
		return nil, nil, err
	}
	rewrite := cn.taskRewrite(user, moves, into)
	written := append(m.written(), cn.taskFilesRewritten(rewrite)...)
	over := m.over()
	if err := cn.GuidePullsRefused(user, over); err != nil {
		return nil, nil, err
	}
	defer func() { cn.ForgetGuideReadings(slices.Collect(maps.Keys(over))) }()
	others, firstErr := cn.othersFirst(user, first, cn.writtenBy(written)), error(nil)
	mine, failed, err := cn.landMove(user, m, plan, to, rewrite, message, func() error { firstErr = others(); return firstErr })
	errs = append(errs, failed)
	if err != nil {
		if pagefiles.WrittenAnyway(err) {
			return mine, cn.linkErrors(user, errs), err
		}
		if cn.ChangedMeanwhile(err) {
			oplog.Logf("a move by %s: %v", user.Name, err)
			return nil, nil, refusal.RefuseAs(refusal.RefusedConflict, msgMoveChangedMeanwhile)
		}
		if _, ok := refusal.RefusalOf(err); ok || err == firstErr { // what first said, as it said it
			return nil, nil, err
		}
		oplog.Logf("a move by %s, nothing moved: %v", user.Name, err)
		return nil, nil, moveNotWritten(moves)
	}
	repointed, theirErr := cn.landTheirs(user, theirLinks{pages: m.theirs, at: m.at, rewrite: rewrite,
		mine: func(o access.Owner) bool { return cn.moverWritesTasks(user, o, to) }}, commitwords.LinksRepointed.Say(repointTo))
	return append(mine, repointed...), moreLinksLeft(cn.linkErrors(user, errs), theirErr), nil
}

// moveNotWritten: the failure of a move's landing with nothing moved,
// told by where its first page (by slug) goes; by none where it moved no
// page (a landing of an empty move that failed).
func moveNotWritten(moves map[string]string) error {
	said := msgMoveNotWrittenNoPage.With().String()
	if keys := tasksyntax.SortedKeys(moves); len(keys) > 0 {
		said = msgMoveNotWritten.With(moves[keys[0]]).String()
	}
	return pagefiles.WriteFailed(said, errors.New("see Zonewiki's log"))
}

// movesChained: a refusal where a page of the move goes where another of
// its pages is (a chain: a/b/b/x to a/b/x while a/b/x goes to a/x; a
// swap), as a page there already, as the checks of a move say of a new
// name taken (checkTarget, CheckFolderPages); nil otherwise. Never one
// page moved onto another.
func movesChained(pairs [][2]string, paths map[string]string) error {
	from := map[string]bool{}
	for _, pr := range pairs {
		from[pr[0]] = true
	}
	var taken []string
	for _, slug := range tasksyntax.SortedKeys(paths) {
		if from[paths[slug]] {
			taken = append(taken, slug)
		}
	}
	if len(taken) > 0 {
		return refusal.RefuseAs(refusal.RefusedExists, msgFolderMovePagesExist, strings.Join(taken, ", "))
	}
	return nil
}

// moveFiles: what a move writes of the pages (movedFiles): the moved
// pages that keep their text (kept: from, to), moved as they are, each
// with the stamp its file was read at (at, by path); the texts of the
// mover's landing (texts: the moved pages' new texts, their old files
// taken away, the re-pointed pages the mover writes beside where the
// pages went, MayFail); and the re-pointed pages of the other places
// (theirs), written after it; dests: every moved page's new file, each
// expected absent (its zero stamp), never at a stamp of at.
type moveFiles struct {
	kept          [][2]string
	keptText      map[string]*string // a page moved as it is: its text as read, by its new file
	texts, theirs []pagefiles.FileWrite
	at            map[string]storage.Stamp
	dests         map[string]bool
}

// over: the texts the files of m hold once the move is made, nil for one
// taken away (a moved page's old file), for the guide's pulls: a page
// moved as it is holds the text its read found (movedText), read once.
func (m moveFiles) over() map[string]*string {
	over := map[string]*string{}
	for _, k := range m.kept {
		over[k[0]], over[k[1]] = nil, m.keptText[k[1]]
	}
	for _, f := range slices.Concat(m.texts, m.theirs) {
		over[f.Path] = f.Text
	}
	return over
}

// written: the files a move writes of the pages, for othersFirst.
func (m moveFiles) written() []string {
	var out []string
	for _, k := range m.kept {
		out = append(out, k[0])
	}
	for _, f := range slices.Concat(m.texts, m.theirs) {
		out = append(out, f.Path)
	}
	return out
}

// movedFiles: what a move writes of every page (moveFiles), each read
// once, before anything moves (movedText). A moved page that can't be
// read refuses the move (err): what it shows of uploads and links is not
// known. Another page that can't be read keeps its links (errs:
// linkErrors).
func (cn *Content) movedFiles(user access.Asker, pairs [][2]string, moves, paths map[string]string, into func(place.Place) bool, to []place.Place, plan UploadPlan) (moveFiles, []error, error) {
	m := moveFiles{at: map[string]storage.Stamp{}, dests: map[string]bool{}, keptText: map[string]*string{}}
	texts := map[string]pagefiles.FileWrite{} // a moved page's new text by its new file
	var repointed []pagefiles.FileWrite
	pages, errs := cn.relinkPages()
	for _, p := range pages {
		f, at, ok, err := cn.movedText(user, p, moves, paths, into, plan)
		_, moving := moves[p.Slug]
		switch {
		case err != nil && moving:
			return m, nil, err
		case err != nil:
			errs = append(errs, err)
		case moving:
			m.at[p.Path] = at
			if ok {
				texts[f.Path] = f
			} else {
				m.keptText[f.Path] = f.Text
			}
		case ok:
			m.at[p.Path] = at
			repointed = append(repointed, f)
		}
	}
	for _, pr := range pairs {
		m.dests[pr[1]] = true
		if _, read := m.at[pr[0]]; !read {
			return m, nil, &pagefiles.FileErr{Path: pr[0], Err: errPagesUnlisted}
		}
		if f, ok := texts[pr[1]]; ok {
			m.texts = append(m.texts, f, pagefiles.FileWrite{Path: pr[0]})
		} else {
			m.kept = append(m.kept, pr)
		}
	}
	var files []string
	for _, f := range repointed {
		files = append(files, f.Path)
	}
	mine, _ := cn.repointedApart(user, to, nil, files)
	for _, f := range repointed {
		if slices.Contains(mine, f.Path) {
			m.texts = append(m.texts, f)
		} else {
			m.theirs = append(m.theirs, f)
		}
	}
	return m, errs, nil
}

// landMove: the mover's landing of m (MoveWithLinks), first done before
// it: m's moves and texts, each with its Expect, the copies of plan not
// there yet (Body; one there expected as it was found), the task files
// the mover writes beside the moved pages (moverTasks, under the task
// files' lock, their view held while placed). mine: the files whose
// links it changed; failed: the MayFail texts that failed and the task
// files that couldn't be planned (their links left).
func (cn *Content) landMove(user access.Asker, m moveFiles, plan UploadPlan, to []place.Place, rewrite func(access.Owner, string) string, message string, first func() error) (mine []string, failed, err error) {
	var files []fileLand
	for _, k := range m.kept {
		files = append(files, fileLand{path: k[1], from: k[0], fromAt: m.at[k[0]]})
	}
	for _, f := range m.texts {
		at := m.at[f.Path]
		if m.dests[f.Path] {
			at = storage.Stamp{} // a moved page's new file: expected absent
		}
		files = append(files, fileLand{path: f.Path, text: f.Text, at: at, mayFail: f.MayFail})
	}
	l := store.Landing{User: user.Name, Message: message}
	for _, c := range plan.Copies {
		if c.There {
			l.Expect = append(l.Expect, storage.Expect{Rel: c.Rel, At: c.at})
			continue
		}
		files = append(files, fileLand{path: filepath.Join(cn.WikiRoot(), filepath.FromSlash(c.Rel)), body: c.body(plan.files), size: c.size})
	}
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	tasks, taskErr := cn.moverTasks(user, to, rewrite)
	written, landed, err := cn.landFiles(user, files, fileWrites{first: first, asked: true, tasks: tasks}, l)
	if tasks.Settle != nil {
		tasks.Settle(landed.d, err)
	}
	for _, f := range m.texts {
		if f.Text != nil && slices.Contains(written, f.Path) {
			mine = append(mine, f.Path)
		}
	}
	for _, w := range tasks.Writes {
		if p := filepath.Join(cn.WikiRoot(), filepath.FromSlash(w.Rel)); slices.Contains(written, p) {
			mine = append(mine, p)
		}
	}
	return mine, errors.Join(taskErr, landed.failed), err
}

// moverWritesTasks: owner's task files are the mover's to re-point in
// their landing: they see and write them (TaskFiles.Owners,
// MayWriteTasksAt), where the pages went (a place of to), as
// repointedApart has a page beside them.
func (cn *Content) moverWritesTasks(user access.Asker, owner access.Owner, to []place.Place) bool {
	p := cn.OwnerPlace(owner)
	return slices.Contains(to, p) && slices.Contains(cn.TaskFiles.Owners(user), owner) && cn.MayWriteTasksAt(user, p) == nil
}

// moverTasks: the write of the tasks whose links rewrite changes, of
// the owners whose files the mover re-points in their landing
// (moverWritesTasks), read for it and planned for the landing
// (PlanLocked: those owners' files alone, so the landing writes no task
// file outside where the pages went, and only files whose tasks change
// are written); none where no task changes. Under the task files' lock.
// An error (a file of those owners' that can't be read) plans none: the
// move goes on, their links left (linkErrors).
func (cn *Content) moverTasks(user access.Asker, to []place.Place, rewrite func(access.Owner, string) string) (taskfiles.TaskLanding, error) {
	var owners []access.Owner
	for _, o := range cn.TaskFiles.Owners(user) {
		if cn.moverWritesTasks(user, o, to) {
			owners = append(owners, o)
		}
	}
	if len(owners) == 0 {
		return taskfiles.TaskLanding{}, nil
	}
	return cn.TaskFiles.PlanLocked(user, owners, func(t *taskfiles.Task) bool { return rewriteTask(rewrite, t.Owner, t) })
}

// rewriteTask: the task t of owner's files with its title's and
// description's links as rewrite gives them; whether it changed it.
func rewriteTask(rewrite func(access.Owner, string) string, owner access.Owner, t *taskfiles.Task) bool {
	changes := false
	for _, field := range []*string{&t.Title, &t.Description} {
		if n := rewrite(owner, *field); *field != "" && n != *field {
			*field, changes = n, true
		}
	}
	return changes
}

// taskRewrite: what a move does to a task's text, given its files'
// owner: its links to the pages moved pointed at their new slugs, where
// every reader of those files sees where they went (into); else as it
// is.
func (cn *Content) taskRewrite(user access.Asker, moves map[string]string, into func(place.Place) bool) func(access.Owner, string) string {
	return func(owner access.Owner, text string) string {
		readers := cn.TaskReaders(owner)
		if !into(readers) {
			return text
		}
		for _, o := range tasksyntax.SortedKeys(moves) {
			text = cn.rewriteLinksSeenBy(cn.SettingsUnder(user), text, o, moves[o], "", "", readers)
		}
		return text
	}
}

// theirLinks: what a move or an append re-points outside the mover's
// landing (landTheirs): the pages (each read at at) and the task files
// of every owner whose files that landing doesn't write (mine), the
// tasks' texts by rewrite.
type theirLinks struct {
	pages   []pagefiles.FileWrite
	at      map[string]storage.Stamp
	mine    func(access.Owner) bool
	rewrite func(access.Owner, string) string
}

// theirPlace: what landTheirs, or a list's op (landApart), lands in one
// place: its pages, its task files and its registries pending
// (WriteListsOf).
type theirPlace struct {
	pages []pagefiles.FileWrite
	tasks []taskfiles.File
	regs  []string
}

// landTheirs re-points the links of t, one landing a place (the place
// whose readers see the file: placeOfFile, OwnerPlace), as Zonewiki's
// (User "", Quiet), with message, which names only where the pages went
// (linksInto): so no commit holds files of a place only some of its
// readers see, and no reader learns from one of Zonewiki's that another
// place's pages linked too. Each place all or none: every file there
// expects the stamp it was read at, so a hand edit after the read
// refuses it, never overwritten. A task file there that can't be read
// keeps its links, as a page that couldn't be (the caller's linkErrors),
// and doesn't stop the others (PlanFilesLocked): never read as nothing
// to re-point, it is told. written: the files placed. err: a LinksLeft
// of the places whose landing failed, or one of whose task files
// couldn't be read, that user sees (each logged; of one they don't,
// being told would say that a page or a task there linked), nil for
// none. Under the task files' lock.
func (cn *Content) landTheirs(user access.Asker, t theirLinks, message string) (written []string, err error) {
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	var order []place.Place
	places := map[place.Place]*theirPlace{}
	in := func(p place.Place) *theirPlace {
		if places[p] == nil {
			order, places[p] = append(order, p), &theirPlace{}
		}
		return places[p]
	}
	for _, f := range t.pages {
		rel, _ := cn.WikiRel(f.Path)
		p, _ := cn.placeOfFile(filepath.ToSlash(rel))
		in(p).pages = append(in(p).pages, f)
	}
	files, listErr := cn.everyTaskFile()
	for _, f := range files {
		if !t.mine(f.Owner) {
			p := in(cn.OwnerPlace(f.Owner))
			p.tasks = append(p.tasks, f)
		}
	}
	left := &LinksLeft{left: listErr != nil}
	told := []error{listErr} // a folder that can't be listed: its tasks' links left
	for _, p := range order {
		w, unread, err := cn.landPlace(places[p], t.at, message, func(o access.Owner, task *taskfiles.Task) bool { return rewriteTask(t.rewrite, o, task) })
		written = append(written, w...)
		for _, e := range []error{unread, err} {
			if e == nil {
				continue
			}
			oplog.Logf("%s: %v", message, e)
			if cn.Sees(p, user) {
				told = append(told, e)
				left.uncommitted = left.uncommitted || pagefiles.WrittenAnyway(e)
				left.left = left.left || !pagefiles.WrittenAnyway(e)
			}
		}
	}
	if left.err = errors.Join(told...); left.err == nil {
		return written, nil
	}
	return written, left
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

// renameApart: plan's files by landing (listFilesApart): own, those of
// the list's landing, by user, in the place of plan.to (the list's own
// for a rename, the one it goes to for a move): the pages there user
// writes, the registries of the list's place and of where it goes, and
// the task files there of the move's: a move plans every task file of
// user's (PlanBothLocked), a rename every one of the list's owner
// (PlanFiledLocked), so none of them is ever another landing's; theirs,
// every other file by place, for Zonewiki's landings after it (other
// users' pins, other places' pages and task files, a move's re-pointed
// task files of the place it leaves, and the pages of plan.to's place
// user doesn't write).
func (cn *Content) renameApart(user access.Asker, plan *listRenamePlan, regs []string) (own placeLanding, theirs []placeLanding, err error) {
	ownRegs := []string{cn.TaskFiles.ListsPath(plan.l.Owner), cn.TaskFiles.ListsPath(plan.to)}
	own = placeLanding{place: cn.OwnerPlace(plan.to), at: map[string]storage.Stamp{}}
	pages, tasks := map[string]listRenamePage{}, map[string]taskfiles.File{}
	var paths []string
	for _, p := range plan.Pages {
		pages[p.Path], paths = p, append(paths, p.Path)
	}
	for _, f := range plan.Tasks {
		if f.owner != plan.l.Owner || plan.to != plan.l.Owner {
			tasks[f.path], paths = taskfiles.File{Path: f.path, Owner: f.owner}, append(paths, f.path)
		}
	}
	for _, r := range regs {
		if slices.Contains(ownRegs, r) {
			own.regs = append(own.regs, r)
		} else {
			paths = append(paths, r)
		}
	}
	mine, apart := cn.listFilesApart(user, plan.to, paths)
	in := func(l *placeLanding, f string) {
		p, isPage := pages[f]
		t, isTasks := tasks[f]
		switch {
		case isPage:
			l.pages, l.at[f] = append(l.pages, pagefiles.FileWrite{Path: f, Text: &p.Text}), p.at
		case isTasks:
			l.tasks = append(l.tasks, t)
		default:
			l.regs = append(l.regs, f)
		}
	}
	for _, f := range mine {
		in(&own, f)
	}
	if slices.ContainsFunc(own.tasks, func(f taskfiles.File) bool { return f.Owner != plan.to || plan.to == plan.l.Owner }) {
		// Another owner's task files in the list's landing's place, which
		// it doesn't plan (a rename plans only the list's owner's, a move
		// only the owner's where it goes), so they would be dropped
		// unlanded. No two owners share a place today: refused, never
		// left out.
		oplog.Logf("list #%s: task files of another owner in its place: %v", plan.l.Name, own.tasks)
		return own, nil, refusal.RefuseAs(refusal.RefusedConflict, MsgListsChanged)
	}
	for _, a := range apart {
		l := placeLanding{place: a.place, at: map[string]storage.Stamp{}}
		for _, f := range a.files {
			in(&l, f)
		}
		theirs = append(theirs, l)
	}
	return own, theirs, nil
}

// landListPlace: the list's landing (own: renameApart), by user, with
// message, all or none: its tasks as tasks plans them, given own's task
// files (a move's, beside where the list goes: movedInMemory; a rename's filed
// into the folder of its new name, PlanFiledLocked; a move's, moved,
// PlanBothLocked: refused whole where one of the files can't be read),
// its registries (WithPendingLocked), its pages, each expecting its
// read's stamp; what every page of the plan held uncommitted kept first
// (KeepPendingPages). It asks no room, as no edit does.
func (cn *Content) landListPlace(user access.Asker, plan *listRenamePlan, own placeLanding, message string, tasks func(beside []taskfiles.File) (taskfiles.TaskLanding, error)) error {
	tl, err := tasks(own.tasks)
	if err == nil {
		if tl, err = cn.TaskFiles.WithPendingLocked(tl, own.regs...); err != nil && tl.Settle != nil {
			tl.Settle(storage.Landed{}, err)
		}
	}
	if err != nil {
		return err
	}
	var files []fileLand
	for _, f := range own.pages {
		files = append(files, fileLand{path: f.Path, text: f.Text, at: own.at[f.Path]})
	}
	paths := make([]string, len(plan.Pages))
	for i, p := range plan.Pages {
		paths[i] = p.Path
	}
	what := "renaming"
	if plan.to != plan.l.Owner {
		what = "moving" // its name alone: every reader of these pages sees the list by it there
	}
	keep := func() error {
		_, err := cn.KeepPendingPages(paths, "pages before "+what+" list #"+plan.l.Name)
		return err
	}
	_, landed, err := cn.landFiles(user, files, fileWrites{first: keep, asked: true, tasks: tl}, store.Landing{User: user.Name, Message: message, AsksNoRoom: true})
	if tl.Settle != nil {
		tl.Settle(landed.d, err)
	}
	return err
}

// movedText: what a move (MoveWithLinks) writes of the page p, and the
// stamp of its read: its links to the pages moved re-based, where every
// reader of where it is now sees where they went (into; a guide the
// mover doesn't write keeps its own), and for a page that moves, its
// lists kept (listsKept) and its links to the uploads it takes along
// pointing at their copies (plan, takenText); a moved page is read
// always (its stamp, which its move expects). ok false: it stays as it
// is.
func (cn *Content) movedText(user access.Asker, p pagefiles.PageFile, moves, paths map[string]string, into func(place.Place) bool, plan UploadPlan) (pagefiles.FileWrite, storage.Stamp, bool, error) {
	newSlug, path := p.Slug, p.Path
	n, moving := moves[p.Slug]
	if moving {
		newSlug, path = n, paths[n]
	}
	rebase := into(cn.PlaceOf(newSlug)) && (moving || !cn.GuideRefused(user, p.Slug))
	if !rebase && !moving {
		return pagefiles.FileWrite{}, storage.Stamp{}, false, nil
	}
	content, at, err := cn.PageStore().Read(context.Background(), p.Slug)
	if err != nil {
		return pagefiles.FileWrite{}, at, false, &pagefiles.FileErr{Path: p.Path, Err: err}
	}
	text := content
	if rebase {
		text = cn.rebaseLinks(cn.SettingsUnder(user), content, p.Slug, newSlug, moves)
	}
	if moving {
		text = TakenText(plan, p.Slug, cn.PlaceOf(newSlug), cn.listsKept(text, p.Slug, newSlug))
	}
	return pagefiles.FileWrite{Path: path, Text: &text, MayFail: !moving}, at, text != content, nil
}
