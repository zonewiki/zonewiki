package access

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/taskmodel"
)

// An id whose task is in a file that can't be read may be a task's: a
// dialog's upload claims no folder under it (ClaimUnsaved), as it claims
// one under an id no task has.
func TestAClaimIsRefusedWhileATaskFileCantBeRead(t *testing.T) {
	t.Parallel()
	ac := opsAccess(t)
	alice := AsUser("alice")
	const held, free = "0a1b2c3d-0000-4000-8000-00000000aaaa", "0a1b2c3d-0000-4000-8000-00000000bbbb"
	path := ac.TaskFiles.OpenPath(taskmodel.SpaceOwner("garden"))
	putTestFile(t, ac, strictFindRel(t, ac, path), `[{"id":"`+held+`","title":"Water","created_at":"2026-01-01T00:00:00Z"}]`)
	modetest.Unreadable(t, path)
	if ac.ClaimUnsaved(alice, held) {
		t.Error("an id claimed while the file of its task can't be read")
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if !ac.ClaimUnsaved(alice, free) {
		t.Error("a free id isn't claimed once the file is read")
	}
	if ac.ClaimUnsaved(alice, held) {
		t.Error("a task's id claimed")
	}
}

// strictFindRel: path relative to ac's data folder.
func strictFindRel(t *testing.T, ac *Access, path string) string {
	t.Helper()
	rel, err := filepath.Rel(ac.Cfg.Data, path)
	if err != nil {
		t.Fatal(err)
	}
	return rel
}

// A space's registry that can't be looked at (its folder can't be
// searched) makes no word the names read before stand for: they were read
// while it wasn't there, and a list may be in it now, so the names aren't
// known (ok false), not the old ones.
func TestTheSpacesListNamesArentKeptPastARegistryThatCantBeLookedAt(t *testing.T) {
	t.Parallel()
	ac := opsAccess(t)
	if _, ok := ac.spaceListNames(); !ok {
		t.Fatal("the names aren't read")
	}
	reg := ac.TaskFiles.ListsPath(taskmodel.SpaceOwner("garden"))
	putTestFile(t, ac, strictFindRel(t, ac, reg), `{"lists":[{"name":"beds"}]}`)
	modetest.Unreadable(t, filepath.Dir(reg))
	if names, ok := ac.spaceListNames(); ok {
		t.Errorf("the names kept from before: %v", names)
	}
}
