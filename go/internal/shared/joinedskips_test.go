// A listing's error joined of several stores' skips (the router's
// fan-out joins each store's Skipped), as Listed takes it.

package shared

import (
	"errors"
	"fmt"
	"testing"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/storage"
)

// Listed logs the entries of every Skipped of a join, not only the first's.
func TestListedLogsEveryJoinedSkip(t *testing.T) {
	sh := &Shared{}
	err := errors.Join(&storage.Skipped{Entries: []string{"main/a.md: why"}}, fmt.Errorf("dev: %w", &storage.Skipped{Entries: []string{"dev/b.md: why"}}))
	plaintest.StderrOf(t, func() {
		if got := sh.Listed(err); got != nil {
			t.Errorf("Listed: %v; want nil", got)
		}
	})
	if !sh.skipsLogged.seen["main/a.md: why"] || !sh.skipsLogged.seen["dev/b.md: why"] {
		t.Errorf("logged %v; want both stores' entries", sh.skipsLogged.seen)
	}
}
