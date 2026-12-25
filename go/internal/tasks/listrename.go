// A list's rename, and the plan a list's move to another space shares
// with it (Renaming a list, Moving a task or a list to another space in
// docs/spec/tasks.md): what it will do worked out under the task files'
// lock before anything is written (listRenamePlan: the registries, the
// task files and the pages that name the list, and their new texts), then
// written in one commit, and Zonewiki's of each other place right after
// (ApplyListRename, landListPlace, LandApart), with the pins that follow it.

package tasks

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// listRename: what a rename did, as far as its user may see.
type listRename struct {
	Ref   string   // the list's address now (ListRef)
	Tasks int      // the tasks in it
	Pages []string // the pages whose embeds and links were re-pointed
}

// listRenameTasks: a task file a list's rename writes, whose it is, with
// its tasks as they will be.
type listRenameTasks struct {
	path  string
	owner access.Owner
	Tasks []*access.Task
}

// listRenamePage: a page a list's rename writes, with its new text and
// the stamp of the read it rests on, which its landing expects.
type listRenamePage struct {
	pagefiles.PageFile
	Text string
	at   storage.Stamp
}

// listRenamePlan: what a list's rename will do, worked out under the task
// files' lock and not yet done (PlanListRename): the registries that name
// the list, the list already renamed in its owner's; the task files whose
// tasks it changes (the list's own, and those whose text names it); the
// pages whose text names it, with their new text; and what the rename will
// say it did, but for how user names the list then, which only the write
// can say. Making it writes nothing, so it can be looked at;
// ApplyListRename does it.
type listRenamePlan struct {
	l      tasksyntax.ListInfo    // the list, as it was
	to     access.Owner           // whose it is then: its own place's, or another's it moves to
	name   string                 // its new name
	into   func(place.Place) bool // whether a place's text names it anew (FollowsInto)
	owners []access.Owner         // whose tasks' text it is renamed in
	pins   []access.Owner         // whose registries name it: its place's, and theirs who see it (their pins)
	regs   map[access.Owner]*taskfiles.Registry
	regAt  map[access.Owner]string      // each registry's stamp, looked at before its read (RegistryStamp)
	check  []func(pages []string) error // a door's own, asked before anything is written (listPlanAsked)
	Tasks  []listRenameTasks
	Pages  []listRenamePage
	Done   *listRename
}

// RenameListOp renames the list user names ref to newName: in its
// registry, on its tasks (open, closed, archived), in the users' pins, and
// where pages and tasks' text name it ([[tasks: list=…]], /tasks?list=),
// in one commit, and Zonewiki's of each other place right after
// (ApplyListRename). A name of
// another list of its space is refused: two lists are made one by deleting
// one into the other. Text names it anew only where every reader sees the
// list, and in user's own personal space (FollowsInto, as a moved page's
// links follow): a page or a task of a place some of whose readers don't
// see it keeps the old address, which tells them nothing of it; and, as
// their follows, the pins of everyone who sees it (PinOwners). A private
// list's only its owner's.
//
// check (a door's own, optional) is asked before anything is written, with
// the pages the rename will change as far as user sees them: its refusal
// stops the rename (an assistant's guides, checkGuides).
func (tk *Tasks) RenameListOp(ph shared.PagesHeld, user access.Asker, ref, newName string, suffix commitwords.Subject, check ...func(pages []string) error) (*listRename, error) {
	if err := tk.CheckHeld(ph, "RenameListOp"); err != nil {
		return nil, err
	}
	tk.TaskFiles.Lock() // who manages it asked under the lock its writes take
	defer tk.TaskFiles.Unlock()
	l, name, err := tk.ListRenameAsked(user, ref, newName)
	if err != nil {
		return nil, err
	}
	plan, err := tk.PlanListRename(user, l, name)
	if err != nil {
		return nil, err
	}
	plan.check = check
	return tk.ApplyListRename(ph, user, plan, suffix)
}

// CheckListRename: why RenameListOp of the same list to newName would be
// refused, nil when it would go on; nothing is written. Rename…'s dialog
// says its refusal again from it, of the name alone.
func (tk *Tasks) CheckListRename(user access.Asker, ref, newName string) error {
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	l, name, err := tk.ListRenameAsked(user, ref, newName)
	if err != nil {
		return err
	}
	_, err = tk.PlanListRename(user, l, name)
	return err
}

// ListRenameAsked: the list user names ref, one they may manage, and
// newName made a list's name, as what user asks to rename: refused when
// it is the list's name already, general where user doesn't own its place
// (generalNameRefused), or one of another list of its space.
// Asked under the task files' lock, which the caller holds.
func (tk *Tasks) ListRenameAsked(user access.Asker, ref, newName string) (tasksyntax.ListInfo, string, error) {
	lists := tk.TaskLists(user)
	l, err := tk.listForManage(user, ref, lists)
	if err != nil {
		return tasksyntax.ListInfo{}, "", err
	}
	name, err := tasksyntax.CheckListName(newName)
	if err != nil {
		return tasksyntax.ListInfo{}, "", err
	}
	if name == l.Name {
		return tasksyntax.ListInfo{}, "", refusal.RefuseAs(refusal.RefusedUnchanged, msgListRenameUnchanged, name)
	}
	if err := tk.GeneralNameRefused(user, name, l.Owner, false); err != nil {
		return tasksyntax.ListInfo{}, "", err
	}
	if tasksyntax.NameTaken(name, l.Owner, lists, l.Ref) {
		return tasksyntax.ListInfo{}, "", refusal.RefuseAs(refusal.RefusedExists, msgListRenameExists, name, l.Name)
	}
	return l, name, nil
}

// PlanListRename: what renaming the list l to name takes, read under the
// task files' lock, which the caller holds until the plan is done: the
// registries that name it (newListPlan), refused where the lists changed
// since they were read or another list of its space has the name; then the
// tasks and pages whose text names it (scanTasks, ScanPages). Nothing is
// written.
func (tk *Tasks) PlanListRename(user access.Asker, l tasksyntax.ListInfo, name string) (*listRenamePlan, error) {
	plan, err := tk.newListPlan(user, l, l.Owner, name)
	if err != nil {
		return nil, err
	}
	reg := plan.regs[l.Owner]
	entry := reg.Find(l.Name)
	if entry == nil || reg.Find(name) != nil {
		return nil, ErrListsChanged
	}
	if tasksyntax.RegTaken(reg, name, l.Name) {
		return nil, refusal.RefuseAs(refusal.RefusedExists, msgListExists, name)
	}
	if tasksyntax.IsGeneral(entry.Name) {
		// Its owners were read as none (tasksyntax.ListInfoOf): owners an older Zonewiki
		// or who made it left in its entry don't come to manage it under
		// its new name.
		entry.SetOwners(nil)
	}
	entry.Name = name
	if err := plan.scanTasks(tk); err != nil {
		return nil, err
	}
	if err := plan.scanPages(tk, user); err != nil {
		return nil, err
	}
	return plan, nil
}

// newListPlan: the plan (nothing scanned yet) of the list l's new
// address, the list name of to (l's own place: a rename; another: a move
// there), read under the task files' lock: the places whose text names it
// anew, where every reader sees it where it is then (FollowsInto); whose
// tasks' text that is, its own place's always (its tasks say its name, and
// go where it goes); and the registries of its place, of to, and of who sees it
// there and is such a place (PinOwners).
func (tk *Tasks) newListPlan(user access.Asker, l tasksyntax.ListInfo, to access.Owner, name string) (*listRenamePlan, error) {
	into := tk.FollowsInto(user, []place.Place{tk.OwnerPlace(to)})
	var owners []access.Owner
	for _, o := range tk.TaskFiles.EveryOwner() {
		if o == l.Owner || into(tk.OwnerPlace(o)) {
			owners = append(owners, o)
		}
	}
	pins := []access.Owner{l.Owner}
	if to != l.Owner {
		pins = append(pins, to)
	}
	for _, o := range tk.PinOwners(tasksyntax.ListInfo{Owner: to}) {
		if !slices.Contains(pins, o) && into(tk.OwnerPlace(o)) {
			pins = append(pins, o)
		}
	}
	regs, regAt := map[access.Owner]*taskfiles.Registry{}, map[access.Owner]string{}
	for _, o := range pins {
		var err error
		if regAt[o], err = tk.TaskFiles.RegistryStamp(o); err != nil {
			return nil, err
		}
		if regs[o], err = tk.TaskFiles.ReadListsStrict(o); err != nil {
			return nil, err
		}
	}
	return &listRenamePlan{l: l, to: to, name: name, into: into, owners: owners, pins: pins, regs: regs, regAt: regAt, Done: &listRename{Ref: tasksyntax.ListRef(to, name)}}, nil
}

// renameFor: how the text and the pins of owner o (the pages and tasks of
// its space, its registry) name the list before and after: an address that
// names it, read in the space it is read in (private/ as o's own, for a user
// o), keeps its spelling with the new name, or after a move is its address
// there as that space writes it (ListRefOn); any other stays.
func (p *listRenamePlan) renameFor(o access.Owner) func(ref string, home access.Owner) string {
	return func(r string, home access.Owner) string {
		if !addressNames(r, home, o, p.l) {
			return r
		}
		if p.to != p.l.Owner {
			return tasksyntax.ListRefOn(p.to, p.name, home)
		}
		a := tasksyntax.ParseListAddress(r)
		a.Name = p.name
		return a.String()
	}
}

// addressNames: the address ref, read in the space home by the owner o (whose
// own private/ is), names the list l.
func addressNames(ref string, home, o access.Owner, l tasksyntax.ListInfo) bool {
	owner, name, ok := tasksyntax.AddressedList(ref, home, o)
	return ok && owner == l.Owner && name == l.Name
}

// pinsRenamed: what a registry's pins (addresses where there is no page)
// become by rename.
func pinsRenamed(rename func(ref string, home access.Owner) string) func(string) string {
	return func(r string) string { return rename(r, taskmodel.SharedOwner()) }
}

// scanTasks: the tasks in the plan: the list's own (their list renamed;
// moved, they are the move's own write: ownTextMoved), and the text of
// every task of a place that names it anew (into).
func (p *listRenamePlan) scanTasks(tk *Tasks) error {
	files, err := tk.TaskFiles.Files(p.owners)
	if err != nil {
		return UnlistedTaskFiles(err)
	}
	for _, f := range files {
		tasks, err := tk.TaskFiles.ReadStrict(f.Path)
		if err != nil {
			return err
		}
		changed, follows := false, p.into(tk.OwnerPlace(f.Owner))
		for _, t := range tasks {
			own, c := p.renameTask(f.Owner, follows, t)
			if own && c {
				p.Done.Tasks++
			}
			changed = changed || c
		}
		if changed {
			p.Tasks = append(p.Tasks, listRenameTasks{f.Path, f.Owner, tasks})
		}
	}
	return nil
}

// renameTask: what the rename does to the task t of owner o, whose text
// names the list anew where follows (into): the list's own says its new
// name (moved, it is the move's own write: ownTextMoved), and the text of
// each that follows is re-pointed (renameText). own: t is the list's own;
// changed: t changed. scanTasks' dry run, and the landing's change of the
// tasks read for its write.
func (p *listRenamePlan) renameTask(o access.Owner, follows bool, t *access.Task) (own, changed bool) {
	own = o == p.l.Owner && t.List == p.l.Name
	if own && p.to != p.l.Owner || !own && !follows {
		return own, false
	}
	if own {
		t.List = p.name
	}
	return own, p.renameText(t, o, o) || own
}

// renameText: the text of the task t of owner o, read in the space home,
// with what names the list renamed (renameFor); true when it changed.
func (p *listRenamePlan) renameText(t *access.Task, o, home access.Owner) bool {
	changed := false
	for _, field := range []*string{&t.Title, &t.Description} {
		if n := tasksyntax.RenameListInText(*field, home, p.renameFor(o)); n != *field {
			*field, changed = n, true
		}
	}
	return changed
}

// ownTextMoved: of tasks (read for the move's write), the moving list's
// own with their text read where they go, as every reader of them reads
// it then. Re-pointed in the write that moves them, not before: the
// history of the space they leave holds them as they were there, and
// nothing is written into its files that names the list's new place.
func (p *listRenamePlan) ownTextMoved(tasks []*access.Task) {
	for _, t := range tasks {
		if t.Owner == p.l.Owner && t.List == p.l.Name {
			p.renameText(t, p.l.Owner, p.to)
		}
	}
}

// scanPages: the pages in the plan: those of the places whose text names
// the list anew (into), but a guide user doesn't write (GuideRefused, as a
// moved page's links), each with its new text and its read's stamp;
// those user sees are what the rename will say it changed. Only the spaces into takes are listed
// (PartPages): one of them whose listing fails, or skips a folder,
// refuses it, as a page that can't be read does: never a rename that
// leaves pages it didn't see naming the old address. A space whose
// readers don't all see the list is never looked at.
func (p *listRenamePlan) scanPages(tk *Tasks, user access.Asker) error {
	pages, unlisted := tk.PartPages(p.into)
	for _, part := range unlisted {
		oplog.Logf("rename of list #%s: %v", p.l.Name, part)
		if !storage.OnlyPagesSkipped(part.Err) { // a page's name on no file: no text to rewrite
			return refusal.Refuse(shared.MsgRenamePagesUnlisted)
		}
	}
	for _, page := range pages {
		o := tk.ListsOwnerAt(page.Slug)
		if !p.into(tk.PlaceOf(page.Slug)) || tk.GuideRefused(user, page.Slug) {
			continue
		}
		text, at, err := tk.PageStore().Read(context.Background(), page.Slug)
		if err != nil {
			oplog.Logf("rename of list #%s: %v", p.l.Name, err)
			return refusal.Refuse(shared.MsgRenamePageUnreadable)
		}
		if n := tasksyntax.RenameListInText(text, o, p.renameFor(o)); n != text {
			p.Pages = append(p.Pages, listRenamePage{page, n, at})
			if tk.CanSee(user, page.Slug) {
				p.Done.Pages = append(p.Done.Pages, page.Slug)
			}
		}
	}
	return nil
}

// ApplyListRename does what plan says, under the task files' lock the
// caller still holds, nothing written above the store: what it asks and
// pends first (listPlanAsked); then the list's place in one landing by
// user (landListPlace), and each other place in one of Zonewiki's right
// after (LandApart). The list's landing refused, nothing lands anywhere
// (the registries pended are dropped at Unlock): no other place names
// an address no list has. Once it is placed (committed or not), who
// followed the list follows it by its new name, whatever the other
// places' landings do. Taken back in part, the list still standing under
// its old name (listStands), who follows it and every other place keep
// that name.
func (tk *Tasks) ApplyListRename(ph shared.PagesHeld, user access.Asker, plan *listRenamePlan, suffix commitwords.Subject) (*listRename, error) {
	if err := tk.CheckHeld(ph, "ApplyListRename"); err != nil {
		return nil, err
	}
	l, name := plan.l, plan.name
	regs, over, err := tk.listPlanAsked(user, plan)
	if err != nil {
		return nil, err
	}
	defer func() { tk.ForgetGuideReadings(slices.Collect(maps.Keys(over))) }()
	own, theirs, err := tk.renameApart(user, plan, regs)
	if err != nil {
		return nil, err
	}
	follows := plan.into(tk.OwnerPlace(l.Owner))
	filed := func([]taskfiles.File) (taskfiles.TaskLanding, error) {
		return tk.TaskFiles.PlanFiledLocked([]access.Owner{l.Owner}, func(t *taskfiles.Task) { plan.renameTask(l.Owner, follows, t) })
	}
	err = listsLanded(tk.landListPlace(ph, user, plan, own, theirs, commitwords.ListRenamed.Say(l.Name, name), suffix, filed))
	if err != nil && !pagefiles.WrittenAnyway(err) {
		return nil, err
	}
	if tk.listStands(l.Owner, l.Name, err) {
		return plan.Done, err // the registries of theirs dropped at Unlock
	}
	tk.listFollowsMoved(l.Owner, l.Name, l.Owner, name) // who followed it follows it by its new name
	return plan.Done, errors.Join(err, tk.LandApart(ph, user, commitwords.RenamedListPointed.Say(), theirs, plan.follows(tk)))
}

// listPlanAsked: what a list's rename or move asks and pends before
// anything lands, nothing written: its door's checks, with the pages it
// changes as far as user sees them (plan.check: an assistant's guides),
// the registries pended (pendRegistries: their paths), the guide's pulls
// asked once of every page of the plan, every place (over: the pages'
// texts, whose guide readings the caller forgets once it landed).
func (tk *Tasks) listPlanAsked(user access.Asker, plan *listRenamePlan) (regs []string, over map[string]*string, err error) {
	for _, ok := range plan.check {
		if err := ok(plan.Done.Pages); err != nil {
			return nil, nil, err
		}
	}
	if regs, err = plan.pendRegistries(tk); err != nil {
		return nil, nil, err
	}
	over = map[string]*string{}
	for i := range plan.Pages {
		over[plan.Pages[i].Path] = &plan.Pages[i].Text
	}
	if err := tk.GuidePullsRefused(user, over); err != nil {
		return nil, nil, err
	}
	return regs, over, nil
}

// follows: what the plan does to a task of owner o that it reads where
// it lies (renameTask: its text re-pointed where o's place names the
// list anew, a renamed list's own filed under its new name), true where
// it changed it: Zonewiki's landings of the other places (LandApart), and
// a move's of the tasks beside where the list goes.
func (p *listRenamePlan) follows(tk *Tasks) func(access.Owner, *taskfiles.Task) bool {
	return func(o access.Owner, t *taskfiles.Task) bool {
		_, changed := p.renameTask(o, p.into(tk.OwnerPlace(o)), t)
		return changed
	}
}

// pendRegistries: plan's registries that change pended (WriteListsOf:
// nothing written), the list's own, the one of the place a move takes it
// to, and those whose pins or own tabs follow it (pinsFollow); their
// paths. One whose stamp is another than before the plan read it (a hand
// edit since) refuses the rename or the move as a
// conflict: its landing expects the file as it is when pended, so what
// was edited before that would be overwritten.
func (p *listRenamePlan) pendRegistries(tk *Tasks) ([]string, error) {
	changed := p.pinsFollow(tk)
	var regs []string
	for _, o := range p.pins {
		if o == p.l.Owner || o == p.to || slices.Contains(changed, o) {
			if at, err := tk.TaskFiles.RegistryStamp(o); err != nil || at != p.regAt[o] {
				oplog.Logf("rename of list #%s: the registry of %s changed since it was read (%v)", p.l.Name, o, err)
				return nil, ErrListsChanged
			}
			path, err := tk.TaskFiles.WriteListsOf(o, p.regs[o])
			if err != nil {
				return nil, err
			}
			regs = append(regs, path...)
		}
	}
	return regs, nil
}

// pinsFollow: plan's registries with their pins and own tabs of the list
// re-pointed (tasksyntax.RenameRefs), not written; the owners of those
// whose pins or own tabs changed.
func (p *listRenamePlan) pinsFollow(tk *Tasks) []access.Owner {
	var changed []access.Owner
	for _, o := range p.pins {
		if tasksyntax.RenameRefs(p.regs[o], pinsRenamed(p.renameFor(o)), tk.TaskFiles.ListsPath(o)) > 0 {
			changed = append(changed, o)
		}
	}
	return changed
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
func (tk *Tasks) renameApart(user access.Asker, plan *listRenamePlan, regs []string) (own shared.PlaceLanding, theirs []shared.PlaceLanding, err error) {
	ownRegs := []string{tk.TaskFiles.ListsPath(plan.l.Owner), tk.TaskFiles.ListsPath(plan.to)}
	own = shared.PlaceLanding{Place: tk.OwnerPlace(plan.to), At: map[string]storage.Stamp{}}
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
			own.Regs = append(own.Regs, r)
		} else {
			paths = append(paths, r)
		}
	}
	mine, apart := tk.listFilesApart(user, plan.to, paths)
	in := func(l *shared.PlaceLanding, f string) {
		p, isPage := pages[f]
		t, isTasks := tasks[f]
		switch {
		case isPage:
			l.Pages, l.At[f] = append(l.Pages, pagefiles.FileWrite{Path: f, Text: &p.Text}), p.at
		case isTasks:
			l.Tasks = append(l.Tasks, t)
		default:
			l.Regs = append(l.Regs, f)
		}
	}
	for _, f := range mine {
		in(&own, f)
	}
	if slices.ContainsFunc(own.Tasks, func(f taskfiles.File) bool { return f.Owner != plan.to || plan.to == plan.l.Owner }) {
		// Another owner's task files in the list's landing's place, which
		// it doesn't plan (a rename plans only the list's owner's, a move
		// only the owner's where it goes), so they would be dropped
		// unlanded. No two owners share a place today: refused, never
		// left out.
		oplog.Logf("list #%s: task files of another owner in its place: %v", plan.l.Name, own.Tasks)
		return own, nil, ErrListsChanged
	}
	for _, a := range apart {
		l := shared.PlaceLanding{Place: a.Place, At: map[string]storage.Stamp{}}
		for _, f := range a.Files {
			in(&l, f)
		}
		theirs = append(theirs, l)
	}
	return own, theirs, nil
}

// landListPlace: the list's landing (own: renameApart), by user, with
// message and suffix (who wrote it through what), all or none where it
// lies in one store: its tasks as tasks plans them, given own's task
// files (a move's, beside where the list goes: movedInMemory; a rename's
// filed into the folder of its new name, PlanFiledLocked; a move's,
// moved, PlanBothLocked: refused whole where one of the files can't be
// read), its registries (WithPendingLocked), its pages, each expecting
// its read's stamp; what every page of the plan held uncommitted kept
// first (keepListPages, which takes from theirs the pages it leaves). It
// asks no room, as no edit does. Where the
// place it leaves is kept in another store than the one it goes to, it
// lands as a sequence (listMoveSequence), the registry it leaves written
// last (registryLast): the new store's part first, then the old one's.
// A rename puts the tasks in the folder of the new name before the
// registry says it (registryBetween).
// Made in part there, it answers shared.ErrTasksMadeInPart: not saved;
// its tasks settled with the store's own answer.
func (tk *Tasks) landListPlace(ph shared.PagesHeld, user access.Asker, plan *listRenamePlan, own shared.PlaceLanding, theirs []shared.PlaceLanding, message, suffix commitwords.Subject, tasks func(beside []taskfiles.File) (taskfiles.TaskLanding, error)) error {
	tl, err := tasks(own.Tasks)
	if err == nil {
		tl, err = tk.TaskFiles.WithPendingLocked(tl, own.Regs...)
	}
	if err != nil {
		if tl.Settle != nil {
			tl.Settle(storage.Landed{}, err)
		}
		return err
	}
	var seq *store.Sequence
	if plan.to != plan.l.Owner {
		tl.Writes, seq = tk.registryLast(plan.l.Owner, tl.Writes), tk.listMoveSequence(plan, message)
	} else {
		tl.Writes = tk.registryBetween(plan.l.Owner, tl.Writes)
	}
	var files []shared.FileLand
	for _, f := range own.Pages {
		files = append(files, shared.FileLand{Path: f.Path, Text: f.Text, At: own.At[f.Path]})
	}
	keep := func() error { return tk.keepListPages(ph, user, plan, own, theirs) }
	_, landed, err := tk.LandFiles(ph, user, files, shared.FileWrites{First: keep, Asked: true, Tasks: tl, Sequence: seq}, store.Landing{User: user.Name, Message: message + suffix, AsksNoRoom: true})
	if tl.Settle != nil {
		tl.Settle(landed.D, cmp.Or(landed.Err, err))
	}
	return err
}

// keepListPages: what the pages of plan held uncommitted kept
// (KeepPendingPages), before anything of it lands. First, together, those
// of the list's landing (own) and of the places user sees: one that can't
// be asked, or committed, refuses the rename or the move. A commit that
// fails is logged by the store, and its error isn't handed on: it is
// storage.ErrNotCommitted, a draft's, which would be read as the list's own
// change made and not committed (listsLanded, the landing's Settle), and
// the other places re-pointed to a list that isn't there. Then the other
// places of theirs, one by one: where one can't, its pages are taken out of
// theirs, so they keep the old address, and it is logged alone, as a
// refusal would tell user that a page they don't see names the list.
func (tk *Tasks) keepListPages(ph shared.PagesHeld, user access.Asker, plan *listRenamePlan, own shared.PlaceLanding, theirs []shared.PlaceLanding) error {
	what := "renaming"
	if plan.to != plan.l.Owner {
		what = "moving" // its name alone: every reader of these pages sees the list by it there
	}
	keep := func(pages []pagefiles.FileWrite) error {
		paths := make([]string, len(pages))
		for i, p := range pages {
			paths[i] = p.Path
		}
		_, err := tk.KeepPendingPages(ph, paths, "pages before "+what+" list #"+plan.l.Name)
		return err
	}
	seen := slices.Clone(own.Pages)
	for _, t := range theirs {
		if tk.Sees(t.Place, user) {
			seen = append(seen, t.Pages...)
		}
	}
	if err := keep(seen); errors.Is(err, storage.ErrNotCommitted) || errors.Is(err, storage.ErrPutBack) {
		return pagefiles.NotCommittedFirst("pages with text not in git yet", errors.New("see Zonewiki's log"))
	} else if err != nil {
		return err
	}
	for i, t := range theirs {
		if tk.Sees(t.Place, user) || len(t.Pages) == 0 {
			continue
		}
		if err := keep(t.Pages); err != nil {
			part, _ := tk.PartOf(t.Pages[0].Path)
			oplog.Logf("%s list #%s: its pages in %s, which the user doesn't see, are left as they are: %v", what, plan.l.Name, part, err)
			theirs[i].Pages = nil
		}
	}
	return nil
}

// registryLast: writes, a list's move's task files and registries
// (landListPlace), with the registry of the place the list leaves
// (owner's) moved last, so that a sequence takes its entry away only
// after every gain landed (the task writes end with their losses).
func (tk *Tasks) registryLast(owner access.Owner, writes []storage.Write) []storage.Write {
	from := tk.registryRel(owner)
	i := slices.IndexFunc(writes, func(w storage.Write) bool { return w.Rel == from })
	if i < 0 {
		return writes
	}
	return append(slices.Delete(slices.Clone(writes), i, i+1), writes[i])
}

// registryBetween: writes, a list's rename's registry and task files
// (landListPlace), with owner's registry moved behind the files the tasks
// go to and before the first one taken away: a kill before the registry is
// written leaves the list under its old name with its files, not a new
// name without a task. A kill beside it leaves each task in two files, of
// which a reader takes the one whose list the registry has (taskfiles'
// unique), until the next write of them drops the other.
func (tk *Tasks) registryBetween(owner access.Owner, writes []storage.Write) []storage.Write {
	from := tk.registryRel(owner)
	i := slices.IndexFunc(writes, func(w storage.Write) bool { return w.Rel == from })
	if i < 0 {
		return writes
	}
	rest := slices.Delete(slices.Clone(writes), i, i+1)
	at := slices.IndexFunc(rest, storage.Write.Removes)
	if at < 0 {
		at = len(rest)
	}
	return slices.Insert(rest, at, writes[i])
}

// registryRel: the wiki's rel of owner's registry.
func (tk *Tasks) registryRel(owner access.Owner) string {
	rel, _ := tk.WikiRel(tk.TaskFiles.ListsPath(owner))
	return filepath.ToSlash(rel)
}

// listMoveSequence: how a list's move (plan) lands where the place it
// leaves is kept in another store than the one it goes to: a move,
// paired by the two registries; the part in the store it goes to said
// in message (the op's own words, which name only that place: its
// store's own), the part it leaves in ListMovedAway, naming neither the
// place nor its group, and a part in any other store (a page of the
// place kept apart from its registry) in MovedListPointed, which names
// neither either; none with the landing's suffix (its summary
// and source: LandSequence keeps only who wrote it). In one store LandSequence lands
// it as one, with the landing's own message.
func (tk *Tasks) listMoveSequence(plan *listRenamePlan, message commitwords.Subject) *store.Sequence {
	from, to := tk.registryRel(plan.l.Owner), tk.registryRel(plan.to)
	return &store.Sequence{Kind: store.SequenceMove, Pairs: [][2]string{{from, to}}, Say: listMoveSays(tk.StoreOf, from, to, plan.l.Name, message)}
}

// listMoveSays: the words of each part of a list's move (listMoveSequence)
// from the registry rel from to the registry rel to, kept where storeOf
// says (Store.StoreOf): the old store's part ListMovedAway, the new
// store's message, a third's (embeds re-pointed there) MovedListPointed,
// which names neither place. Fail closed: where the old store can't be
// told, TasksChanged in every part but the new store's (the old store's
// readers may not see the new place).
func listMoveSays(storeOf func(string) (storage.StoreKey, string, bool), from, to, name string, message commitwords.Subject) func(store.SequencePart) commitwords.Subject {
	away, _, awayOK := storeOf(from)
	there, _, thereOK := storeOf(to)
	return func(p store.SequencePart) commitwords.Subject {
		switch {
		case awayOK && p.Key == away:
			return commitwords.ListMovedAway.Say(name)
		case thereOK && p.Key == there:
			return message
		case awayOK:
			return commitwords.MovedListPointed.Say()
		}
		return commitwords.TasksChanged.Say()
	}
}
