package pages

import (
	"strings"
	"testing"

	"zonewiki/internal/storage"
)

// An undo's part in a store with none of the undone changes (its task
// files alone) says neither them nor how many there were.
func TestUndoPartElsewhereSaysNoCount(t *testing.T) {
	a, b := storage.Version(strings.Repeat("3f2a9c1d", 5)), storage.Version(strings.Repeat("ab", 32))
	both := &UndoPlan{Commits: []undoCommit{{Sha: storage.VersionAt{Store: "dev", ID: a}, subject: "Edit b"}, {Sha: storage.VersionAt{Store: "main", ID: b}, subject: "Edit a"}}}
	if got, want := string(both.MessageIn("ops")), "Undo changes made in other spaces"; got != want {
		t.Errorf("the part in ops: %q; want %q", got, want)
	}
}
