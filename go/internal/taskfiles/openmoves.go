// The open moves of tasks between stores: a task moved across stores
// lands as a sequence, its new file first, its old one after
// (store.LandSequence); where the old one's part is left or pending, the
// task is in both files while the sequence's intent is open. The copy in
// the file in place wins (superseded): the old copy is no one's task, so
// Find, the views and a write read the move as made, and the next write
// of the old file drops it.

package taskfiles

import (
	"path/filepath"
	"slices"
	"sync"
	"zonewiki/internal/oplog"
)

// OpenMove: a sequence of task landings whose intent is open: the rels
// of the task files of its parts in place (Placed) and of those not
// (Open: left or pending), each as its part names them.
type OpenMove struct {
	Placed, Open []string
}

// openMoves: OpenMoves' answer, kept until the write in progress ends
// (Unlock): every task sequence lands under Lock, the start's too.
type openMoves struct {
	mu    sync.Mutex
	known bool
	moves []OpenMove
	err   error
}

// moving: the open moves (OpenMoves), asked once per write; none where
// it isn't set (one store).
func (s *Store) moving() ([]OpenMove, error) {
	s.moves.mu.Lock()
	defer s.moves.mu.Unlock()
	if !s.moves.known && s.OpenMoves != nil {
		s.moves.moves, s.moves.err = s.OpenMoves()
		if s.moves.err != nil {
			oplog.Logf("task files: the open moves can't be told: %v", s.moves.err)
		}
	}
	s.moves.known = true
	return s.moves.moves, s.moves.err
}

// forgetMoves: the open moves asked again at the next read (Unlock).
func (s *Store) forgetMoves() {
	s.moves.mu.Lock()
	defer s.moves.mu.Unlock()
	s.moves.known, s.moves.moves, s.moves.err = false, nil, nil
}

// superseded: the ids of the tasks of the file rel that an open move
// took to another file: rel is a file of a part not in place, and a
// file of a part in place holds the task too. Moves are taken in their
// order, so a later one whose part in place is rel gives it back what
// its parts not in place hold. A file both in place and not in one move
// (it gained and loses) is in place: which copy is the move's can't be
// told by its files, and both are read (landTasks doesn't answer such a
// move saved). err: the open moves can't be told.
func (s *Store) superseded(rel string) (map[string]bool, error) {
	moves, err := s.moving()
	if err != nil {
		return nil, err
	}
	var out map[string]bool
	for _, m := range moves {
		switch {
		case slices.Contains(m.Placed, rel):
			for id := range s.idsIn(m.Open) {
				delete(out, id)
			}
		case slices.Contains(m.Open, rel):
			if out == nil {
				out = map[string]bool{}
			}
			for id := range s.idsIn(m.Placed) {
				out[id] = true
			}
		}
	}
	return out, nil
}

// idsIn: the ids of the tasks the files rels hold, as peekFile reads
// them (one that can't be read holds none).
func (s *Store) idsIn(rels []string) map[string]bool {
	ids := map[string]bool{}
	for _, rel := range rels {
		tasks, _, _ := s.peekFile(filepath.Join(s.Root(), filepath.FromSlash(rel)))
		for _, t := range tasks {
			ids[t.ID] = true
		}
	}
	return ids
}

// withoutSuperseded: tasks, the file path's, without those an open move
// took to another file (superseded); err where the open moves can't be
// told, tasks as they are.
func (s *Store) withoutSuperseded(path string, tasks []*Task) ([]*Task, error) {
	rel, err := s.relOf(path)
	if err != nil {
		return tasks, nil // no file of the store's: no move's
	}
	gone, err := s.superseded(rel)
	if err != nil || len(gone) == 0 {
		return tasks, err
	}
	return slices.DeleteFunc(tasks, func(t *Task) bool { return gone[t.ID] }), nil
}
