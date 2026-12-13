package content

import (
	"zonewiki/internal/access"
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
	return paths, s.CommitFilesLocked(access.Asker{}, "Set up lists", false, paths...)
}
