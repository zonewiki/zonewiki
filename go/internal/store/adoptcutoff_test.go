package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAdoptCutOffIn: 0.9.0's journal refuses whatever it is (a link that
// leads nowhere too), and one that can't be looked for refuses as well:
// only a journal that isn't there is none.
func TestAdoptCutOffIn(t *testing.T) {
	t.Parallel()
	none := t.TempDir()
	if err := AdoptCutOffIn(none); err != nil {
		t.Errorf("no .zone: %v", err)
	}
	link := t.TempDir()
	if err := os.Mkdir(StateDirIn(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("nowhere", filepath.Join(StateDirIn(link), adoptJournalName)); err != nil {
		t.Skip(err)
	}
	if err := AdoptCutOffIn(link); err == nil || !strings.Contains(err.Error(), "was cut off") {
		t.Errorf("a link there: %v, want refused", err)
	}
	blind := t.TempDir()
	if err := os.WriteFile(StateDirIn(blind), nil, 0o600); err != nil { // Lstat below a file: ENOTDIR
		t.Fatal(err)
	}
	if err := AdoptCutOffIn(blind); err == nil || !strings.Contains(err.Error(), "can't be looked for") {
		t.Errorf("a .zone that can't be looked into: %v, want refused", err)
	}
}
