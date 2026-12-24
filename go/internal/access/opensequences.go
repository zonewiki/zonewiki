// The open sequences as an admin is shown them (the admin page's notice,
// design-4 open point 8 (b)): the store's list narrowed to what the
// admin reads; and as the task files read them (openTaskMoves).

package access

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// OpenSequencesSeen: the store's open sequences (OpenSequences) for the
// admin user, each part's files narrowed to those of a store whose home
// user sees and that they see themselves, the rest counted (Unseen):
// who doesn't read a space sees its key, never its page names; never
// a part's message or texts (the tasks it moved); after them each deleted
// space's folder left without its record (LostErasures). An error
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
			p := open[i].Parts[j]
			reads := ac.Sees(ac.PlaceIn(p.Store), user)
			seen := store.OpenPart{Store: p.Store, State: p.State, Why: p.Why, Unseen: p.Unseen, Kept: p.Kept} // what it moved (Message, Texts) is no admin's to read, nor a field not named here
			for _, rel := range p.Rels {
				if reads && ac.Sees(ac.PlaceOf(rel), user) {
					seen.Rels = append(seen.Rels, rel)
				} else {
					seen.Unseen++
				}
			}
			open[i].Parts[j] = seen
		}
		open[i].Back = nil
	}
	lost, err := ac.LostErasures()
	if err != nil {
		return nil, err
	}
	return append(open, lost...), nil
}

// openTaskMoves: the task store's OpenMoves: each open sequence of task
// landings (store.SequenceTasks, OpenSequences) in the order they were
// made, its id, the files of its parts in place and of the others, of
// these those the start may still land (pending, not kept behind a gain
// left), and the ids it moved whose old copies it hides (movedIDs), as its
// intent recorded them: never from the files as they are now, which a later
// write changes; but those a later write put back (store.OpenSequence.Back).
// Shown where a part of it lost its new copies (CopyLost). An error
// where the open sequences can't be listed or one's intent can't be read
// (logged), in the words a write is refused with (pagefiles.SequenceUnread):
// what it moved can't be told, so it fails closed (writes refused, each id
// read once), whatever its kind.
func (ac *Access) openTaskMoves() ([]taskfiles.OpenMove, error) {
	open, err := ac.OpenSequences()
	if err != nil {
		oplog.Logf("task files: %v: every write of the tasks is refused until an admin mends it", err)
		return nil, pagefiles.SequenceUnread(err)
	}
	slices.SortStableFunc(open, func(a, b store.OpenSequence) int { return strings.Compare(a.At, b.At) })
	var moves []taskfiles.OpenMove
	var unreadable []string
	for _, o := range open {
		if o.Unreadable {
			oplog.Logf("task files: the open sequence %s can't be read: what it moves can't be told, every write of the tasks is refused until an admin mends or removes it", o.ID)
			unreadable = append(unreadable, o.ID)
		}
		if o.Kind != store.SequenceTasks {
			continue
		}
		m := taskfiles.OpenMove{ID: o.ID, Shown: slices.ContainsFunc(o.Parts, store.OpenPart.CopyLost)}
		for _, p := range o.Parts {
			switch {
			case p.Placed():
				m.Placed = append(m.Placed, p.Rels...)
			case p.Pending():
				m.Pending = append(m.Pending, p.Rels...)
				fallthrough
			default:
				m.Open = append(m.Open, p.Rels...)
			}
		}
		m.Moved = slices.DeleteFunc(movedIDs(o.Parts), func(id string) bool { return slices.Contains(o.Back, id) })
		moves = append(moves, m)
	}
	if len(unreadable) > 0 {
		return nil, pagefiles.SequenceUnread(fmt.Errorf("the open sequences %v can't be read: %w", unreadable, storage.ErrSequenceUnread))
	}
	return moves, nil
}

// movedIDs: the ids of the tasks the parts of a sequence moved: those
// the texts of its parts in place hold (the task files they put; a
// registry or anything else is no task list), narrowed to those the
// parts not in place name in their trailers (the tasks they changed)
// where these name every one (no More-Tasks), so a task the files that
// lose kept is never taken for moved; sorted.
//
// The one rule for which old copies an open move hides, whatever the state
// of the part that was to take them away (pending, or left for any reason):
// those of the tasks its parts in place put, but not of a part whose tasks
// a start found gone or in a closed space (store.OpenPart.CopyLost). Those
// are shown at the old place again, to its readers, and the next write of
// the old file keeps them.
func movedIDs(parts []store.OpenPart) []string {
	held := map[string]bool{}
	named, all := map[string]bool{}, true
	for _, p := range parts {
		if !p.Placed() {
			mark := history.TaskMarkOfMessage(p.Message)
			all = all && mark.MoreTasks == 0
			for _, id := range mark.Tasks {
				named[id] = true
			}
			continue
		}
		if p.CopyLost() {
			continue
		}
		for _, text := range p.Texts {
			tasks, _ := taskmodel.Parse([]byte(text))
			for _, t := range tasks {
				held[t.ID] = true
			}
		}
	}
	var ids []string
	for id := range held {
		if !all || named[id] {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// giveTaskBack: the task store's GiveBack: the tasks ids noted as put
// back (given), or no longer, in the open move id's intent
// (store.GiveBack).
func (ac *Access) giveTaskBack(id string, ids []string, given bool) error {
	return ac.GiveBack(id, ids, given)
}

// closeTaskMove: the task store's CloseMove: the open move id closed
// (store.CloseGivenBack).
func (ac *Access) closeTaskMove(id string) error {
	return ac.CloseGivenBack(id)
}
