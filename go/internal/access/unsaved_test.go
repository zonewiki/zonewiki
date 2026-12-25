package access

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/taskmodel"
)

// The files of a new task's dialog wait in their uploader's own space,
// until a task has the id; those of an id nobody claimed wait nowhere, and
// none do while the claims can't be read.
func TestANewTasksFilesWaitInTheirUploadersSpace(t *testing.T) {
	t.Parallel()
	const id = "0a1b2c3d-0000-4000-8000-00000000dddd"
	ac := opsAccess(t)
	if owner, ok := ac.UnsavedOwner(id); ok {
		t.Errorf("an id nobody claimed: %v", owner)
	}
	if !ac.ClaimUnsaved(AsUser("alice"), id) {
		t.Fatal("a free id isn't claimed")
	}
	if owner, ok := ac.UnsavedOwner(id); !ok || owner != taskmodel.UserOwner("alice") {
		t.Errorf("alice's: %v, %v", owner, ok)
	}
	ac.DropUnsaved(map[string]bool{id: true})
	if owner, ok := ac.UnsavedOwner(id); ok {
		t.Errorf("once a task has the id: %v", owner)
	}

	ac = opsAccess(t)
	path := ac.StatePath("unsaved-files.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{no claims"), 0o600); err != nil {
		t.Fatal(err)
	}
	if owner, ok := ac.UnsavedOwner(id); ok || owner != (Owner{}) {
		t.Errorf("claims that can't be read: %v, %v", owner, ok)
	}
}
