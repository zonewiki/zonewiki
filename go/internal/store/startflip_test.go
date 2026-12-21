package store

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/people"
)

// A space removed while a first write to another space makes its store:
// the scan the removal asks for begins, the made store's key goes into
// the table meanwhile (keyMade raises its gen), and the scan reads again
// instead of putting nothing: the removed space's key goes, the made one
// stays.
func TestRescanRetriesAfterFirstWriteMadeStore(t *testing.T) {
	st := firstWriteStore(t, true, "main/.git", "dev/.git")
	if !slices.Contains(takeFolderKeys(st), "dev") {
		t.Fatal("dev no key before it ended")
	}
	if err := os.Remove(filepath.Join(st.Cfg.Data, filepath.FromSlash(people.SpaceFileName("dev")))); err != nil {
		t.Fatal(err)
	}
	old := st.Settings()
	s := old.WithSpaceBook(people.LoadSpaceBook(st.StatePath(people.SpaceFilesDir), old.Spaces()))
	made := false
	st.Steps = func(step Step, l Landing) error {
		if step == stepScanRead && !made {
			made = true
			if _, err := firstWriteLand(t, st, "plans/p.md", "# p\n"); err != nil {
				t.Errorf("the first write to plans: %v", err)
			}
		}
		return nil
	}
	st.StartSettings(s)
	if _, err := st.scanStores(); err != nil {
		t.Errorf("scan: %v", err)
	}
	keys := takeFolderKeys(st)
	if slices.Contains(keys, "dev") || !slices.Contains(keys, "plans") || !made {
		t.Errorf("keys %v (first write made: %v), want plans and not dev", keys, made)
	}
}
