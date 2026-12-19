// A listing joined of several stores' skips (the router's fan-out joins
// each store's Skipped), read whole by Only me's check.

package spaces

import (
	"errors"
	"fmt"
	"testing"
	"zonewiki/internal/storage"
)

// privateSkipsElsewhere reads every Skipped of a join: a folder of the
// private space's name skipped in the second isn't passed over.
func TestPrivateSkipsElsewhereReadsEveryJoinedSkip(t *testing.T) {
	t.Parallel()
	elsewhere := &storage.Skipped{Entries: []string{"t/other/x: why"}, Folders: []string{"t/other/x"}}
	mine := &storage.Skipped{Entries: []string{"t/Notes/y: why"}, Folders: []string{"t/Notes/y"}}
	if !privateSkipsElsewhere(errors.Join(elsewhere, fmt.Errorf("dev: %w", elsewhere)), "t", "notes") {
		t.Error("two skips elsewhere refused")
	}
	if privateSkipsElsewhere(errors.Join(elsewhere, fmt.Errorf("dev: %w", mine)), "t", "notes") {
		t.Error("a skip in the private folder, in the join's second, passed")
	}
}
