package modetest

import (
	"os"
	"testing"
)

// FolderModeHolds answers by trying, the same twice, and leaves no folder
// it can't remove: a process that isn't root never lists a folder of mode
// 000, so for it the answer is true.
func TestFolderModeHoldsAnswersByTrying(t *testing.T) {
	first := FolderModeHolds(t)
	if FolderModeHolds(t) != first {
		t.Error("two answers")
	}
	if os.Geteuid() != 0 && !first {
		t.Error("a process that isn't root listed a folder of mode 000")
	}
}

// Unreadable locks a file until its test ends and gives its mode back.
func TestUnreadableGivesTheModeBack(t *testing.T) {
	path := t.TempDir() + "/f"
	if err := os.WriteFile(path, []byte("x"), 0o640); err != nil {
		t.Fatal(err)
	}
	t.Run("locked", func(t *testing.T) {
		Unreadable(t, path)
		if _, err := os.ReadFile(path); err == nil {
			t.Error("read past mode 000")
		}
	})
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o640 {
		t.Errorf("the mode after: %v, %v", st, err)
	}
}
