package tasks

// The helpers tasks' own tests call: tasks alone (testTasks), made as
// content's testContent makes a content, without pages, and content's
// test helpers its moved tests use, copied with a *Tasks.

import (
	"os"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// TestMain: a change of the settings file is read at once (no wait of
// people.ReloadEvery since the last look), for every test, set once
// before any runs, as content's tests do.
func TestMain(m *testing.M) {
	people.ReloadEvery = 0
	os.Exit(m.Run())
}

// testTasks gives the test tasks of their own: a store of a fresh folder
// with these pages (slug → text; pages under secret/ are not for sharing)
// and the settings testContent writes, and the main space's first list
// written, as testContent does. The tasks' catch-up is bound as
// content.New binds it; of the store's hooks, a commit marks the task
// files (NoteTaskCommit) and a change of the settings ends the grants of
// users gone; a task written tells no one. There are no pages. When the
// test ends, what it still had running has ended, as Wiki.Settle waits
// for it.
func testTasks(t testing.TB, pages map[string]string) *Tasks {
	t.Helper()
	var tk *Tasks
	st, err := store.NewIn(t.TempDir(), pages, "noshare = #noshare, secret/\n",
		func(c store.Commit) {
			if c.Sha != "" {
				tk.NoteTaskCommit(c.Changed, c.Sha)
			}
		},
		func() {},
		func(old, s *people.Settings) { tk.EndGoneUsersGrants(old, s) })
	if err != nil {
		t.Fatal(err)
	}
	sh := shared.New(st, func(paths []string) error { return tk.CatchUpTasks(paths) })
	tk = New(sh, Hooks{TaskWritten: func(TaskWrite) {}})
	t.Cleanup(func() { settleTasks(tk) })
	if err := tk.WriteMainSpace(""); err != nil {
		t.Fatal(err)
	}
	return tk
}

// settleTasks: what the tasks still have running ended, as Wiki.Settle
// waits for it: a pack a commit started (waited for up to ten seconds), a
// change of the settings waiting for the requests running, and the mark
// that follows a commit of task files not written (EndTasksMark).
func settleTasks(tk *Tasks) {
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		tk.Packing.Lock()
		running := tk.Packing.Running
		tk.Packing.Unlock()
		if !running || time.Now().After(end) {
			break
		}
	}
	tk.Draining.Wait()
	tk.EndTasksMark()
}
