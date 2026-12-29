// The records open in .zone/sequences as an admin is shown them (the admin
// page's notice), and as the task files ask for them (openTaskMoves).

package access

import (
	"errors"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
)

// OpenSequencesSeen: the store's open records (OpenSequences) for the
// admin user, a space's deletion by its key; after them each deleted
// space's folder left without its record (LostErasures). An error
// where user isn't an admin (AdminWrites) or the list can't be read:
// never "none".
// Open to the doors: it asks for an admin itself.
//
//zone:door
func (ac *Access) OpenSequencesSeen(user Asker) ([]store.OpenSequence, error) {
	if !ac.AdminWrites(user) {
		return nil, errors.New("the open sequences are an admin's to see")
	}
	open, err := ac.OpenSequences()
	if err != nil {
		return nil, err
	}
	lost, err := ac.LostErasures()
	if err != nil {
		return nil, err
	}
	return append(open, lost...), nil
}

// openTaskMoves: the task store's OpenMoves: none, as no change across stores
// leaves a record; an error where one in .zone/sequences can't be read
// (SpaceUnderway), logged, in the words a write is refused with
// (pagefiles.SequenceUnread): every write is held back then.
func (ac *Access) openTaskMoves() ([]taskfiles.OpenMove, error) {
	if _, err := ac.SpaceUnderway(); err != nil {
		oplog.Logf("task files: %v: every write of the tasks is refused until an admin mends or removes it", err)
		return nil, pagefiles.SequenceUnread(err)
	}
	return nil, nil
}
