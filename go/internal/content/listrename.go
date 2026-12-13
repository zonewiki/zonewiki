// A list's rename, and the plan a list's move to another space shares
// with it (Renaming a list, Moving a task or a list to another space in
// docs/spec/tasks.md): what it will do worked out under the task files'
// lock before anything is written (listRenamePlan: the registries, the
// task files and the pages that name the list, and their new texts), then
// written in one commit, and Zonewiki's of each other place right after
// (ApplyListRename, writeListRefs), with the pins that follow it.

package content

import (
	"context"
	"errors"
	"maps"
	"slices"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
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
	into   func(place.Place) bool // whether a place's text names it anew (followsInto)
	owners []access.Owner         // whose tasks' text it is renamed in
	pins   []access.Owner         // whose registries name it: its place's, and theirs who see it (their pins)
	regs   map[access.Owner]*taskfiles.Registry
	regAt  map[access.Owner]string      // each registry's stamp, looked at before its read (RegistryStamp)
	check  []func(pages []string) error // a door's own, asked before anything is written (writeListRefs)
	Tasks  []listRenameTasks
	Pages  []listRenamePage
	Done   *listRename
}

// RenameListOp renames the list user names ref to newName: in its
// registry, on its tasks (open, closed, archived), in the users' pins, and
// where pages and tasks' text name it ([[tasks: list=…]], /tasks?list=),
// in one commit, and Zonewiki's of each other place right after
// (ApplyListRename). The door holds PagesMu (it writes pages). A name of
// another list of its space is refused: two lists are made one by deleting
// one into the other. Text names it anew only where every reader sees the
// list, and in user's own personal space (followsInto, as a moved page's
// links follow): a page or a task of a place some of whose readers don't
// see it keeps the old address, which tells them nothing of it; and, as
// their follows, the pins of everyone who sees it (PinOwners). A private
// list's only its owner's.
//
// check (a door's own, optional) is asked before anything is written, with
// the pages the rename will change as far as user sees them: its refusal
// stops the rename (an assistant's guides, checkGuides).
func (cn *Content) RenameListOp(user access.Asker, ref, newName, suffix string, check ...func(pages []string) error) (*listRename, error) {
	cn.TaskFiles.Lock() // who manages it asked under the lock its writes take
	defer cn.TaskFiles.Unlock()
	l, name, err := cn.ListRenameAsked(user, ref, newName)
	if err != nil {
		return nil, err
	}
	plan, err := cn.PlanListRename(user, l, name)
	if err != nil {
		return nil, err
	}
	plan.check = check
	return cn.ApplyListRename(user, plan, suffix)
}

// CheckListRename: why RenameListOp of the same list to newName would be
// refused, nil when it would go on; nothing is written. Rename…'s dialog
// says its refusal again from it, of the name alone.
func (cn *Content) CheckListRename(user access.Asker, ref, newName string) error {
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	l, name, err := cn.ListRenameAsked(user, ref, newName)
	if err != nil {
		return err
	}
	_, err = cn.PlanListRename(user, l, name)
	return err
}

// ListRenameAsked: the list user names ref, one they may manage, and
// newName made a list's name, as what user asks to rename: refused when
// it is the list's name already, general where user doesn't own its place
// (generalNameRefused), or one of another list of its space.
// Asked under the task files' lock, which the caller holds.
func (cn *Content) ListRenameAsked(user access.Asker, ref, newName string) (tasksyntax.ListInfo, string, error) {
	lists := cn.TaskLists(user)
	l, err := cn.listForManage(user, ref, lists)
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
	if err := cn.GeneralNameRefused(user, name, l.Owner, false); err != nil {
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
// tasks and pages whose text names it (scanTasks, scanPages). Nothing is
// written.
func (cn *Content) PlanListRename(user access.Asker, l tasksyntax.ListInfo, name string) (*listRenamePlan, error) {
	plan, err := cn.newListPlan(user, l, l.Owner, name)
	if err != nil {
		return nil, err
	}
	reg := plan.regs[l.Owner]
	entry := reg.Find(l.Name)
	if entry == nil || reg.Find(name) != nil {
		return nil, refusal.RefuseAs(refusal.RefusedConflict, MsgListsChanged)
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
	if err := plan.scanTasks(cn); err != nil {
		return nil, err
	}
	if err := plan.scanPages(cn, user); err != nil {
		return nil, err
	}
	return plan, nil
}

// newListPlan: the plan (nothing scanned yet) of the list l's new
// address, the list name of to (l's own place: a rename; another: a move
// there), read under the task files' lock: the places whose text names it
// anew, where every reader sees it where it is then (followsInto); whose
// tasks' text that is, its own place's always (its tasks say its name, and
// go where it goes); and the registries of its place, of to, and of who sees it
// there and is such a place (PinOwners).
func (cn *Content) newListPlan(user access.Asker, l tasksyntax.ListInfo, to access.Owner, name string) (*listRenamePlan, error) {
	into := cn.followsInto(user, []place.Place{cn.OwnerPlace(to)})
	var owners []access.Owner
	for _, o := range cn.TaskFiles.EveryOwner() {
		if o == l.Owner || into(cn.OwnerPlace(o)) {
			owners = append(owners, o)
		}
	}
	pins := []access.Owner{l.Owner}
	if to != l.Owner {
		pins = append(pins, to)
	}
	for _, o := range cn.PinOwners(tasksyntax.ListInfo{Owner: to}) {
		if !slices.Contains(pins, o) && into(cn.OwnerPlace(o)) {
			pins = append(pins, o)
		}
	}
	regs, regAt := map[access.Owner]*taskfiles.Registry{}, map[access.Owner]string{}
	for _, o := range pins {
		var err error
		if regAt[o], err = cn.TaskFiles.RegistryStamp(o); err != nil {
			return nil, err
		}
		if regs[o], err = cn.TaskFiles.ReadListsStrict(o); err != nil {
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
	return func(r string) string { return rename(r, taskmodel.SharedOwner) }
}

// scanTasks: the tasks in the plan: the list's own (their list renamed;
// moved, they are the move's own write: ownTextMoved), and the text of
// every task of a place that names it anew (into).
func (p *listRenamePlan) scanTasks(cn *Content) error {
	files, err := cn.TaskFiles.Files(p.owners)
	if err != nil {
		return unlistedTaskFiles(err)
	}
	for _, f := range files {
		tasks, err := cn.TaskFiles.ReadStrict(f.Path)
		if err != nil {
			return err
		}
		changed, follows := false, p.into(cn.OwnerPlace(f.Owner))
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
// moved page's links), each with its new text and its read's stamp; those
// user sees are what the rename will say it changed. A listing of the
// pages that fails refuses it (IterPagesStrict), as a page that can't be
// read does: never a rename that leaves pages it didn't see naming the
// old address.
func (p *listRenamePlan) scanPages(cn *Content, user access.Asker) error {
	pages, err := cn.IterPagesStrict()
	if err != nil {
		oplog.Logf("rename of list #%s: %v", p.l.Name, err)
		return refusal.Refuse(msgRenamePagesUnlisted)
	}
	for _, page := range pages {
		o := cn.ListsHome(page.Slug)
		if !p.into(cn.PlaceOf(page.Slug)) || cn.GuideRefused(user, page.Slug) {
			continue
		}
		text, at, err := cn.PageStore().Read(context.Background(), page.Slug)
		if err != nil {
			oplog.Logf("rename of list #%s: %v", p.l.Name, err)
			return refusal.Refuse(msgRenamePageUnreadable)
		}
		if n := tasksyntax.RenameListInText(text, o, p.renameFor(o)); n != text {
			p.Pages = append(p.Pages, listRenamePage{page, n, at})
			if cn.CanSee(user, page.Slug) {
				p.Done.Pages = append(p.Done.Pages, page.Slug)
			}
		}
	}
	return nil
}

// ApplyListRename does what plan says, under the task files' lock the
// caller still holds, nothing written above the store: its door's checks
// asked first (plan.check: an assistant's guides), the registries pended
// (the pins renamed on the way), the guide's pulls asked of every page
// of the plan; then the list's place in one landing by user
// (landListPlace), and each other place in one of Zonewiki's right after
// (landRenamedApart). The list's landing refused, nothing lands anywhere
// (the registries pended are dropped at Unlock): no other place names
// an address no list has. Once it is placed (committed or not), who
// followed the list follows it by its new name, whatever the other
// places' landings do.
func (cn *Content) ApplyListRename(user access.Asker, plan *listRenamePlan, suffix string) (*listRename, error) {
	l, name := plan.l, plan.name
	for _, ok := range plan.check {
		if err := ok(plan.Done.Pages); err != nil {
			return nil, err
		}
	}
	regs, err := plan.pendRegistries(cn)
	if err != nil {
		return nil, err
	}
	over := map[string]*string{}
	for i := range plan.Pages {
		over[plan.Pages[i].Path] = &plan.Pages[i].Text
	}
	if err := cn.GuidePullsRefused(user, over); err != nil {
		return nil, err
	}
	defer func() { cn.ForgetGuideReadings(slices.Collect(maps.Keys(over))) }()
	own, theirs, err := cn.renameApart(user, plan, regs)
	if err != nil {
		return nil, err
	}
	err = listsLanded(cn.landListPlace(user, plan, own, commitwords.ListRenamed.Say(l.Name, name)+suffix))
	if err != nil && !pagefiles.WrittenAnyway(err) {
		return nil, err
	}
	cn.listFollowsMoved(l.Owner, l.Name, l.Owner, name) // who followed it follows it by its new name
	follows := func(o access.Owner, t *taskfiles.Task) bool {
		_, changed := plan.renameTask(o, plan.into(cn.OwnerPlace(o)), t)
		return changed
	}
	return plan.Done, errors.Join(err, cn.landApart(user, commitwords.RenamedListPointed.Say(), theirs, follows))
}

// pendRegistries: plan's registries that change pended (WriteListsOf:
// nothing written), the list's own and those whose pins or own tabs
// follow it (pinsFollow); their paths. One whose stamp is another than
// before the plan read it (a hand edit since) refuses the rename as a
// conflict: its landing expects the file as it is when pended, so what
// was edited before that would be overwritten.
func (p *listRenamePlan) pendRegistries(cn *Content) ([]string, error) {
	changed := p.pinsFollow(cn)
	var regs []string
	for _, o := range p.pins {
		if o == p.l.Owner || slices.Contains(changed, o) {
			if at, err := cn.TaskFiles.RegistryStamp(o); err != nil || at != p.regAt[o] {
				oplog.Logf("rename of list #%s: the registry of %s changed since it was read (%v)", p.l.Name, o, err)
				return nil, refusal.RefuseAs(refusal.RefusedConflict, MsgListsChanged)
			}
			path, err := cn.TaskFiles.WriteListsOf(o, p.regs[o])
			if err != nil {
				return nil, err
			}
			regs = append(regs, path...)
		}
	}
	return regs, nil
}

// writeListRefs writes the pages and the task files of plan, under the
// task files' lock the caller holds: its door's checks asked first, with
// the pages it changes as far as user sees them (plan.check: an
// assistant's guides), then what the pages held uncommitted kept
// (KeepPendingPages), then the pages, then the task files, none
// committed. err: refused, nothing written; failed: a write that failed,
// which stops the rest; written: the files written.
func (cn *Content) writeListRefs(user access.Asker, plan *listRenamePlan) (written []string, failed, err error) {
	for _, ok := range plan.check {
		if err := ok(plan.Done.Pages); err != nil {
			return nil, nil, err
		}
	}
	paths := make([]string, len(plan.Pages))
	files := make([]pagefiles.FileWrite, len(plan.Pages))
	for i, p := range plan.Pages {
		paths[i], files[i] = p.Path, pagefiles.FileWrite{Path: p.Path, Text: &p.Text}
	}
	what := "renaming"
	if plan.to != plan.l.Owner {
		what = "moving" // its name alone: every reader of these pages sees the list by it there
	}
	keep := func() error {
		_, err := cn.KeepPendingPages(paths, "pages before "+what+" list #"+plan.l.Name)
		return err
	}
	written, failed, err = cn.WriteFiles(user, FileWrites{Files: files, First: keep})
	if err != nil {
		return nil, nil, err
	}
	for _, w := range plan.Tasks {
		if failed != nil {
			break
		}
		if failed = cn.TaskFiles.WriteHeld(w.path, w.Tasks); failed == nil {
			written = append(written, w.path)
		}
	}
	return written, failed, nil
}

// pinsFollow: plan's registries with their pins and own tabs of the list
// re-pointed (tasksyntax.RenameRefs), not written; the owners of those
// whose pins or own tabs changed.
func (p *listRenamePlan) pinsFollow(cn *Content) []access.Owner {
	var changed []access.Owner
	for _, o := range p.pins {
		if tasksyntax.RenameRefs(p.regs[o], pinsRenamed(p.renameFor(o)), cn.TaskFiles.ListsPath(o)) {
			changed = append(changed, o)
		}
	}
	return changed
}
