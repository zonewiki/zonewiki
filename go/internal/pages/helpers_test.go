package pages

// The helpers pages' own tests call: a Pages alone (testPages), made as
// content's testContent makes a content, without tasks, and content's
// test helpers its moved tests use, copied with a *Pages.

import (
	"os"
	"testing"
	"time"
	"zonewiki/internal/embeds"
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

// testPages gives the test pages of their own: a store of a fresh folder
// with these pages (slug → text; pages under secret/ are not for sharing)
// and the settings testContent writes, and the main space's first list
// written, as testContent does. There are no tasks: the pages know no
// kind of embed (embeds.Of() with none, on purpose: a page's task lists
// are content's to test, with tasks), and the tasks' catch-up, which the
// task store calls on a write of a task file, fails the test (a scenario
// with task files' text uncommitted needs tasks, and is content's). A
// commit tells no one; a swap of the settings drops the pages' caches
// and a change of them ends the grants of users gone, as the wiki's
// hooks do. When the test ends, what it still had running has ended.
func testPages(t testing.TB, pages map[string]string) *Pages {
	t.Helper()
	var pg *Pages
	st, err := store.NewIn(t.TempDir(), pages, "noshare = #noshare, secret/\n",
		func(store.Commit) {},
		func() { pg.ForgetSettingsCaches() },
		func(old, s *people.Settings) { pg.EndGoneUsersGrants(old, s) })
	if err != nil {
		t.Fatal(err)
	}
	sh := shared.New(st, func(paths []string) error {
		t.Errorf("testPages: the tasks' catch-up called for %v: a test of task files needs tasks", paths)
		return nil
	})
	pg = New(sh, embeds.Of())
	t.Cleanup(func() { settlePages(pg) })
	if err := pg.WriteMainSpace(""); err != nil {
		t.Fatal(err)
	}
	return pg
}

// settlePages: what the store still has running ended, as Wiki.Settle
// waits for it: a pack a commit started (waited for up to ten seconds),
// and a change of the settings waiting for the requests running.
func settlePages(pg *Pages) {
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		pg.Packing.Lock()
		running := pg.Packing.Running
		pg.Packing.Unlock()
		if !running || time.Now().After(end) {
			break
		}
	}
	pg.Draining.Wait()
}
