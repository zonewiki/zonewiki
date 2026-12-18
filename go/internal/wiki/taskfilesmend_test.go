package wiki

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/taskfiles"
)

// taskPastTasks writes a tasks file at rel in wk holding the task id.
func taskPastTasks(t *testing.T, wk *Wiki, rel, id string) {
	t.Helper()
	p := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := taskfiles.Write(p, []*access.Task{{ID: id, Title: "Task " + id, CreatedAt: "2026-01-02T10:00:00"}}, false); err != nil {
		t.Fatal(err)
	}
}
