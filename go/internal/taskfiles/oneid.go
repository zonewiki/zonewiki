// One task of an id in an owner's files: reads and writes keep one (unique,
// oneOfTwo), so a task filed where its owner to be has another of its id
// would cost one of the two at the next write. A write that would do so is
// refused (oneOfEachID).

package taskfiles

import (
	"slices"
	"zonewiki/internal/oplog"
	"zonewiki/internal/refusal"
)

// ErrIDTaken: oneOfEachID's refusal.
var ErrIDTaken = refusal.RefuseAs(refusal.RefusedConflict, msgIDTaken)

// oneOfEachID: ErrIDTaken where files, planned, put a task of another
// owner's into the files of an owner who has another task of its id, in
// files or in one the write didn't read (an archive), or in the place of
// that one (planned's replaced). A stopped move's old
// copy is no other task: an open move's record names it at that owner's
// file (oldCopyOf), and the task moved back takes its place (givenBack,
// unique). Asked after mayWritePlanned, so of who writes there alone.
func (s *Store) oneOfEachID(files []planned) error {
	came, err := s.cameIn(files)
	if err != nil || len(came) == 0 {
		return err
	}
	had, err := s.idOwners(files)
	if err != nil {
		return err
	}
	beside := map[Owner]map[string]bool{}
	for _, c := range came {
		if c.instead {
			if s.replacesAnother(c, had[c.id]) {
				return ErrIDTaken
			}
			continue
		}
		if !slices.ContainsFunc(had[c.id], func(o Owner) bool { return o != c.owner }) {
			continue // no other owner's: made here, or moved between the owner's own files
		}
		if beside[c.owner] == nil {
			if beside[c.owner], err = s.idsBeside(c.owner, files); err != nil {
				return err
			}
		}
		if (c.twice || !slices.Contains(had[c.id], c.owner) && beside[c.owner][c.id]) && !s.oldCopyOf(c.owner, c.id) {
			return ErrIDTaken
		}
	}
	return nil
}

// replacesAnother: c takes the place of another task, not of an older copy of
// itself: its owner's, who then holds it in another file (had), or a stopped
// move's.
func (s *Store) replacesAnother(c arrival, had []Owner) bool {
	return (c.twice || !slices.Contains(had, c.owner)) && !s.oldCopyOf(c.owner, c.id)
}

// arrival: a task a planned file is to hold and doesn't now; twice: its
// owner is to have two of its id; instead: it takes the place of the one
// of its id there (planned's replaced).
type arrival struct {
	id             string
	owner          Owner
	twice, instead bool
}

// cameIn: the arrivals of files; none without an id, which no other has.
func (s *Store) cameIn(files []planned) ([]arrival, error) {
	var came []arrival
	for _, f := range files {
		for _, id := range f.replaced {
			came = append(came, arrival{id: id, owner: f.owner, instead: true})
		}
		if s.holds(f.path, f.tasks) {
			continue
		}
		old, err := s.seenIn(f.path)
		if err != nil {
			return nil, err
		}
		held := map[string]int{}
		for _, t := range old {
			held[t.ID]++
		}
		for _, t := range f.tasks {
			if held[t.ID]--; held[t.ID] < 0 && t.ID != "" {
				came = append(came, arrival{id: t.ID, owner: f.owner})
			}
		}
	}
	if len(came) == 0 {
		return nil, nil
	}
	type at struct {
		id    string
		owner Owner
	}
	to := map[at]int{}
	for _, f := range files {
		for _, t := range f.tasks {
			to[at{t.ID, f.owner}]++
		}
	}
	for i, c := range came {
		came[i].twice = to[at{c.id, c.owner}] > 1
	}
	return came, nil
}

// seenIn: the tasks the file at path holds now, without an open move's old
// copies; refused where they can't be told.
func (s *Store) seenIn(path string) ([]*Task, error) {
	held, exists, ok := s.peekFile(path)
	if exists && !ok {
		return nil, ErrCorrupt
	}
	seen, err := s.withoutSuperseded(path, held)
	if err != nil {
		return nil, untold(err)
	}
	return seen, nil
}

// idOwners: by id, the owners whose files among files hold it now (seenIn),
// but for the tasks replaced there.
func (s *Store) idOwners(files []planned) (map[string][]Owner, error) {
	had := map[string][]Owner{}
	for _, f := range files {
		seen, err := s.seenIn(f.path)
		if err != nil {
			return nil, err
		}
		for _, t := range seen {
			if !slices.Contains(f.replaced, t.ID) && !slices.Contains(had[t.ID], f.owner) {
				had[t.ID] = append(had[t.ID], f.owner)
			}
		}
	}
	return had, nil
}

// idsBeside: the ids of the tasks in owner's files that aren't among files
// (seenIn); ErrCorrupt where one can't be read or listed.
func (s *Store) idsBeside(owner Owner, files []planned) (map[string]bool, error) {
	all, err := s.Files([]Owner{owner})
	if err != nil {
		oplog.Logf("task files: %v", err)
		return nil, ErrCorrupt
	}
	ids := map[string]bool{}
	for _, f := range all {
		if slices.ContainsFunc(files, func(p planned) bool { return p.path == f.Path }) {
			continue
		}
		seen, err := s.seenIn(f.Path)
		if err != nil {
			return nil, err
		}
		for _, t := range seen {
			ids[t.ID] = true
		}
	}
	return ids, nil
}

// oldCopyOf: an open move took the task id from a file of owner's (Moved),
// also where its old copy there is shown again (Shown).
func (s *Store) oldCopyOf(owner Owner, id string) bool {
	moves, _ := s.moving() // told, or seenIn had refused
	return slices.ContainsFunc(moves, func(m OpenMove) bool {
		return (slices.Contains(m.Moved, id) || slices.Contains(m.Shown, id)) &&
			slices.ContainsFunc(m.Open, func(rel string) bool {
				o, ok := s.FileOwner(rel)
				return ok && o == owner && m.supersedes(rel)
			})
	})
}
