// The open sequences as an admin is shown them (the admin page's notice,
// design-4 open point 8 (b)): the store's list narrowed to what the
// admin reads.

package access

import (
	"errors"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// OpenSequencesSeen: the store's open sequences (OpenSequences) for the
// admin user, each part's files narrowed to those of a store whose home
// user sees and that they see themselves, the rest counted (Unseen):
// who doesn't read a space sees its key, never its page names. An error
// where user isn't an admin (AdminWrites) or the list can't be read:
// never "none".
func (ac *Access) OpenSequencesSeen(user Asker) ([]store.OpenSequence, error) {
	if !ac.AdminWrites(user) {
		return nil, errors.New("the open sequences are an admin's to see")
	}
	open, err := ac.OpenSequences()
	if err != nil {
		return nil, err
	}
	for i := range open {
		for j := range open[i].Parts {
			p := &open[i].Parts[j]
			reads := ac.Sees(ac.PlaceOf(place.IndexOf(p.Store)), user)
			var seen []string
			for _, rel := range p.Rels {
				if reads && ac.Sees(ac.PlaceOf(rel), user) {
					seen = append(seen, rel)
				} else {
					p.Unseen++
				}
			}
			p.Rels = seen
		}
	}
	return open, nil
}
