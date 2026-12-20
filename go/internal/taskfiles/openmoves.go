// The open moves of tasks between stores: a task moved across stores
// lands as a sequence, its new file first, its old one after
// (store.LandSequence); where the old one's part is left or pending, the
// task is in both files while the sequence's intent is open. The copy in
// the file in place wins (superseded): the old copy is no one's task, so
// Find, the views and a write read the move as made, and the next write
// of the old file drops it.

package taskfiles

import (
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"zonewiki/internal/oplog"
)

// OpenMove: a sequence of task landings whose intent is open: the rels
// of the files of its parts in place (Placed) and of those not (Open:
// left or pending), each as its part names them, and the ids of the
// tasks it moved (Moved), as its intent recorded them: never as the
// files are now, so a task closed, deleted or moved on from its new
// file doesn't bring its old copy back.
type OpenMove struct {
	Placed, Open, Moved []string
}

// openMoves: OpenMoves' answer, kept only while a write is in progress
// (from Lock to Unlock: every task sequence lands under Lock, the
// start's too), its error too; outside a write each read asks again.
type openMoves struct {
	mu      sync.Mutex
	writing bool
	known   bool
	moves   []OpenMove
	err     error
}

// moving: the open moves (OpenMoves), asked once per write, at each
// read outside one; none where it isn't set (one store).
func (s *Store) moving() ([]OpenMove, error) {
	if s.OpenMoves == nil {
		return nil, nil
	}
	s.moves.mu.Lock()
	defer s.moves.mu.Unlock()
	if s.moves.writing && s.moves.known {
		return s.moves.moves, s.moves.err
	}
	moves, err := s.OpenMoves()
	if err != nil {
		oplog.Logf("task files: the open moves can't be told: %v", err)
	}
	if s.moves.writing {
		s.moves.known, s.moves.moves, s.moves.err = true, moves, err
	}
	return moves, err
}

// keepMoves: the open moves kept from their next read to the end of
// the write that begins (Lock), none kept before.
func (s *Store) keepMoves() {
	s.moves.mu.Lock()
	defer s.moves.mu.Unlock()
	s.moves.writing, s.moves.known, s.moves.moves, s.moves.err = true, false, nil, nil
}

// forgetMoves: the open moves asked again at the next read; at the end
// of a write (Unlock), kept no longer.
func (s *Store) forgetMoves(done bool) {
	s.moves.mu.Lock()
	defer s.moves.mu.Unlock()
	s.moves.known, s.moves.moves, s.moves.err = false, nil, nil
	s.moves.writing = s.moves.writing && !done
}

// superseded: the ids of the tasks of the file rel that an open move
// took to another file: rel is a file of a part not in place, and the
// move moved them (Moved). A file both in place and not in one move (it
// gained and loses) is in place: which copy is the move's can't be told
// by its files, and both are read (landTasks doesn't answer such a move
// saved). No write puts a task into a file where it is superseded
// (refuseSuperseded), so no later move gives one back. err: the open
// moves can't be told.
func (s *Store) superseded(rel string) (map[string]bool, error) {
	moves, err := s.moving()
	if err != nil {
		return nil, err
	}
	var out map[string]bool
	for _, m := range moves {
		if slices.Contains(m.Placed, rel) || !slices.Contains(m.Open, rel) {
			continue
		}
		if out == nil {
			out = map[string]bool{}
		}
		for _, id := range m.Moved {
			out[id] = true
		}
	}
	return out, nil
}

// refuseSuperseded: ErrChanged where the write would put a task into a
// file of files where an open move superseded it (a task moved back
// while its move's old copy is still to be taken away): it would be
// read as no one's there, or, once that move closed, its old copy as a
// task; the start or an admin finishes that move first. ErrCorrupt
// where the open moves can't be told.
func (s *Store) refuseSuperseded(files []planned) error {
	for _, f := range files {
		rel, err := s.relOf(f.path)
		if err != nil {
			continue
		}
		gone, err := s.superseded(rel)
		if err != nil {
			return ErrCorrupt
		}
		for _, t := range f.tasks {
			if gone[t.ID] {
				return fmt.Errorf("task files: the task %s goes into %s, which still holds its old copy that a move across stores is to take away (the start, or an admin): %w", t.ID, rel, ErrChanged)
			}
		}
	}
	return nil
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
// took to another file (superseded), in a slice of its own (tasks may be
// the cache's: peekFile); err where the open moves can't be told, tasks
// as they are.
func (s *Store) withoutSuperseded(path string, tasks []*Task) ([]*Task, error) {
	rel, err := s.relOf(path)
	if err != nil {
		return tasks, nil // no file of the store's: no move's
	}
	gone, err := s.superseded(rel)
	if err != nil || len(gone) == 0 {
		return tasks, err
	}
	return slices.DeleteFunc(slices.Clone(tasks), func(t *Task) bool { return gone[t.ID] }), nil
}

// MovesWord: the open moves (OpenMoves) as a word that changes where they
// do, for who keeps what the task files' reads gave (the search's
// records); "" for none, a word of its own where they can't be told.
func (s *Store) MovesWord() string {
	moves, err := s.moving()
	if err != nil {
		return "unknown"
	}
	if len(moves) == 0 {
		return ""
	}
	return fmt.Sprint(moves)
}
