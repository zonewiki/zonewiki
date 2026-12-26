// What an owner's task folder holds (OwnerHolds, read by taskfiles); and
// MayPutAt, whether a user may put a list at an owner.

package access

import (
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskfiles"
)

// OwnerHeld: what an owner's task folder holds (taskfiles.OwnerHeld,
// OwnerHolds).
type OwnerHeld = taskfiles.OwnerHeld

// UnreadableTasks: a file or folder of task files, relative to the data
// folder, that can't be read or isn't what Zonewiki writes there
// (taskfiles.Unreadable), named so by what refuses on it.
type UnreadableTasks = taskfiles.Unreadable

// OwnerHolds: what owner's task folder holds, read strictly through the
// store (taskfiles' OwnerHolds): what can't be read, a link on the way
// among it, is UnreadableTasks naming it, never "nothing", so no closing,
// reopening or removal of a place goes ahead on it.
func (ac *Access) OwnerHolds(owner Owner) (OwnerHeld, error) {
	return ac.TaskFiles.OwnerHolds(owner)
}

// MayPutAt: why user may not put a list or a task into the place of owner
// (a new list, one shared or moved there, a task imported there), nil if
// they may: they see the tasks kept there and write there
// (MayWriteTasksAt). Asked before any name or id is looked at, so who
// isn't in the place is told the same whatever they name, and learns
// nothing of the lists and tasks it has. Who may reopen a closed
// space, whose lists nobody sees, is told it is closed, and who names a private space
// of theirs that isn't there (removed or never made, told alike) that it
// isn't (MayWriteTasksAt refuses both).
// Open to the doors: the question itself of who may put a list or a task
// somewhere, answered with why not.
//
//zone:door
func (ac *Access) MayPutAt(user Asker, owner Owner) error {
	p := ac.OwnerPlace(owner)
	if ac.SeesTasksAt(user, p) || ac.ClosedTo(p, user) || ac.Own(p, user) && ac.SettingsUnder(user).SpaceGoneIn(p) {
		return ac.MayWriteTasksAt(user, p)
	}
	if ac.ownSpaceGone(p, user) {
		return refusal.RefuseSaid(refusal.RefusedInvalid, goneSaid(p)) // its deletion for good certain: not theirs any more (Own)
	}
	if g, ok := owner.Group(); ok {
		return refusal.Refuse(MsgListGroupNotMember, g)
	}
	if owner.Shared() {
		return refusal.Refuse(msgNotInMain)
	}
	return ac.PrivateRefused(user)
}

// PrivateRefused: why nothing private is made or changed for user, who has
// no private place here (LacksPrivate): their home is going (HomeGoing),
// else they weren't given it.
func (ac *Access) PrivateRefused(user Asker) error {
	if ac.HomeGoing(user) {
		return refusal.RefuseAs(refusal.RefusedConflict, MsgPrivateGoing)
	}
	return refusal.Refuse(MsgNoPrivate)
}
