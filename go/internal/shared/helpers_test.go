package shared

// The helpers shared's own tests call: a Shared alone (testShared), made
// as content's testContent makes a content, without pages or tasks, and
// content's test helpers its moved tests use, copied with a *Shared.

import (
	"os"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// TestMain: a change of the settings file is read at once (no wait of
// people.ReloadEvery since the last look), for every test, set once
// before any runs, as content's tests do.
func TestMain(m *testing.M) {
	people.ReloadEvery = 0
	os.Exit(m.Run())
}

// testShared gives the test a Shared of its own: a store of a fresh folder
// with these pages (slug → text; pages under secret/ are not for sharing)
// and the settings testContent writes, and the main space's first list
// written, as testContent does. There are no tasks: the tasks' catch-up,
// which the task store calls on a write of a task file, fails the test (a
// test that writes task files needs tasks, and is content's). A commit and
// a swap of the settings tell no one; a change of the settings ends the
// grants of users gone, as access's part of the wiki's settingsTaken.
// When the test ends, what it still had running has ended.
func testShared(t testing.TB, pages map[string]string) *Shared {
	t.Helper()
	var sh *Shared
	st, err := store.NewIn(t.TempDir(), pages, "noshare = #noshare, secret/\n",
		func(store.Commit) {},
		func() {},
		func(old, s *people.Settings) { sh.EndGoneUsersGrants(old, s) })
	if err != nil {
		t.Fatal(err)
	}
	sh = New(st, func(paths []string) error {
		t.Errorf("testShared: the tasks' catch-up called for %v: a test of task files needs tasks", paths)
		return nil
	})
	t.Cleanup(func() { settleShared(sh) })
	if err := sh.WriteMainSpace(""); err != nil {
		t.Fatal(err)
	}
	return sh
}

// settleShared: what the store still has running ended, as Wiki.Settle
// waits for it: a pack a commit started (waited for up to ten seconds),
// and a change of the settings waiting for the requests running.
func settleShared(sh *Shared) {
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		sh.Packing.Lock()
		running := sh.Packing.Running
		sh.Packing.Unlock()
		if !running || time.Now().After(end) {
			break
		}
	}
	sh.Draining.Wait()
}
