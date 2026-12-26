// Who may see, change and manage tasks and lists: asked of the task, the
// list or the place it is kept in (OwnerPlace). A write asks with the list
// (CanWriteList) or the place (MayWriteTasksAt); what is asked of the user
// alone (MayWriteTasks, CapRefused), and the task store's question made of
// both (MayWriteTaskFiles), is access.go's, as the guard has it
// (access_guard_test.go).

package access

import (
	"slices"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// CanSeeTask: user may see the task t: who sees its place (OwnerPlace):
// everyone a shared one, a user their own, a group's members the group's
// (an admin who is none of them doesn't, as an admin sees no private page).
// The store reads only the places a user sees (Store.Owners); this is for
// what holds every user's tasks, the search index and a task found by its
// id. A visitor sees no task.
// Open to the doors: the question itself of who may see a task.
//
//zone:door
func (ac *Access) CanSeeTask(user Asker, t *Task) bool {
	return ac.SeesTasksAt(user, ac.OwnerPlace(t.Owner))
}

// SeesTasksAt: user sees the tasks and lists kept in the place p: who sees
// the place, and never a visitor, who sees no task; of a private space only
// while its file is there and read under the settings user is asked under
// (a removed space's tasks are no one's); nor anyone where they are closed
// (an ended space's: TasksClosed), its members neither. What CanSeeTask and
// CanSeeList ask, search of a place's tasks all at once, and the history
// of its task files. An Asker "" is Zonewiki itself and passes on purpose
// (its start and list renames read main's tasks); doors hand only
// accounts or the visitor.
func (ac *Access) SeesTasksAt(user Asker, p place.Place) bool {
	settings := ac.SettingsUnder(user)
	return user.Name != store.Visitor && !settings.SpaceGoneIn(p) && ac.Sees(p, user) && !settings.TasksClosed(p)
}

// CanSeeList: user may see the list l and the tasks in it: who sees its
// place, as for its tasks. To anyone else it is no list. A visitor sees no
// list. What lists, counts or names a list asks (TaskLists gives only these).
// Open to the doors: the question itself of who may see a list.
//
//zone:door
func (ac *Access) CanSeeList(user Asker, l tasksyntax.ListInfo) bool {
	return ac.SeesTasksAt(user, ac.OwnerPlace(l.Owner))
}

// CanWriteList: user may change the tasks in the list l (make, change, move
// in or out): whoever sees it and writes the tasks kept where it is
// (MayWriteTasksAt). The list itself
// (rename, delete, its settings) is CanManageList's. One place to ask, so
// that members or roles per list change this and CanSeeList, and nothing
// else.
// Open to the doors: the question itself of who may change a list's tasks.
//
//zone:door
func (ac *Access) CanWriteList(user Asker, l tasksyntax.ListInfo) bool {
	return ac.CanSeeList(user, l) && ac.MayWriteTasksAt(user, ac.OwnerPlace(l.Owner)) == nil
}

// OwnersWritten: the owners whose tasks and lists user sees and writes
// (SeesTasksAt, MayWriteTasksAt): the places a change that reaches every
// place holding a name (a tag's rename) writes text in for them. Nothing
// of a place they aren't in is written in their name.
func (ac *Access) OwnersWritten(user Asker) []Owner {
	var out []Owner
	for _, o := range ac.TaskFiles.EveryOwner() {
		if p := ac.OwnerPlace(o); ac.SeesTasksAt(user, p) && ac.MayWriteTasksAt(user, p) == nil {
			out = append(out, o)
		}
	}
	return out
}

// PinOwners: the users who see the list l (PlaceSeers of its place, as
// CanSeeList: no visitor is a user), as owners in the task store: whose
// registries may pin it, and follow it when it is renamed or let go of it
// when it is deleted, as their follows do. A disabled user's pins stay as
// they are: they see nothing until they are let in again.
func (ac *Access) PinOwners(l tasksyntax.ListInfo) []Owner {
	var out []Owner
	for _, name := range ac.PlaceSeers(ac.OwnerPlace(l.Owner)) {
		out = append(out, taskmodel.UserOwner(name))
	}
	return out
}

// CanManageList: user may change the list itself: rename it, delete it,
// set its settings. A private list is its user's; a shared one,
// its owners' (who made it: ListInfo.Owners) and its space's owners'
// (OwnsTasksAt). Whoever may write its tasks (CanWriteList) and is neither
// leaves the list as it is: among a hundred people a list isn't everyone's
// to rename or delete. An admin is no owner by being an admin: the main
// space's first list makes them its owners (admins:owns), and a space whose
// owning entries take in no one is an admin's to hand on, not everyone's to
// manage. A list called general has no owners of its own (tasksyntax.ListInfoOf reads
// none, whoever made it or renamed it so, and what an older Zonewiki wrote
// into its entry too): it is its space's owners' alone.
// Open to the doors: the question itself of who may change a list itself.
//
//zone:door
func (ac *Access) CanManageList(user Asker, l tasksyntax.ListInfo) bool {
	if !ac.CanWriteList(user, l) {
		return false
	}
	return l.Private() || slices.Contains(l.Owners, user.Name) || ac.OwnsTasksAt(user, ac.OwnerPlace(l.Owner))
}

// OwnsTasksAt: user owns the place p where its tasks and lists are kept,
// and writes there: one of its owners (OwnedBy, through a group or
// admins too, as a connection's limits let them), who manages every list
// kept there (CanManageList), deletes any of its tasks for good
// (mayDeleteTask) and removes anyone's comment on them (MayChangeComment);
// a user in their own place. Asked
// beside who sees the place, as Writes is, and under both sets of a
// request running across a change (UnderBoth): an owner lowered manages
// nothing from then on.
// Open to the doors: the question itself of who owns a place's tasks.
//
//zone:door
func (ac *Access) OwnsTasksAt(user Asker, p place.Place) bool {
	return ac.UnderBoth(user, func(u Asker) bool {
		return ac.MayWriteTasksAt(u, p) == nil && ac.OwnedBy(p, u)
	})
}

// MayWriteTasksAt: user may write the tasks and lists kept at p (OwnerPlace:
// a list's, a task's, a registry's), else why not: no visitor, who sees no
// task, and otherwise who writes there (Writes). Like Writes it
// is asked beside who sees the place (CanWriteList asks both), by every
// door that writes tasks there or offers to; its refusal is MayWriteTasks'.
// No one writes the tasks of a private space without its file (SpaceGoneIn),
// under the settings in effect or those the request was let in under
// (UnderBoth), so nothing goes in once Remove's settings are swapped in; a task written in
// the instant before, after its file went (TakeSpacesNow not yet run),
// still goes in, closes with the space and comes back with Only me, as at
// End. Its refusal then is goneSaid's.
// Open to the doors: the question itself of who may write tasks at a place,
// answered with why not.
//
//zone:door
func (ac *Access) MayWriteTasksAt(user Asker, p place.Place) error {
	if user.Name == store.Visitor || !ac.Writes(p, user) {
		return refusal.RefuseSaid(refusal.RefusedReadOnly, ac.WriteRefused(user, p))
	}
	if !ac.UnderBoth(user, func(u Asker) bool { return !ac.SettingsUnder(u).SpaceGoneIn(p) }) {
		return refusal.RefuseSaid(refusal.RefusedInvalid, goneSaid(p))
	}
	return nil
}

// The task's types the access code names, package taskmodel's, under the
// wiki's names (the others are in taskalias.go).
type (
	// Task: a task as its file keeps it.
	// Open to the doors: the type of a task as a door is handed it.
	//
	//zone:door
	Task = taskmodel.Task
	// Owner: whose a task or list is: everyone's, a user's or a group's; who
	// sees what it owns is OwnerPlace.
	// Open to the doors: the type a door names a list's or a task's owner in.
	//
	//zone:door
	Owner = taskmodel.Owner
)
