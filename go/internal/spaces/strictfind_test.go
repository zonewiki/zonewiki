package spaces

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/taskmodel"
)

// A task file or a list registry that can't be read may name a removed
// user (a task's assignee, a list's owner): a sign-up doesn't take the
// name then, as it doesn't where one names them.
func TestASignupNameIsTakenWhileATaskFileCantBeRead(t *testing.T) {
	spacesOnDiskOnly(t, "a file or folder whose mode keeps it from being read")
	for _, c := range []struct{ name, file, text string }{
		{"task file", "tasks.json", `[{"id":"t1","title":"Water","assignee":"carol","created_at":"2026-01-01T00:00:00Z"}]`},
		{"registry", "lists.json", `{"lists":[]}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			wk := testSpaces(t, nil)
			path := filepath.Join(wk.TaskFiles.Dir(taskmodel.SharedOwner()), c.file)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(c.text), 0o644); err != nil {
				t.Fatal(err)
			}
			modetest.Unreadable(t, path)
			if !wk.userNameHasHistory("carol") {
				t.Error("carol is free to a stranger while the file can't be read")
			}
			if err := os.Chmod(path, 0o644); err != nil {
				t.Fatal(err)
			}
			if named := wk.userNameHasHistory("carol"); named != (c.name == "task file") {
				t.Errorf("read: named %v", named)
			}
		})
	}
}
