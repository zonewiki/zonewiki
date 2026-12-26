// A task list deleted, shared or moved to another place, and its tasks with
// it: what a dialog asks first (CheckListDelete, CheckShareList,
// CheckListPlace) and the operations. The plan a move is worked out by is
// listrename.go's.

package tasks

import (
	"errors"
	"maps"
	"slices"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// moveListTasks puts the tasks of the list from (of those tasks holds)
// into to (nil: no list, which for a private list's tasks is their user's
// Inbox: they stay private); a task that leaves a private list for a shared
// one is shared, and its history says so and gives it to user (sharedBy);
// one that goes to another space is "moved" there (changesPlace). into: to is
// another list than from, which the tasks come into (logListed); else it is
// from itself, in its new place.
// A shared list's never go to a private one: the callers refuse it
// (listDeleteTarget) or take no private place (listPlaceFor).
// The open ones that change their space go on top of its order there, in
// their order (tasklogic.PutOnTop), the closed ones leave their old space's order
// (tasklogic.LeftItsSpace). Returns how many moved.
func (tk *Tasks) moveListTasks(user access.Asker, tasks []*access.Task, from tasksyntax.ListInfo, to *tasksyntax.ListInfo, into bool) int {
	n := 0
	var open, arrived []*access.Task
	defer func() { tasklogic.PutOnTop(open, arrived) }()
	for _, t := range tasks {
		if t.IsOpen() {
			open = append(open, t)
		}
		if t.List != from.Name || t.Owner != from.Owner {
			continue
		}
		t.List, n = "", n+1
		owner := from.Owner
		if to != nil {
			t.List, owner = to.Name, to.Owner
		}
		if t.Owner != owner {
			tk.changesPlace(t, user.Name, owner, true)
			if t.IsOpen() {
				arrived = append(arrived, t)
			} else {
				tasklogic.LeftItsSpace(t)
			}
		}
		if into {
			tk.logListed(t, user.Name)
		}
	}
	return n
}

// DeleteListOp deletes the list user names ref; its tasks go to the list
// to names, never away. With no list named (""), a private list's go to
// their user's Inbox, and a shared list's, which are always in a list, to
// the list "general" of the list's own place, the main space's or a
// space's (made for them when there is none; refused where it can't be,
// GeneralFor), so they never leave the place. wontDo: its open tasks are closed
// undone on the way, as Won't do closes one (no next occurrence, a keep
// task too), so a list that is over leaves no open tasks behind; they can
// be reopened from Closed. Pins of it go; embeds that name it stay, and say
// that there is no such list.
//
// Into a list of another space (a private list's into a shared one too)
// its tasks go as a task moves there: it asks first (AskError,
// ListTasksQuestion), until yes is the digest of that question
// (AskError.Digest): a yes to a question changed since asks again.
func (tk *Tasks) DeleteListOp(ph shared.PagesHeld, user access.Asker, ref, to string, wontDo bool, yes string, suffix commitwords.Subject) (int, error) {
	if err := tk.CheckHeld(ph, "DeleteListOp"); err != nil {
		return 0, err
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	l, target, err := tk.ListDeleteAsked(user, ref, to)
	if err != nil {
		return 0, err
	}
	plan, err := tk.PlanListDelete(user, l, target, wontDo, yes)
	if err != nil {
		return 0, err
	}
	return tk.ApplyListDelete(ph, user, plan, suffix)
}

// CheckListDelete: why DeleteListOp of the same list, target and choices
// would be refused or asked first (its AskError, no yes given), nil when it
// would go on; nothing is written. Delete…'s dialog says its refusal and its
// question again from it, of the names alone.
func (tk *Tasks) CheckListDelete(user access.Asker, ref, to string, wontDo bool) error {
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	l, target, err := tk.ListDeleteAsked(user, ref, to)
	if err != nil {
		return err
	}
	active, closed, err := tk.TaskFiles.ReadForWriteLocked(user)
	if err != nil {
		return err
	}
	_, err = tk.listDeleteTarget(user, l, target, slices.Concat(active, closed), "")
	return err
}

// ListDeleteAsked: the list user names ref, one they may manage, and the
// list to names, one they may write (nil: none named), as what user asks
// to delete, under the task files' lock, which DeleteListOp takes first:
// refused when the two are one.
func (tk *Tasks) ListDeleteAsked(user access.Asker, ref, to string) (tasksyntax.ListInfo, *tasksyntax.ListInfo, error) {
	lists := tk.TaskLists(user)
	l, err := tk.listForManage(user, ref, lists)
	if err != nil {
		return tasksyntax.ListInfo{}, nil, err
	}
	var target *tasksyntax.ListInfo
	if tasksyntax.CleanList(to) != "" {
		t, err := tk.listForWrite(user, to, lists)
		if err != nil {
			return tasksyntax.ListInfo{}, nil, err
		}
		if t.Ref == l.Ref {
			return tasksyntax.ListInfo{}, nil, refusal.Refuse(msgListDeleteSameTarget)
		}
		target = &t
	}
	return l, target, nil
}

// planListDelete: what deleting the list l takes, its tasks going to
// target (nil: none named), read under the task files' lock, which the
// caller holds until the plan is written: the tasks and the registries,
// refused or asked first where its tasks can't go there yet
// (listDeleteTarget); then the list
// taken out of its owner's registry (with general made for its tasks when
// they go there and there is none), its open tasks closed with wontDo, its
// tasks moved, and the refs to it dropped. Nothing is written.
func (tk *Tasks) PlanListDelete(user access.Asker, l tasksyntax.ListInfo, target *tasksyntax.ListInfo, wontDo bool, yes string) (*tasksyntax.ListDeletePlan, error) {
	active, closed, err := tk.TaskFiles.ReadForWriteLocked(user)
	if err != nil {
		return nil, err
	}
	general, err := tk.listDeleteTarget(user, l, target, slices.Concat(active, closed), yes)
	if err != nil {
		return nil, err
	}
	toGeneral := general != nil
	if toGeneral {
		target = general
	}
	owners := tk.listRefOwners(user, l)
	plan := &tasksyntax.ListDeletePlan{List: l, Regs: map[access.Owner]*taskfiles.Registry{}}
	for _, o := range owners {
		if plan.Regs[o], err = tk.TaskFiles.ReadListsStrict(o); err != nil {
			return nil, err
		}
	}
	reg := plan.Regs[l.Owner]
	reg.Lists = slices.DeleteFunc(reg.Lists, func(x *taskfiles.List) bool { return x.Name == l.Name })
	if toGeneral {
		// As the registry read for the write has it.
		target.Name, _ = tasksyntax.GeneralIn(reg)
		target.Ref = tasksyntax.ListRef(l.Owner, target.Name)
	}
	if wontDo {
		stamp := tk.Timestamp()
		closing := tasklogic.SelectTasks(active, func(t *access.Task) bool { return t.List == l.Name && t.Owner == l.Owner && t.IsOpen() })
		for _, t := range closing {
			t.ClosedAt, t.WontDo = stamp, true
			tk.LogEvent(t, user.Name, "wontdo", "", "")
		}
		active = tasklogic.Without(active, closing...)
		closed = append(closed, closing...)
	}
	plan.Active, plan.Closed = active, closed
	plan.Moved = tk.moveListTasks(user, slices.Concat(active, closed), l, target, true)
	for _, o := range owners {
		gone := tasksyntax.DropRefs(plan.Regs[o], func(r string) bool { return addressNames(r, taskmodel.SharedOwner(), o, l) }, tk.TaskFiles.ListsPath(o))
		if o == l.Owner || gone {
			plan.Writes = append(plan.Writes, o)
		}
	}
	return plan, nil
}

// listRefOwners: the registries that hold refs to the list l (pins, own
// tabs), which its delete by user reads and drops them from: its owner's,
// and of who sees it (PinOwners), as their follows go; of a private
// space's list, its user's own too, where their pins and tabs are, where
// user's write reaches it as a rename's would (FollowsInto); no other
// place's.
func (tk *Tasks) listRefOwners(user access.Asker, l tasksyntax.ListInfo) []access.Owner {
	owners := []access.Owner{l.Owner}
	if _, inSpace := l.Owner.Space(); inSpace {
		name, _ := l.Owner.User()
		if own := taskmodel.UserOwner(name); tk.FollowsInto(user, []place.Place{tk.OwnerPlace(l.Owner)})(tk.OwnerPlace(own)) {
			owners = append(owners, own)
		}
		return owners
	}
	if !l.Private() {
		owners = append(owners, slices.DeleteFunc(tk.PinOwners(l), func(o access.Owner) bool { return o == l.Owner })...)
	}
	return owners
}

// listDeleteTarget: why the list l's tasks (of those tasks holds) can't go
// to target (nil: none named) as user's DeleteListOp would move them, if not:
// refused (their files can't go along: mayCarryListFiles), or asked first
// where target is in another space
// (ListTasksQuestion) and yes isn't the digest of that question; and
// general, the list "general" of l's own place (GeneralFor) they go to
// when none is named and they are shared (nil otherwise):
// refused where that place's general can't be made. Nothing is changed.
//
//zone:complex 19
func (tk *Tasks) listDeleteTarget(user access.Asker, l tasksyntax.ListInfo, target *tasksyntax.ListInfo, tasks []*access.Task, yes string) (general *tasksyntax.ListInfo, err error) {
	has := slices.ContainsFunc(tasks, func(t *access.Task) bool { return t.List == l.Name && t.Owner == l.Owner })
	switch {
	case has && !l.Private() && target != nil && target.Private():
		return nil, tasksyntax.ErrSharedStays
	case has && !l.Private() && target == nil && tasksyntax.IsGeneral(l.Name):
		// It would take its own tasks (GeneralFor).
		return nil, refusal.Refuse(msgListDeleteNeedsTarget, l.Name)
	}
	if has && !l.Private() && target == nil {
		g, ok := tk.GeneralFor(l.Owner)
		if !ok {
			return nil, refusal.Refuse(msgListDeleteNeedsTarget, l.Name)
		}
		general = &g
	}
	if has && target != nil {
		if err := tk.mayCarryListFiles(l, tasks, target.Owner, target.Name); err != nil {
			return nil, err
		}
		ask, err := tk.ListTasksQuestion(user, l, *target, tasks)
		if err == nil {
			err = tk.LeavesAsked(ask, yes)
		}
		if err != nil {
			return nil, err
		}
	}
	return general, nil
}

// applyListDelete writes what plan says, under the task files' lock the
// caller still holds: the registries that change, then the tasks, in one
// commit of the list's place (where its tasks go to a list kept in
// another store, a part there in neutral words: listOwnStoreSays), and
// the pins it drops from users' own
// registries in Zonewiki's commits right after (listFilesApart); then,
// once the delete is placed (committed or not), nobody follows the list
// any more, whatever the unpins' landings do; so too where only the list
// is gone and a part after it isn't made (taskfiles.ErrListGone), which is
// answered as it is. Taken back in part, the list still standing
// (listStands), its pins and who follows it stay. Its landing's errors as
// listsLanded says them. Returns how many tasks moved.
func (tk *Tasks) ApplyListDelete(ph shared.PagesHeld, user access.Asker, plan *tasksyntax.ListDeletePlan, suffix commitwords.Subject) (int, error) {
	if err := tk.CheckHeld(ph, "ApplyListDelete"); err != nil {
		return 0, err
	}
	l, n := plan.List, plan.Moved
	var paths []string
	for _, o := range plan.Writes {
		path, err := tk.TaskFiles.WriteListsOf(o, plan.Regs[o])
		if err != nil {
			return 0, err
		}
		paths = append(paths, path...)
	}
	mine, theirs := tk.listFilesApart(user, l.Owner, paths)
	msg := commitwords.ListDeleted.Say(l.Name)
	err := listsLanded(tk.TaskFiles.WriteBothSaidLocked(user, plan.Active, plan.Closed, msg+suffix, tk.listOwnStoreSays(l.Owner, msg), mine...))
	gone := errors.Is(err, taskfiles.ErrListGone) // not saved whole, but the list is gone
	if err != nil && !gone && !pagefiles.WrittenAnyway(err) {
		return n, err
	}
	if tk.listStands(l.Owner, l.Name, err) {
		return n, err // the registries of theirs dropped at Unlock
	}
	tk.listFollowsMoved(l.Owner, l.Name, taskmodel.SharedOwner(), "") // nobody follows what is gone
	unpinned := tk.LandApart(ph, user, commitwords.DeletedListUnpinned.Say(), shared.PinsApart(theirs), nil)
	if gone {
		if unpinned != nil {
			oplog.Logf("a deleted list's pins stay: %v", unpinned)
		}
		return n, err // its own words alone
	}
	return n, errors.Join(err, unpinned)
}

// ListGoneInPart: a change of the lists of the space ref names a list in,
// one user sees, is made in part and not finished yet, which a list no
// longer there may be of (taskfiles.ErrListGone); false once a start ended
// it, and for a space user doesn't see, whatever is open there.
func (tk *Tasks) ListGoneInPart(user access.Asker, ref string) bool {
	owner, _, named := tasksyntax.AddressedList(ref, taskmodel.SharedOwner(), tk.InboxOwner(user))
	return named && tk.Sees(tk.OwnerPlace(owner), user) && tk.TaskFiles.ListsPartOpen(owner)
}

// listOwnStoreSays: what each store's part of a list op landing across
// stores says (taskfiles' in): msg, which names the list, in the store
// of owner's registry (the list's place: its readers see the list),
// TasksChanged in every other, whose readers may see none of that place
// (a private list's tasks moved into the main space), Zonewiki's words
// alone, as listMoveSequence words its parts per store. A place whose store
// can't be told names the list in no part.
func (tk *Tasks) listOwnStoreSays(owner access.Owner, msg commitwords.Subject) taskfiles.PartWords {
	own, _, ok := tk.StoreOf(tk.registryRel(owner))
	return func(key storage.StoreKey) commitwords.Subject {
		if ok && key == own {
			return msg
		}
		return commitwords.TasksChanged.Say()
	}
}

// listShareAsked: the private list user names ref and the place it is to be
// shared with (listPlaceFor), as ShareListOp asks, under the task files'
// lock, which the caller holds: refused where it is shared already or
// can't go there, and asked first (listMoveAsked).
func (tk *Tasks) listShareAsked(user access.Asker, ref, group, yes string) (l tasksyntax.ListInfo, to access.Owner, err error) {
	if to, err = tk.listPlaceFor(user, group); err != nil {
		return l, to, err
	}
	if l, err = tk.listForWrite(user, ref, tk.TaskLists(user)); err != nil {
		return l, to, err
	}
	if !l.Private() {
		return l, to, refusal.RefuseAs(refusal.RefusedUnchanged, msgListSharedAlready, l.Name)
	}
	return l, to, tk.listMoveAsked(user, l, to, yes)
}

// listPlaceFor: the shared place group says (newListOwner), where user may
// put a list (MayPutAt): asked before the names there are looked at.
func (tk *Tasks) listPlaceFor(user access.Asker, group string) (access.Owner, error) {
	to, err := tk.newListOwner(user, false, group)
	if err != nil {
		return to, err
	}
	return to, tk.MayPutAt(user, to)
}

// listMoveAsked: why the list l, which user may move, can't go to the place
// to, where they may put one (listPlaceFor), or what is asked first, for
// both doors of a move (ShareListOp, SetListPlaceOp), under the task
// files' lock, which the caller holds: refused where the lists there can't
// be read (as the write would be), a list there has its name, its name
// can't be brought there (broughtNameRefused) or its tasks' files can't
// (mayCarryListFiles), and asked first (AskError, ListMoveQuestion) where
// yes isn't the digest of its question.
func (tk *Tasks) listMoveAsked(user access.Asker, l tasksyntax.ListInfo, to access.Owner, yes string) error {
	there, err := tk.TaskFiles.ReadListsStrict(to)
	if err != nil {
		return err
	}
	if tasksyntax.RegTaken(there, l.Name) {
		if l.Private() {
			return refusal.RefuseAs(refusal.RefusedExists, msgListSharedExists, l.Name, tasksyntax.PlaceWords(to))
		}
		return refusal.RefuseAs(refusal.RefusedExists, MsgListPlaceTaken, l.Name, tasksyntax.PlaceWords(to))
	}
	if err := tk.broughtNameRefused(user, l.Name, to); err != nil {
		return err
	}
	active, closed, err := tk.TaskFiles.ReadForWriteLocked(user)
	if err != nil {
		return err
	}
	tasks := slices.Concat(active, closed)
	if err := tk.mayCarryListFiles(l, tasks, to, l.Name); err != nil {
		return err
	}
	ask, err := tk.ListMoveQuestion(user, l, tasks, to)
	if err != nil {
		return err
	}
	return tk.LeavesAsked(ask, yes)
}

// CheckShareList: why ShareListOp of the same list and group would be
// refused or asked first (its AskError, no yes given), nil when it would
// go on; nothing is written. Make shared…'s dialog says its refusal and
// its question again from it, of the names alone.
func (tk *Tasks) CheckShareList(user access.Asker, ref, group string) error {
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	_, _, err := tk.listShareAsked(user, ref, group, "")
	return err
}

// ShareListOp makes user's private list ref a shared one, its tasks with
// it: everyone who uses the wiki then sees them, or the members of group
// (cleanGroup: one user is in; "": everyone), once asked and said yes to
// (yes: the digest of its question, listMoveAsked). Never the other way.
// What names it follows where every reader sees it there (MoveListTo).
func (tk *Tasks) ShareListOp(ph shared.PagesHeld, user access.Asker, ref, group, yes string, suffix commitwords.Subject, check ...func(pages []string) error) (string, error) {
	if err := tk.CheckHeld(ph, "ShareListOp"); err != nil {
		return "", err
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	l, to, err := tk.listShareAsked(user, ref, group, yes)
	if err != nil {
		return "", err
	}
	msg := commitwords.ListShared.Say(l.Name)
	if g, ok := to.Group(); ok {
		msg = commitwords.ListSharedWith.Say(l.Name, g)
	}
	// Shared now, and theirs to manage.
	err = tk.MoveListTo(ph, user, l, to, msg, suffix, func(e *taskfiles.List) { e.SetOwners([]string{user.Name}) }, check)
	return tasksyntax.ListRef(to, l.Name), err
}

// MoveListTo moves the list l with its tasks to the place to, once asked
// and said yes to (the callers), under the task files' lock they hold,
// nothing written above the store: what names it (pages, tasks' text,
// pins) re-pointed to its address there where every reader sees it there
// and in user's personal space, as a rename re-points (newListPlan,
// listPlanAsked); its entry taken from its place's registry into to's
// (with what made does to it), and its tasks moved (moveListTasks), in
// one landing by user of message and suffix (who wrote it through what)
// with what is re-pointed in to's place that user writes (landListPlace:
// where the two places lie in two stores, a sequence, each part said in
// its own store's words with suffix); the rest in Zonewiki's landings
// right after, one per place (LandApart), the re-pointed text of the
// place it leaves too. Stopped or refused before its own landing, it
// leaves nothing anywhere: no place names an address no list has. Once
// that is placed, who followed it and sees it there follows it there
// (listFollowsMoved), but where that was taken back in part and the list
// still stands (listStands), whatever the other places' landings do; so too
// where a sequence's later part failed (shared.ErrTasksMadeInPart),
// which is answered not saved all the same (msgListMoveInPart): the
// list is in both places until the start takes it from the old one, or
// an admin where that part was left. check (a door's own) is asked as a
// rename asks it (RenameListOp).
func (tk *Tasks) MoveListTo(ph shared.PagesHeld, user access.Asker, l tasksyntax.ListInfo, to access.Owner, message, suffix commitwords.Subject, made func(*taskfiles.List), check []func(pages []string) error) error {
	if err := tk.CheckHeld(ph, "MoveListTo"); err != nil {
		return err
	}
	plan, err := tk.newMovePlan(user, l, to)
	if err != nil {
		return err
	}
	plan.check = check
	if plan.regs[l.Owner].Find(l.Name) == nil || plan.regs[to].Find(l.Name) != nil {
		return ErrListsChanged
	}
	if err := plan.scanTasks(tk); err != nil {
		return err
	}
	if err := plan.scanPages(tk, user); err != nil {
		return err
	}
	regs, over, err := tk.listPlanAsked(user, plan)
	if err != nil {
		return err
	}
	defer func() { tk.ForgetGuideReadings(slices.Collect(maps.Keys(over))) }()
	active, closed, err := tk.TaskFiles.ReadForWriteLocked(user)
	if err != nil {
		return err
	}
	moved, err := plan.entryMoved(tk, user, made)
	if err != nil {
		return listsLanded(err)
	}
	own, theirs, err := tk.renameApart(user, plan, append(regs, moved...))
	if err != nil {
		return err
	}
	both := func(beside []taskfiles.File) (taskfiles.TaskLanding, error) {
		plan.movedInMemory(tk, user, beside, slices.Concat(active, closed))
		return tk.TaskFiles.PlanBothLocked(user, active, closed)
	}
	err = tk.landListPlace(ph, user, plan, own, theirs, message, suffix, both)
	inPart := errors.Is(err, shared.ErrTasksMadeInPart) // not saved, but in its new place: followed and pointed to there
	if inPart {
		err = ErrListMoveInPart
	}
	if err = listsLanded(err); err != nil && !pagefiles.WrittenAnyway(err) && !inPart {
		return err
	}
	tk.listFollowsLanded(err, l.Owner, l.Name, to, l.Name) // followed there by who sees it there
	return errors.Join(err, tk.LandApart(ph, user, commitwords.MovedListPointed.Say(), theirs, plan.follows(tk)))
}

// entryMoved: the moving list's entry taken from its place's registry
// into the one of the place it goes to (with what made does to it), both
// pended for user (WriteListsLocked: nothing written), the one it goes to
// first, as a pending registry is read (readRegistry): whoever reads both
// meanwhile finds the list in one at least; their paths.
func (p *listRenamePlan) entryMoved(tk *Tasks, user access.Asker, made func(*taskfiles.List)) ([]string, error) {
	from, dest := p.regs[p.l.Owner], p.regs[p.to]
	entry := from.Find(p.l.Name)
	from.Lists = slices.DeleteFunc(from.Lists, func(x *taskfiles.List) bool { return x.Name == p.l.Name })
	entry.Owner = p.to
	if made != nil {
		made(entry)
	}
	dest.Lists = append(dest.Lists, entry)
	var paths []string
	for _, o := range []access.Owner{p.to, p.l.Owner} {
		path, err := tk.TaskFiles.WriteListsLocked(user, o, p.regs[o])
		if err != nil {
			return nil, err
		}
		paths = append(paths, path...)
	}
	return paths, nil
}

// movedInMemory: tasks (user's, read for the move's write) as the move
// lands them: those of the owners of beside (the task files of its
// landing, where the list goes: renameApart) with their text re-pointed
// (follows), the list's own with their text read where they go
// (ownTextMoved) and moved there (moveListTasks). The text of the place
// it leaves is Zonewiki's to re-point, in its landing after.
func (p *listRenamePlan) movedInMemory(tk *Tasks, user access.Asker, beside []taskfiles.File, tasks []*access.Task) {
	follows := p.follows(tk)
	for _, t := range tasks {
		if slices.ContainsFunc(beside, func(f taskfiles.File) bool { return f.Owner == t.Owner }) {
			follows(t.Owner, t)
		}
	}
	p.ownTextMoved(tasks)
	tk.moveListTasks(user, tasks, p.l, &tasksyntax.ListInfo{Name: p.l.Name, Owner: p.to}, false)
}

// newMovePlan: newListPlan for the move of the list l to the place to,
// refused first where user can't write both registries (WritesLists):
// found at the second's write, after the first was written, the list
// would be in neither.
func (tk *Tasks) newMovePlan(user access.Asker, l tasksyntax.ListInfo, to access.Owner) (*listRenamePlan, error) {
	if tk.TaskFiles.WritesLists(user, l.Owner, to) != nil {
		// The door asked who writes where already: what differs now are the places since.
		return nil, ErrListsChanged
	}
	return tk.newListPlan(user, l, to, l.Name)
}

// SetListPlaceOp moves the shared or group's list user names ref, with its
// tasks, to the place group says (cleanGroup: a group user is in; "":
// everyone's), for who manages it (CanManageList): its entry goes to that
// place's registry and its tasks' files to that place's folder, in one
// commit. It asks first (AskError, ListMoveQuestion: who will see it, who
// no longer will), until yes is the digest of that question
// (AskError.Digest; a question changed since asks again); tasks given to
// someone who no longer sees them keep their names and count as no one's
// (AssigneeGone). What names it follows where every reader sees it there
// (MoveListTo). Returns the
// list's address there (ListRef).
func (tk *Tasks) SetListPlaceOp(ph shared.PagesHeld, user access.Asker, ref, group, yes string, suffix commitwords.Subject, check ...func(pages []string) error) (string, error) {
	if err := tk.CheckHeld(ph, "SetListPlaceOp"); err != nil {
		return "", err
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	l, to, err := tk.listPlaceAsked(user, ref, group, yes)
	if err != nil {
		return "", err
	}
	return tasksyntax.ListRef(to, l.Name), tk.MoveListTo(ph, user, l, to, commitwords.ListMovedTo.Say(l.Name, tasksyntax.PlaceWords(to).String()), suffix, nil, check)
}

// CheckListPlace: why SetListPlaceOp of the same list and group would be
// refused or asked first (its AskError, no yes given), nil when it would go
// on; nothing is written. Who sees…'s dialog says its refusal and its
// question again from it, of the names alone.
func (tk *Tasks) CheckListPlace(user access.Asker, ref, group string) error {
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	_, _, err := tk.listPlaceAsked(user, ref, group, "")
	return err
}

// listPlaceAsked: the list user names ref and the place group says
// (listPlaceFor), as SetListPlaceOp asks to move it there, under the task
// files' lock, which the caller holds: refused where it is private, there
// already or can't go there, and asked first (listMoveAsked).
func (tk *Tasks) listPlaceAsked(user access.Asker, ref, group, yes string) (l tasksyntax.ListInfo, to access.Owner, err error) {
	if l, err = tk.listForManage(user, ref, tk.TaskLists(user)); err != nil {
		return l, to, err
	}
	if l.Private() {
		return l, to, refusal.Refuse(msgListPlacePrivate, l.Name)
	}
	if to, err = tk.listPlaceFor(user, group); err != nil {
		return l, to, err
	}
	if to == l.Owner {
		return l, to, refusal.RefuseAs(refusal.RefusedUnchanged, msgListPlaceUnchanged, l.Name, tasksyntax.PlaceWords(to))
	}
	return l, to, tk.listMoveAsked(user, l, to, yes)
}
