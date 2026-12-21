package wiki

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/store"
)

// viewBackWait: what ch gives within a while, or the test fails on what.
func viewBackWait[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(10 * time.Second):
		t.Fatalf("%s: still waiting after 10s", what)
		panic("unreached")
	}
}

// A commit's hook (Committed, under CommitMu) runs while a task write
// holds the task files' view, and doesn't wait for it: were it to read a
// task (a CanSee that reaches TaskFiles.Find), a write that commits with
// the view held would wait for itself. Every task write gives the view
// back before its commit, and this keeps the hook from needing that.
func TestACommitsHookDoesNotWaitForTheTaskView(t *testing.T) {
	t.Parallel()
	wk := gitOpsWiki(t)
	putTestFile(t, wk, "main/notes.md", "# Notes\n\n@bob, a look?\n")
	wk.Access.TaskFiles.Lock()
	defer wk.Access.TaskFiles.Unlock()
	wk.Access.TaskFiles.Hold()
	done := make(chan error, 1)
	go func() {
		_, err := wk.Store.Land(store.Landing{User: "alice", Message: "Save", Paths: []string{filepath.Join(wk.Store.Cfg.Data, "main", "notes.md")}})
		done <- err
	}()
	if err := viewBackWait(t, done, "a page's commit while the view is held"); err != nil {
		t.Fatal(err)
	}
	if w := wk.Shared.WatchesOf("bob"); len(w.Mentions) != 1 {
		t.Errorf("bob wasn't told (the hook didn't reach CanSee): %+v", w.Mentions)
	}
}

// putTestFile writes text to rel in wk's data, for a test.
func putTestFile(t *testing.T, wk *Wiki, rel, text string) {
	t.Helper()
	path := filepath.Join(wk.Store.Cfg.Data, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}
