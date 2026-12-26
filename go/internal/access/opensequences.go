// The open sequences as an admin is shown them (the admin page's notice,
// design-4 open point 8 (b)): the store's list narrowed to what the
// admin reads; and as the task files read them (openTaskMoves).

package access

import (
	"errors"
	"fmt"
	"maps"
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
// Open to the doors: it asks for an admin itself, and gives them only what
// they see.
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
// left), and the ids it moved, by the one rule for which old copies an open
// move hides, whatever the state of the part that was to take them away
// (pending, or left for any reason): those of the tasks its parts in place
// put (movedIDs), but those whose new copy a start didn't find, or found in a
// closed space (store.OpenSequence.Copies). These are shown at the old place
// again, to its readers, and the next write of the old file keeps them. All as
// its record says, not as the files are now; none a later write put back
// (store.OpenSequence.Back). An error where the open sequences can't be listed
// or one's intent can't be read (logged), in the words a write is refused with
// (pagefiles.SequenceUnread): what it moved can't be told, so it fails closed
// (writes refused, each id read once), whatever its kind.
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
		m := taskfiles.OpenMove{ID: o.ID}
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
		movedCopies(o, &m)
		moves = append(moves, m)
	}
	if len(unreadable) > 0 {
		return nil, pagefiles.SequenceUnread(fmt.Errorf("the open sequences %v can't be read: %w", unreadable, storage.ErrSequenceUnread))
	}
	return moves, nil
}

// movedCopies: the tasks o moved filed in m by what its record says of their
// copies: Moved, of these Unsettled and Lost, or Shown (openTaskMoves).
func movedCopies(o store.OpenSequence, m *taskfiles.OpenMove) {
	put := movedIDs(o.Parts)
	for _, id := range slices.Sorted(maps.Keys(put)) {
		there, noted := o.Copies[id]
		switch {
		case slices.Contains(o.Back, id):
			continue
		case noted && !there:
			m.Shown = append(m.Shown, id)
			continue
		}
		m.Moved = append(m.Moved, id)
		if noted {
			continue
		}
		m.Unsettled = append(m.Unsettled, id)
		if gone, _ := put[id].CopyLost(); gone {
			m.Lost = append(m.Lost, id)
		}
	}
}

// movedIDs: the tasks the parts of a sequence moved, by id the part that put
// each: those the texts of its parts in place hold (the task files they put; a
// registry or anything else is no task list), narrowed to those the parts not
// in place name in their trailers (the tasks they changed) where these name
// every one (no More-Tasks), so a task the files that lose kept is never taken
// for moved.
func movedIDs(parts []store.OpenPart) map[string]store.OpenPart {
	put := map[string]store.OpenPart{}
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
		for _, text := range p.Texts {
			tasks, _ := taskmodel.Parse([]byte(text))
			for _, t := range tasks {
				put[t.ID] = p
			}
		}
	}
	maps.DeleteFunc(put, func(id string, _ store.OpenPart) bool { return all && !named[id] })
	return put
}

// settleCopies: the store's SettleCopies: what the starts before noted of the
// tasks o moved (store.OpenSequence.Copies), and what this one adds: true, for
// good, where the new space holds the task, but false where that space is
// closed since; where none of its files does, false of a part whose files are
// gone (store.OpenPart.Gone), true of another (it was taken out on purpose), if
// that is told and nothing is noted yet. Where it can't be told (taskfiles'
// HoldsTask) what was noted stays, as does false of a task shown since and not
// found.
func (ac *Access) settleCopies(o store.OpenSequence, told bool) map[string]bool {
	copies := map[string]bool{}
	maps.Copy(copies, o.Copies)
	for id, p := range movedIDs(o.Parts) {
		_, closed := p.CopyLost()
		if copies[id] && !closed {
			continue
		}
		_, noted := copies[id]
		switch there, known := ac.TaskFiles.HoldsTask(p.Rels, id); {
		case there:
			copies[id] = !closed
		case known && !noted && (p.Gone || told):
			copies[id] = !p.Gone
		}
	}
	return copies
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
