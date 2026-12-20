// The open sequences as an admin is shown them (the admin page's notice,
// design-4 open point 8 (b)): the store's list narrowed to what the
// admin reads; and as the task files read them (openTaskMoves).

package access

import (
	"errors"
	"slices"
	"strings"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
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

// openTaskMoves: the task store's OpenMoves: each open sequence of task
// landings (store.SequenceTasks, OpenSequences) in the order they were
// made, the files of its parts in place and of the others; one whose
// intent can't be read is logged and passed over (what it moved can't be
// told: both copies are read, as before the move). An error where the
// open sequences can't be listed.
func (ac *Access) openTaskMoves() ([]taskfiles.OpenMove, error) {
	open, err := ac.OpenSequences()
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(open, func(a, b store.OpenSequence) int { return strings.Compare(a.At, b.At) })
	var moves []taskfiles.OpenMove
	for _, o := range open {
		if o.Unreadable {
			oplog.Logf("task files: the open sequence %s can't be read: what it moves is read in both its files", o.ID)
		}
		if o.Kind != store.SequenceTasks {
			continue
		}
		var m taskfiles.OpenMove
		for _, p := range o.Parts {
			if p.Placed() {
				m.Placed = append(m.Placed, p.Rels...)
			} else {
				m.Open = append(m.Open, p.Rels...)
			}
		}
		moves = append(moves, m)
	}
	return moves, nil
}
