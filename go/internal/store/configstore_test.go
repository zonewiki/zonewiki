package store

import (
	"os"
	"path/filepath"
	"testing"
)

// configStore: a store of its own (as testStore) whose settings file is
// text, read and put in effect as a start reads it (NewIn).
func configStore(t *testing.T, text string) *Store {
	t.Helper()
	st, err := NewIn(t.TempDir(), nil, text, func(Commit) {}, func(old, s *Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	return st
}

// Whether an import made the wiki is told by its note; a look for it that
// fails is an error, never a no.
func TestImportNoted(t *testing.T) {
	t.Parallel()
	st := configStore(t, "")
	note := st.StatePath(ImportedName)
	look := func(what string, want, fails bool) {
		t.Helper()
		if got, err := st.ImportNoted(); got != want || (err != nil) != fails {
			t.Errorf("%s: %v, %v", what, got, err)
		}
	}
	look("no note", false, false)
	if err := os.MkdirAll(filepath.Dir(note), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(note, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	look("a note", true, false)
	if err := os.Rename(filepath.Dir(note), filepath.Dir(note)+".away"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Dir(note), nil, 0o600); err != nil { // a file in the folder's place
		t.Fatal(err)
	}
	look("a look that fails", false, true)
}
