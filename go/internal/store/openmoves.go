// The notes of moves across stores under way (.zone/moves/open/<id>.json):
// what LandSequence is about to move, written before its first part and
// removed when it returns, so that one left is of a move a crash cut off,
// which told nobody that it stopped. A note only says where to look: whether
// a move is half done is read from the files each time (content's
// HalfMoves), and nothing is finished, taken back or hidden by it.

package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/storage"
)

// openMovesFolder: the folder of the notes in movesFolder.
const openMovesFolder = "open"

// OpenMove: a move's note: its id, when it began (RFC 3339) and by whom, the
// kind of its Sequence, the old and new rels of the pages it takes to another
// store, and the tasks it does. Its names are no reader's to be told as they
// are: who may see which is the caller's to ask.
type OpenMove struct {
	ID    string      `json:"id"`
	At    string      `json:"at"`
	User  string      `json:"user"`
	Kind  string      `json:"kind"`
	Pairs [][2]string `json:"pairs,omitempty"`
	Tasks []MovedTask `json:"tasks,omitempty"`
}

// MovedTask: a task whose files in several stores a move writes: its id and
// those stores, the old and the new in no order, as in a batch that moves
// tasks both ways each file gains and loses.
type MovedTask struct {
	ID     string             `json:"id"`
	Stores []storage.StoreKey `json:"stores"`
}

// noteOpenMove: the note of the move m of seq, cut into parts, written where it
// has one (openMoveOf), on disk before anything of the move is: where it can't
// be, the move is refused.
func (st *Store) noteOpenMove(m MovePairing, seq Sequence, parts []seqPart) error {
	note, moves := st.openMoveOf(m, seq, parts)
	if !moves {
		return nil
	}
	if err := st.writeMoveFile(st.openMovePath(note.ID), note); err != nil {
		st.dropOpenMove(note.ID) // written, but maybe not on disk
		return fmt.Errorf("a move whose note can't be written: refused, nothing written: %w", err)
	}
	return nil
}

// openMoveOf: the note of the move m of seq, cut into parts; false where
// nothing of it goes to another store that its state could show half done: a
// tag's rename, a change of tasks that stay, a list without tasks (both its
// lists.json are always there), a note's append.
func (st *Store) openMoveOf(m MovePairing, seq Sequence, parts []seqPart) (OpenMove, bool) {
	o := OpenMove{ID: m.ID, At: m.At, User: m.User, Kind: seq.Kind}
	if seq.Kind != SequenceMove && seq.Kind != SequenceTasks {
		return o, false
	}
	for _, pair := range seq.Pairs {
		from, _, fromOK := st.StoreOf(pair[0])
		to, _, toOK := st.StoreOf(pair[1])
		if strings.HasSuffix(pair[0], ".md") && fromOK && toOK && from != to {
			o.Pairs = append(o.Pairs, pair)
		}
	}
	if seq.Tasks != nil {
		o.Tasks = movedTasks(seq.Tasks, parts)
	}
	return o, len(o.Pairs)+len(o.Tasks) > 0
}

// movedTasks: the tasks that tasksOf names for parts of more than one store,
// in the order first named.
func movedTasks(tasksOf func(rels []string) []string, parts []seqPart) []MovedTask {
	var all []MovedTask
	at := map[string]int{}
	for _, p := range parts {
		for _, id := range tasksOf(partRels(p.l.Writes)) {
			i, named := at[id]
			if !named {
				i = len(all)
				at[id], all = i, append(all, MovedTask{ID: id})
			}
			if !slices.Contains(all[i].Stores, p.Key) {
				all[i].Stores = append(all[i].Stores, p.Key)
			}
		}
	}
	return slices.DeleteFunc(all, func(t MovedTask) bool { return len(t.Stores) < 2 })
}

// dropOpenMove: the note of the move id, which returns now, removed, if it has
// one. One that stays is logged: it shows while what it names is in both places.
func (st *Store) dropOpenMove(id string) {
	if err := os.Remove(st.openMovePath(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
		oplog.Logf("the note of the move %s, which has ended, can't be removed: %v", id, err)
	}
}

// DropMoveTemps: at start, before any move, the temp files of notes' and
// pairings' writes that a kill cut off are taken away: they hold pages' names,
// which would outlive their space (DropSpaceMoves goes by the files' names).
// What fails is logged and stops nothing.
func (st *Store) DropMoveTemps() {
	for _, dir := range []string{st.StatePath(movesFolder), st.StatePath(movesFolder, openMovesFolder)} {
		temps, err := atomicfile.TempsIn(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		for _, f := range temps {
			err = errors.Join(err, os.Remove(f))
		}
		if err != nil {
			oplog.Logf("a move's file whose write a kill cut off may still be in %s: %v", dir, err)
		}
	}
}

// openMovePath: the file of the move id's note.
func (st *Store) openMovePath(id string) string {
	return st.StatePath(movesFolder, openMovesFolder, id+".json")
}

// OpenMoves: the notes left by moves that were cut off, in the order of their
// ids, without those landing now; unread: the names, without .json, of those
// that can't be read as one (logged). None where the folder isn't there; an
// error where it can't be listed: never read as "none".
func (st *Store) OpenMoves() (open []OpenMove, unread []string, err error) {
	entries, err := os.ReadDir(st.StatePath(movesFolder, openMovesFolder))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, fmt.Errorf("the notes of moves cut off can't be listed: %w", err)
	}
	for _, e := range entries {
		id, isNote := strings.CutSuffix(e.Name(), ".json")
		if !isNote || st.sequenceLive(id) { // another name: a temp file, its write cut off before the move wrote anything
			continue
		}
		o, err := st.readOpenMove(id)
		switch {
		case errors.Is(err, os.ErrNotExist): // its move has returned since
		case err != nil:
			oplog.Logf("the note of a move %q can't be read: %v", id, err)
			unread = append(unread, id)
		default:
			open = append(open, o)
		}
	}
	return open, unread, nil
}

// errOneStore: a damaged note, which would tell one page or task as two copies.
var errOneStore = errors.New("it names a page or a task as moved within one store")

// readOpenMove: the note of the move id; an error where it isn't one of that
// id that names something to look at, each page and task in two stores.
func (st *Store) readOpenMove(id string) (o OpenMove, err error) {
	b, err := os.ReadFile(st.openMovePath(id))
	if err != nil {
		return o, err
	}
	if err := json.Unmarshal(b, &o); err != nil {
		return o, err
	}
	if o.ID != id || history.SequenceIDOf(id) != id || len(o.Pairs)+len(o.Tasks) == 0 {
		return o, errors.New("it isn't the note of a move of that id")
	}
	for _, pair := range o.Pairs {
		from, _, fromOK := st.StoreOf(pair[0])
		to, _, toOK := st.StoreOf(pair[1])
		if !fromOK || !toOK {
			return o, errors.New("it names a page that is in no store")
		}
		if from == to {
			return o, errOneStore
		}
	}
	for _, t := range o.Tasks {
		if !slices.ContainsFunc(t.Stores, func(k storage.StoreKey) bool { return k != t.Stores[0] }) {
			return o, errOneStore
		}
	}
	return o, nil
}

// openMoveNames: the note o names a page or a task of the store key.
func (st *Store) openMoveNames(o OpenMove, key storage.StoreKey) bool {
	in := func(rel string) bool {
		k, _, _ := st.StoreOf(rel)
		return k == key
	}
	return slices.ContainsFunc(o.Pairs, func(pair [2]string) bool { return in(pair[0]) || in(pair[1]) }) ||
		slices.ContainsFunc(o.Tasks, func(t MovedTask) bool { return slices.Contains(t.Stores, key) })
}
