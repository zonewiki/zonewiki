package wiki

import (
	"zonewiki/internal/asker"
	"zonewiki/internal/taskfiles"
)

// pendingListsLanded: a test's registry written (WriteListsOf: pending)
// and landed at once as Zonewiki's (CommitFilesLocked), as what a test
// sets up before what it tests; WriteListsOf's paths.
func pendingListsLanded(s *taskfiles.Store, owner taskfiles.Owner, r *taskfiles.Registry) ([]string, error) {
	paths, err := s.WriteListsOf(owner, r)
	if err != nil {
		return nil, err
	}
	return paths, s.CommitFilesLocked(asker.Asker{}, "Set up lists", false, paths...)
}
