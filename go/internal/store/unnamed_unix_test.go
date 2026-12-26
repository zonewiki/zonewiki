//go:build unix

package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A wiki's folder that can't be listed stops the start of a wiki not
// named yet before main/ is made: what it holds at its top isn't known.
func TestUnnamedTopUnlistedIsAnError(t *testing.T) {
	t.Parallel()
	st := initFolderStore(t)
	if err := WriteUnnamedIn(st.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(st.Cfg.Data, 0o700) })
	if err := os.Chmod(st.Cfg.Data, 0o300); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadDir(st.Cfg.Data); err == nil {
		t.Skip("a user who lists any folder (root)")
	}
	if err := st.StartFolder(st.Settings()); err == nil || !strings.Contains(err.Error(), "can't be listed, to see what it holds before main/ is made") {
		t.Errorf("the start: %v, want refused: the folder can't be listed", err)
	}
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "main")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("main/ made (%v)", err)
	}
}
