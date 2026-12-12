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
