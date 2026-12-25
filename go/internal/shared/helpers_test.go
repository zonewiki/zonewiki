package shared

// The helpers shared's own tests call: a Shared alone (testShared), made
// as content's testContent makes a content, without pages or tasks, and
// what its tests share on it; what sets up any layer's wiki is accesstest's.

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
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
// test that writes task files needs tasks, and is content's). A commit
// tells no one; a change of the settings ends the
// grants of users gone, as access's part of the wiki's settingsTaken.
// When the test ends, what it still had running has ended.
func testShared(t testing.TB, pages map[string]string) *Shared {
	t.Helper()
	for rel := range pages {
		if _, _, ok := place.StoreOf(rel); !ok {
			t.Fatalf("the test's page %q is in no space's store: name the page's space (main/%s, dev/…, ~/alice/home/…)", rel, rel)
		}
	}
	var sh *Shared
	st, err := store.NewIn(t.TempDir(), nil, "noshare = #noshare, main/secret/\n",
		func(store.Commit) {},
		func(old, s *people.Settings) { sh.EndGoneUsersGrants(old, s) }, func() {})
	if err != nil {
		t.Fatal(err)
	}
	sh = New(st, func(paths []string) error {
		t.Errorf("testShared: the tasks' catch-up called for %v: a test of task files needs tasks", paths)
		return nil
	})
	t.Cleanup(func() { settleShared(sh) })
	if err := st.StartFolder(st.Settings()); err != nil {
		t.Fatal(err)
	}
	if err := sh.WriteMainSpace(""); err != nil {
		t.Fatal(err)
	}
	storetest.PagesInStores(t, st, pages)
	for rel, text := range pages {
		p := filepath.Join(st.Cfg.Data, filepath.FromSlash(rel)+".md")
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	return sh
}

// settleShared: what the store still has running ended, as Wiki.Settle
// waits for it: a pack in any store (PackingNow; waited for up to ten seconds).
func settleShared(sh *Shared) {
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if !sh.PackingNow() || time.Now().After(end) {
			break
		}
	}
}

// brokenWatchFile writes user's watch file with text that doesn't read.
func brokenWatchFile(t *testing.T, cn *Shared, user string) string {
	t.Helper()
	path := filepath.Join(cn.WatchDir(), user+".json")
	if err := os.MkdirAll(cn.WatchDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// foldersOnStores: run on a content kept in git's store and, under the
// tag sqlitestore, in the SQLite store (storetest.OpenerInUse() with
// writersSQLiteOpen, put back after),
// alice its user. Not parallel: storetest.OpenerInUse() is the process's.
func foldersOnStores(t *testing.T, run func(t *testing.T, cn *Shared)) {
	for _, name := range []string{"git", "sqlite"} {
		t.Run(name, func(t *testing.T) {
			if name == "sqlite" {
				if writersSQLiteOpen == nil {
					t.Skip("the SQLite store is in the build with the tag sqlitestore alone")
				}
				before := storetest.OpenerInUse()
				storetest.UseStore(&store.Opener{Caps: storage.Caps{History: true}, Open: writersSQLiteOpen(t)})
				t.Cleanup(func() { storetest.UseStore(before) })
			}
			cn := testShared(t, map[string]string{"main/index": "# Home\n"})
			accesstest.Users(t, cn.Access, "alice")
			cn.PageStore() // opened before the first look
			run(t, cn)
		})
	}
}

func headSHA(t *testing.T, cn *Shared) string {
	t.Helper()
	return storetest.HeadSHA(t, cn.Store, "main")
}

// importOpContent: a content with git and users: alice in the group dev,
// bob, and vera a viewer; its home page committed.
func importOpContent(t *testing.T) *Shared {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	cn, _ := configContent(t, user("alice", "groups = dev\n")+user("bob", "")+user("vera", "role = viewer\n"))
	accesstest.ByHand(t, cn.Access, "main/index.md", plaintest.TextPtr("# Home\n\nWelcome.\n"))
	storetest.GitOn(t, cn.Store)
	return cn
}

// listsContentOpsWiki: membersWiki (alice in dev and ops, bob in design, carol in dev
// and disabled, dana an admin in no group, vera a viewer in ops) with
// frank, an editor in no group, and the space garden that alice owns and
// bob writes in, with a page.
func listsContentOpsWiki(t *testing.T) *Shared {
	t.Helper()
	cn := membersWiki(t)
	cn.Settings().Users["frank"] = &people.User{Name: "frank"}
	accesstest.WriteSpace(t, cn.Access, "garden", "title = The garden\nmembers = alice:owns, bob:writes\n")
	accesstest.WritePage(t, cn.Access, layouttest.Space("garden", "beds.md"))
	return cn
}

// moveWiki: alice in dev and ops, carol in dev, bob in ops and far, erin
// in none, dana an admin in none, vera a viewer in dev; the spaces dev
// (@dev), ops (@ops: overlapping dev), far (@far: disjoint from dev),
// owned (alice:owns, no one else), written (alice:writes, carol:owns),
// twin (@dev again, titled "Twin team"); spaces/nobody has no file. A page
// x in each, and one in alice's personal space and in the main space.
func moveWiki(t *testing.T) *Shared {
	t.Helper()
	cn := testShared(t, nil)
	accesstest.Groups(t, cn.Access, nil, "alice:dev,ops", "carol:dev", "bob:ops,far", "erin", "dana", "vera:dev")
	cn.Settings().Users["dana"].Role = people.RoleAdmin
	cn.Settings().Users["vera"].Role = people.RoleViewer
	accesstest.WriteSpace(t, cn.Access, "owned", "members = alice:owns\n")
	accesstest.WriteSpace(t, cn.Access, "written", "members = alice:writes, carol:owns\n")
	accesstest.WriteSpace(t, cn.Access, "twin", "title = Twin team\nmembers = @dev:owns\n")
	for _, f := range []string{"", "~/alice/home/", "dev/", "ops/", "far/", "owned/",
		"written/", "twin/", "nobody/"} {
		accesstest.WritePage(t, cn.Access, f+"x.md")
	}
	return cn
}

// movesWiki: moveWiki, its pages x put by hand in the wiki's store too
// where that isn't the files on disk (the SQLite store).
func movesWiki(t *testing.T) *Shared {
	t.Helper()
	cn := moveWiki(t)
	if storetest.KeptWhole() {
		for _, f := range []string{"", "~/alice/home/", "dev/", "ops/", "far/", "owned/",
			"written/", "twin/", "nobody/"} {
			movesPage(t, cn, f+"x.md")
		}
	}
	return cn
}

// pageThereSocket puts a socket at rel, a page's name on something that is
// no file: a listing of the pages skips it (storage.Skipped).
func pageThereSocket(t *testing.T, cn *Shared, rel string) {
	t.Helper()
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	l.SetUnlinkOnClose(false)
	l.Close()
}

// spacesWiki: membersWiki (alice in dev and ops, so in product; bob in
// design, so in product; carol in dev, disabled; dana an admin in no
// group; vera a viewer in ops), with erin, who waits for approval and is in
// dev, and frank, an editor in no group; each group's space as the
// fixtures write it (@<group>:writes).
func spacesWiki(t *testing.T) *Shared {
	t.Helper()
	cn := membersWiki(t)
	s := cn.Settings()
	s.Users["erin"] = &people.User{Name: "erin", Groups: []string{"dev"}, Disabled: true, Pending: true}
	s.Users["frank"] = &people.User{Name: "frank"}
	s.JoinGroups()
	return cn
}

// versionsTestWrite writes rel's text and, with a message, commits it; the
// commit ("" without one).
func versionsTestWrite(t *testing.T, cn *Shared, rel, text, message string) string {
	t.Helper()
	if message != "" {
		return accesstest.Land(t, cn.Access, "", message, map[string]*string{rel: &text})
	}
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	return ""
}

// watchFileContent: listsContentOpsWiki with garden listed (the wiki's
// askWiki, spaceask_test.go), its clock set; the clock, to move.
func watchFileContent(t *testing.T) (*Shared, *time.Time) {
	t.Helper()
	cn := listsContentOpsWiki(t)
	accesstest.WriteSpace(t, cn.Access, "garden", "title = The garden\nmembers = alice:owns, bob:writes\nlisted = yes\n")
	cn.Settings().ListedSpaces = true
	clock := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	plaintest.Set(t, &cn.Clock, func() time.Time { return clock })
	return cn, &clock
}

// configContent: a test content with this settings file, Zonewiki started
// on it, and a space's file for each group it names (WriteGroupSpaces).
func configContent(t *testing.T, text string) (*Shared, string) {
	t.Helper()
	cn := testShared(t, nil)
	return cn, accesstest.TakeConfig(t, cn.Access, text)
}

// membersWiki: a wiki whose users are in groups every way there is: alice
// in two (dev, ops) and, as dev is part of it, in product; bob in design
// and so in product; carol in dev but disabled; dana an admin in none; vera
// a viewer in ops; and the group old, which nobody is in.
func membersWiki(t *testing.T) *Shared {
	t.Helper()
	cn := testShared(t, nil)
	accesstest.Groups(t, cn.Access, map[string][]string{"product": {"dev", "design"}, "old": {}}, "alice:dev,ops", "bob:design", "carol:dev", "dana", "vera:ops")
	cn.Settings().Users["dana"].Role = people.RoleAdmin
	cn.Settings().Users["vera"].Role = people.RoleViewer
	cn.Settings().Users["carol"].Disabled = true
	return cn
}

// movesPage: a page "# P" at rel in cn's wiki, put there by hand
// (accesstest.ByHand: on disk, or through the SQLite store's own handle).
func movesPage(t *testing.T, cn *Shared, rel string) {
	t.Helper()
	accesstest.ByHand(t, cn.Access, rel, plaintest.TextPtr("# P\n"))
}

// writersSQLiteOpen: the SQLite store's opener for a test, set in the
// build with the tag sqlitestore alone (writers_sqlite_test.go); nil:
// the tests on it are skipped.
var writersSQLiteOpen func(t testing.TB) func(db string, rules storage.NameRules, sync bool) (storage.Store, error)

// lockRead: tf's lock taken and every task user sees read for the write that
// follows, as each write does first. A read that fails is not told here: it
// refuses that write.
func lockRead(tf *taskfiles.Store, user string) {
	tf.Lock()
	_, _, _ = tf.ReadForWriteLocked(access.AsUser(user))
}
