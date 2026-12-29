// The records open in .zone/sequences as an admin is shown them (the admin
// page's notice).

package access

import (
	"errors"
	"zonewiki/internal/store"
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
