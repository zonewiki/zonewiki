// A listing of a task folder joined of several stores' skips (the
// router's fan-out joins each store's Skipped).

package taskfiles

import (
	"errors"
	"fmt"
	"testing"
	"zonewiki/internal/storage"
)

// listedUnreadable names a folder any Skipped of the join couldn't go
// into, not only the first's.
func TestListedUnreadableReadsEveryJoinedSkip(t *testing.T) {
	t.Parallel()
	err := errors.Join(&storage.Skipped{Entries: []string{"r/p: why"}, Pages: []string{"r/p"}},
		fmt.Errorf("dev: %w", &storage.Skipped{Entries: []string{"r/f: why"}, Folders: []string{"r/f"}}))
	if got := listedUnreadable(err, "r"); got != Unreadable("r/f/") {
		t.Errorf("listedUnreadable: %v; want the second store's folder", got)
	}
}
