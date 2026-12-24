package wiki

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/taskmodel"
)

// A start looks at the claims of new tasks' ids an earlier run left
// (KeepUnsaved): one whose id a task has by then ends, another is known to
// be free, so its dialog's task gets it.
func TestAStartLooksAtTheClaimsLeft(t *testing.T) {
	wk := mineSeedStartWiki(t)
	const had, free = "0a1b2c3d-0000-4000-8000-0000000000c1", "0a1b2c3d-0000-4000-8000-0000000000c2"
	at := wk.Access.Now().Format("2006-01-02T15:04")
	for path, text := range map[string]string{
		wk.Store.StatePath("unsaved-files.json"):             `{"` + had + `": {"by": "alice", "at": "` + at + `"}, "` + free + `": {"by": "alice", "at": "` + at + `"}}`,
		wk.Tasks.TaskFiles.OpenPath(taskmodel.SharedOwner()): `[{"id": "` + had + `", "title": "Water", "created_at": "2026-01-01T00:00:00Z"}]`,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mineSeedStart(t, wk)
	if by, err := wk.Access.UnsavedBy(had); by != "" || err != nil {
		t.Errorf("the id a task has is still claimed by %q, %v", by, err)
	}
	if !wk.Access.OwnUnsaved(access.AsUser("alice"), free) {
		t.Error("the id no task has isn't alice's to use after the start")
	}
}
