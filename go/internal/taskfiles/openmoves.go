// The open moves of tasks between stores: a task moved across stores
// lands as a sequence, its new file first, its old one after
// (store.LandSequence); where the old one's part is left or pending, the
// task is in both files while the sequence's intent is open. The copy in
// the file in place wins (superseded): the old copy is no one's task, so
// Find, the views and a write read the move as made, and the next write
// of the old file drops it.

package taskfiles

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"sync"
	"zonewiki/internal/oplog"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
)

// OpenMove: a sequence of task landings whose intent is open: its id,
// the rels of the files of its parts in place (Placed) and of those not
// (Open: left or pending), of these those the start may still land
// (Pending), each as its part names them, and the ids of the tasks it
// moved and whose old copies it hides (Moved), as its intent recorded them
// and the starts noted: never as the files are now, so a task closed, deleted
// or moved on from its new file doesn't bring its old copy back; but none a
// later write put back (GiveBack). Shown: those it moved whose old copies are
// read again, as a start didn't find the new ones or found their space closed,
// so only an admin closes the move (closeGivenBack). Unsettled: those of Moved
// whose new copies no start has found yet; Lost: of these, those whose new file
// a start found gone, and couldn't tell why (mayDrop).
type OpenMove struct {
	ID                                  string
	Placed, Open, Pending, Moved, Shown []string
	Unsettled, Lost                     []string
}

// openMoves: OpenMoves' answer, kept while a write is in progress
// (from Lock to Unlock: every task sequence lands under Lock, the
// start's too), its error too; outside a write, while readers hold the
// view (readLock: from the first reader in to the last one out, never
// across a write's Lock or Unlock), its answer but not its error, so a
// read operation asks once, not once per file. last: the last answer
// told, which a reader's read uses where the open moves can't be told
// (superseded: the old copies known hidden, never shown beside the new).
// live: the task landing in progress across files of more than one
// owner, by the rel of each file it takes tasks from, the ids of those
// whose file to come holds them now (seeLive), so a reader between its
// parts reads each such task once, in its new file: the open moves
// can't tell them, as a sequence being landed is no open one
// (store.OpenSequences leaves it out, and its parts are noted only after
// their files are placed). Nil outside one; forgotten with the moves,
// in the same section, so that no reader takes a kept answer that lacks
// a sequence ended in part beside a live already gone (forgetMoves).
type openMoves struct {
	mu      sync.Mutex
	writing bool
	known   bool
	moves   []OpenMove
	err     error
	readers int
	last    []OpenMove
	live    map[string]map[string]bool
}

// moving: the open moves (OpenMoves), asked once per write and once per
// read operation outside one (openMoves); none where it isn't set (one
// store). Where they can't be told, the last told with the error.
func (s *Store) moving() ([]OpenMove, error) {
	s.moves.mu.Lock()
	defer s.moves.mu.Unlock()
	return s.movingLocked()
}

// movingLocked: moving, under moves.mu.
func (s *Store) movingLocked() ([]OpenMove, error) {
	if s.OpenMoves == nil {
		return nil, nil
	}
	if s.moves.known && (s.moves.writing || s.moves.readers > 0) {
		if s.moves.err != nil {
			return s.moves.last, s.moves.err
		}
		return s.moves.moves, nil
	}
	moves, err := s.OpenMoves()
	if err != nil {
		oplog.Logf("task files: the open moves can't be told: %v", err)
	} else {
		s.moves.last = moves
	}
	if s.moves.writing || s.moves.readers > 0 && err == nil {
		s.moves.known, s.moves.moves, s.moves.err = true, moves, err
	}
	if err != nil {
		return s.moves.last, err
	}
	return moves, nil
}

// readLock: the view held by a reader (view.RLock), the open moves kept
// for the readers holding it (openMoves); readUnlock lets it go.
func (s *Store) readLock() {
	s.view.RLock()
	s.moves.mu.Lock()
	defer s.moves.mu.Unlock()
	if s.moves.readers == 0 && !s.moves.writing {
		s.moves.known, s.moves.moves, s.moves.err = false, nil, nil
	}
	s.moves.readers++
}

// readUnlock: readLock's view let go, the open moves forgotten once the
// last reader is out (outside a write).
func (s *Store) readUnlock() {
	s.moves.mu.Lock()
	s.moves.readers--
	if s.moves.readers == 0 && !s.moves.writing {
		s.moves.known, s.moves.moves, s.moves.err = false, nil, nil
	}
	s.moves.mu.Unlock()
	s.view.RUnlock()
}

// keepMoves: the open moves kept from their next read to the end of
// the write that begins (Lock), none kept before.
func (s *Store) keepMoves() {
	s.moves.mu.Lock()
	defer s.moves.mu.Unlock()
	s.moves.writing, s.moves.known, s.moves.moves, s.moves.err = true, false, nil, nil
}

// forgetMoves: the open moves asked again at the next read, the live
// landing's (live) forgotten with them; at the end of a write (Unlock),
// kept no longer.
func (s *Store) forgetMoves(done bool) {
	s.moves.mu.Lock()
	defer s.moves.mu.Unlock()
	s.moves.known, s.moves.moves, s.moves.err, s.moves.live = false, nil, nil, nil
	s.moves.writing = s.moves.writing && !done
}

// forgetLive: once a landing returned (settle), the open moves asked
// again where it was live (forgetMoves): a sequence it ended in part is
// an open one now, which hides what live did.
func (s *Store) forgetLive() {
	s.moves.mu.Lock()
	defer s.moves.mu.Unlock()
	if s.moves.live != nil {
		s.moves.known, s.moves.moves, s.moves.err, s.moves.live = false, nil, nil, nil
	}
}

// seeLive: after a part of tl was placed or taken back (placing, under
// the view, each file looked at once), live set to what a reader drops until tl has returned:
// from each file tl takes a task from to a file of another owner (the
// landing may be one across stores, landed a part at a time), that task
// where the file tl writes it into holds it now. Never both copies
// dropped, nor one whose other isn't on disk; a task tl writes into two
// files drops nothing.
func (s *Store) seeLive(tl *taskLanding) {
	var live map[string]map[string]bool
	held := map[string]map[string]bool{}
	for from, ids := range tl.leaves {
		for _, id := range ids {
			to, ok := tl.into(id)
			if !ok || to == from || s.sameOwner(from, to) {
				continue
			}
			if live == nil {
				live = map[string]map[string]bool{}
			}
			if held[to] == nil {
				held[to] = s.idsIn([]string{to})
			}
			if held[to][id] {
				if live[from] == nil {
					live[from] = map[string]bool{}
				}
				live[from][id] = true
			}
		}
	}
	if live == nil {
		return // no task goes to another owner's file
	}
	s.moves.mu.Lock()
	defer s.moves.mu.Unlock()
	s.moves.live = live
}

// sameOwner: the task files a and b are both one owner's (one store's:
// no landing between them is a sequence).
func (s *Store) sameOwner(a, b string) bool {
	oa, okA := s.FileOwner(a)
	ob, okB := s.FileOwner(b)
	return okA && okB && oa == ob
}

// superseded: the ids of the tasks of the file rel that an open move
// took to another file (supersedes), or the live landing does (live),
// both read in one section. err: the open moves can't be told, the ids
// as the last told have them (moving).
func (s *Store) superseded(rel string) (map[string]bool, error) {
	s.moves.mu.Lock()
	moves, err := s.movingLocked()
	out := maps.Clone(s.moves.live[rel])
	s.moves.mu.Unlock()
	for _, m := range moves {
		if !m.supersedes(rel) {
			continue
		}
		if out == nil {
			out = map[string]bool{}
		}
		for _, id := range m.Moved {
			out[id] = true
		}
	}
	return out, err
}

// HoldsTask: whether a task file, any, of the space the task files among rels
// are of holds the task id now; told false where it isn't found and not all of
// them can be read or listed, or the space is no one's now: never "not there".
// Asked under Lock of the space a stopped move went into: by a start, which
// settles by it what is hidden (access.settleCopies), and by a write about to
// drop an old copy no start has settled (mayDrop), which hides nothing by it.
func (s *Store) HoldsTask(rels []string, id string) (there, told bool) {
	var owners []Owner
	for _, rel := range rels {
		if o, ok := s.FileOwner(rel); ok {
			owners = append(owners, o)
		}
	}
	files, err := s.Files(owners)
	told = err == nil && len(owners) > 0
	for _, f := range files {
		tasks, exists, ok := s.peekFile(f.Path)
		if slices.ContainsFunc(tasks, func(t *Task) bool { return t.ID == id }) {
			return true, true
		}
		told = told && (ok || !exists)
	}
	return false, told
}

// supersedes: whether the tasks m moved (Moved) are no one's in the file
// rel: rel is a file of a part of m not in place. A file both in place
// and not in one move (it gained and loses) is in place: which copy is
// the move's can't be told by its files, and both are read (landTasks
// doesn't answer such a move saved).
func (m OpenMove) supersedes(rel string) bool {
	return !slices.Contains(m.Placed, rel) && slices.Contains(m.Open, rel)
}

// givenBack: the tasks the write's files put into a file where an open
// move superseded them (a task moved back), by the move's id: given
// back (GiveBack) as the write lands, so the move no longer hides the
// copy put back, nor, once it closes, is its old copy read. Refused
// (ErrMoveUnfinished) where the file still holds the move's old copy
// and the start may still take it away (Pending): the move back waits
// for that start; once its loss is left, or its file no longer holds
// the task (a write dropped it), the write takes the old copy's place.
// So is a task whose old copy there is shown again (Shown) and which the write
// takes out of another owner's file: a later start may find it there still.
// Where the open moves can't be told, untold's refusal.
func (s *Store) givenBack(files []planned) (map[string][]string, error) {
	moves, err := s.moving()
	if err != nil {
		return nil, untold(err)
	}
	var back map[string][]string
	for _, f := range files {
		rel, err := s.relOf(f.path)
		if err != nil {
			continue
		}
		for _, m := range moves {
			if !m.supersedes(rel) {
				continue
			}
			for _, t := range f.tasks {
				switch shown := slices.Contains(m.Shown, t.ID); {
				case !shown && !slices.Contains(m.Moved, t.ID), shown && !s.takenFrom(files, f.owner, t.ID):
				case !shown && slices.Contains(m.Pending, rel) && s.idsIn([]string{rel})[t.ID]:
					return nil, ErrMoveUnfinished
				default:
					if back == nil {
						back = map[string][]string{}
					}
					back[m.ID] = append(back[m.ID], t.ID)
				}
			}
		}
	}
	return back, nil
}

// putsBack: f, planned, is to hold a task whose old copy there an open
// move hides (superseded). Where the open moves can't be told, untold's
// refusal.
func (s *Store) putsBack(f planned) (bool, error) {
	rel, err := s.relOf(f.path)
	if err != nil {
		return false, nil // no file of the store's: no move's
	}
	hidden, err := s.superseded(rel)
	if err != nil {
		return false, untold(err)
	}
	return slices.ContainsFunc(f.tasks, func(t *Task) bool { return hidden[t.ID] }), nil
}

// takenFrom: whether one of the write's files, of another owner than to, holds
// the task id now and isn't to after it.
func (s *Store) takenFrom(files []planned, to Owner, id string) bool {
	is := func(t *Task) bool { return t.ID == id }
	return slices.ContainsFunc(files, func(f planned) bool {
		held, _, _ := s.peekFile(f.path)
		return f.owner != to && slices.ContainsFunc(held, is) && !slices.ContainsFunc(f.tasks, is)
	})
}

// ErrMoveUnfinished: givenBack's refusal, and Carry's (OldCopyAt): a
// task moved back into a file, or its upload to a place, whose earlier
// move away the next start is to finish.
var ErrMoveUnfinished = refusal.RefuseAs(refusal.RefusedConflict, msgMoveUnfinished)

// ErrListStays: madeInPartAnswer's for a move that is whole but for its
// registry. A door tells it apart with errors.Is, as ErrListPartly.
var ErrListStays = refusal.RefuseAs(refusal.RefusedConflict, msgListStays)

// ErrListPartly: madeInPartAnswer's for a list's delete that isn't whole,
// its sequence open.
var ErrListPartly = refusal.RefuseAs(refusal.RefusedConflict, msgListPartly)

// ErrListGone: madeInPartAnswer's for a list's delete that isn't whole,
// the list gone from its registry already.
var ErrListGone = refusal.RefuseAs(refusal.RefusedConflict, msgListGone)

// untold: the refusal a write gets where the open moves can't be told
// (err, from moving), as what they hide can't be: err itself where it is
// one (OpenMoves', in words: an intent can't be read, or the sequences
// can't be listed), until an admin mends that; ErrCorrupt for any other.
// A reader reads each id once (onceEach).
func untold(err error) error {
	if _, ok := refusal.RefusalOf(err); ok {
		return err
	}
	return ErrCorrupt
}

// onceEach: tasks with each id once, the first copy kept, where the open
// moves can't be told now (moving): an old copy an open move hides can't
// be told from its new one then, and no reader reads both; as they are
// otherwise, and those without an id (unique).
func (s *Store) onceEach(tasks []*Task) []*Task {
	if _, err := s.moving(); err == nil {
		return tasks
	}
	seen := map[string]bool{}
	return slices.DeleteFunc(slices.Clone(tasks), func(t *Task) bool {
		dup := seen[t.ID] && t.ID != ""
		seen[t.ID] = true
		return dup
	})
}

// OldCopyAt: whether the file rel is one an open move took the task's
// copy from (a file of a part of it not in place: supersedes), and
// whether the start may still take it away (Pending); an error where
// the open moves can't be told. Carry asks it of a file in the way of
// an upload moved back.
func (s *Store) OldCopyAt(rel string) (open, pending bool, err error) {
	moves, err := s.moving()
	if err != nil {
		return false, false, err
	}
	for _, m := range moves {
		if m.supersedes(rel) {
			open = true
			pending = pending || slices.Contains(m.Pending, rel)
		}
	}
	return open, pending, nil
}

// closeGivenBack: after the landing l, made in whole or in part, each
// open move that is left nothing to do closed (CloseMove): the start may
// land none of its parts (Pending empty), l took over every file it
// left (each of its Open rels one l writes or rests on: a task file a
// task was given back into, an old upload a task moved back reuses or
// keeps beside its own: carriedUpload), and none of those files holds a
// task it moved and still hides (Moved, without those given back:
// stillHides, a file that can't be read keeping it open): its left
// parts' files are the tasks' again, no admin's to take away. Never one with
// an old copy shown again (Shown): an admin is told; nor one no start has
// found all new copies of (Unsettled): the next one does, or tells. Logged
// where that fails: the move stays open, as it was, or is closed with
// only its intent's folder left, which the next start removes.
func (s *Store) closeGivenBack(l storage.Landing) {
	if s.CloseMove == nil {
		return
	}
	s.forgetMoves(false)
	defer s.forgetMoves(false)
	moves, err := s.moving()
	if err != nil {
		return
	}
	took := map[string]bool{}
	for _, w := range l.Writes {
		took[w.Rel] = true
	}
	for _, e := range l.Expect {
		took[e.Rel] = true
	}
	for _, m := range moves {
		if len(m.Shown) > 0 || len(m.Unsettled) > 0 || len(m.Open) == 0 || len(m.Pending) > 0 || !allIn(m.Open, took) {
			continue
		}
		if hides, err := s.stillHides(m); hides || err != nil {
			if err != nil {
				oplog.Logf("task files: the move %s, whose files a move back took over, stays open: %v", m.ID, err)
			}
			continue
		}
		if err := s.CloseMove(m.ID); err != nil { // the move open still, or closed but for its folder, as err says
			oplog.Logf("task files: closing the move %s, whose files a move back took over: %v", m.ID, err)
		}
	}
}

// stillHides: whether a task file among m's Open rels (FileOwner) holds
// a task m moved and still hides (Moved); an error where one can't be
// read, never read as holding none (closeGivenBack keeps the move then).
func (s *Store) stillHides(m OpenMove) (bool, error) {
	for _, rel := range m.Open {
		if _, ok := s.FileOwner(rel); !ok {
			continue // an upload, no task file
		}
		tasks, _, ok := s.peekFile(filepath.Join(s.Root(), filepath.FromSlash(rel)))
		if !ok {
			return false, fmt.Errorf("its file %s can't be read", rel)
		}
		if slices.ContainsFunc(tasks, func(t *Task) bool { return slices.Contains(m.Moved, t.ID) }) {
			return true, nil
		}
	}
	return false, nil
}

// allIn: every one of rels is in set.
func allIn(rels []string, set map[string]bool) bool {
	return !slices.ContainsFunc(rels, func(r string) bool { return !set[r] })
}

// giveBack: back (givenBack) noted in each move's intent (GiveBack),
// given or, where the write was refused whole, no longer; the moves
// asked again after. An error at the first that fails: where given,
// those noted before it taken back (the write is refused); where taken
// back, the caller logs it.
func (s *Store) giveBack(back map[string][]string, given bool) error {
	if len(back) == 0 {
		return nil
	}
	defer s.forgetMoves(false)
	if s.GiveBack == nil {
		return errors.New("task files: no one notes a task moved back")
	}
	ids := slices.Sorted(maps.Keys(back))
	for i, id := range ids {
		if err := s.GiveBack(id, back[id], given); err != nil {
			for _, done := range ids[:i] { // given: the write is refused, none noted
				if given && s.GiveBack(done, back[done], false) != nil {
					oplog.Logf("task files: the tasks %v stay noted as moved back in %s", back[done], done)
				}
			}
			return fmt.Errorf("task files: the tasks %v moved back can't be noted in their earlier move: %w", back[id], err)
		}
	}
	return nil
}

// ListsPartOpen: an open move put owner's list registry in place and has a
// file left to do (OpenMove): what a list's delete made in part leaves
// (ErrListGone); true where the open moves can't be told.
func (s *Store) ListsPartOpen(owner Owner) bool {
	rel, err := s.relOf(s.ListsPath(owner))
	if err != nil {
		return false
	}
	moves, err := s.moving()
	return err != nil || slices.ContainsFunc(moves, func(m OpenMove) bool {
		return slices.Contains(m.Placed, rel) && len(m.Open) > 0
	})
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
// without those the last told took (a reader's read never shows an old
// copy known beside its new one; a write refuses on err).
func (s *Store) withoutSuperseded(path string, tasks []*Task) ([]*Task, error) {
	rel, err := s.relOf(path)
	if err != nil {
		return tasks, nil // no file of the store's: no move's
	}
	gone, err := s.superseded(rel)
	if len(gone) == 0 {
		return tasks, err
	}
	return slices.DeleteFunc(slices.Clone(tasks), func(t *Task) bool { return gone[t.ID] }), err
}

// keepOldCopies: files, planned, as a write may write them where they hold old
// copies an open move hides, which it drops: each such file's copies first
// settled (mayDrop). Where that fails, a file that changes in nothing else is
// left as it lies (planned's lies: what it holds still counts, keepDropped),
// logged; any other refuses the write. Asked by every caller of writePlanned, under Lock, the stamp the
// landing expects taken before (basisPeek): a hand edit after it refuses the
// landing.
func (s *Store) keepOldCopies(files []planned) ([]planned, error) {
	if moves, err := s.moving(); err != nil {
		return nil, untold(err)
	} else if len(moves) == 0 {
		return files, nil
	}
	var out []planned
	for _, f := range files {
		old, err := s.basisPeek(f.path)
		if err != nil {
			return nil, err
		}
		seen, err := s.withoutSuperseded(f.path, old)
		if err != nil {
			return nil, untold(err)
		}
		if err := s.mayDrop(f.path, old, seen); err != nil {
			if !slices.EqualFunc(seen, f.tasks, (*Task).Same) {
				return nil, err
			}
			oplog.Logf("task files: %s keeps a moved task's old copy, no other write of it is due: %v", f.path, err)
			f.lies = true
		}
		out = append(out, f)
	}
	return out, nil
}

// mayDrop: a write may drop from the file path, which holds old, the copies an
// open move hides (all but seen): nil where there are none. ErrCorrupt, logged,
// where one may be the only copy: no start has found the new one (Unsettled),
// and the new space doesn't hold it now for certain (HoldsTask), or not at all
// though a start found its file gone (Lost). Then what the history lacks of
// them is committed (CatchUp), whose error refuses the write; a view held is
// given back before, as landTasks does.
func (s *Store) mayDrop(path string, old, seen []*Task) error {
	if len(seen) == len(old) {
		return nil
	}
	s.Release()
	rel, err := s.relOf(path)
	if err != nil {
		return err
	}
	moves, err := s.moving()
	if err != nil {
		return untold(err)
	}
	for _, m := range moves {
		if !m.supersedes(rel) {
			continue
		}
		for _, t := range old {
			if !slices.Contains(m.Unsettled, t.ID) {
				continue
			}
			if there, told := s.HoldsTask(m.Placed, t.ID); !there && (!told || slices.Contains(m.Lost, t.ID)) {
				oplog.Logf("task files: the old copy of the task %s in %s may be the only one, as its new one isn't found: no write drops it until the new space can be read, a start has settled the move %s, or an admin removes it", t.ID, rel, m.ID)
				return ErrCorrupt
			}
		}
	}
	if s.CatchUp == nil {
		return nil
	}
	return s.CatchUp([]string{path})
}

// MovesUntold: MovesWord's word where the open moves can't be told.
const MovesUntold = "unknown"

// MovesWord: the open moves (OpenMoves) as a word that changes where they
// do, for who keeps what the task files' reads gave (the search's
// records); "" for none, MovesUntold where they can't be told.
func (s *Store) MovesWord() string {
	moves, err := s.moving()
	if err != nil {
		return MovesUntold
	}
	if len(moves) == 0 {
		return ""
	}
	return fmt.Sprint(moves)
}
