package taskfiles

import (
	"zonewiki/internal/asker"
)

// pendingListsLanded: a test's registry written (WriteListsOf: pending)
// and landed at once as Zonewiki's (CommitFilesLocked), as what a test
// sets up before what it tests; WriteListsOf's paths.
func pendingListsLanded(s *Store, owner Owner, r *Registry) ([]string, error) {
	paths, err := s.WriteListsOf(owner, r)
	if err != nil {
		return nil, err
	}
	return paths, s.CommitFilesLocked(asker.Asker{}, "Set up lists", false, paths...)
}
