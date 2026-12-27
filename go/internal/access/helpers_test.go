package access

// The helpers the access layer's own tests call: an access layer alone
// (testAccess), made as the wiki's testWiki makes a wiki, but without one,
// and the wiki's test helpers its moved tests use, copied.

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/testlogtrim"
)

// TestMain: a change of the settings file is read at once (no wait of
// people.ReloadEvery since the last look), for every test, set once
// before any runs, as the wiki's tests do: a test that set it itself
// would race the tests running beside it.
func TestMain(m *testing.M) {
	people.ReloadEvery = 0
	os.Exit(testlogtrim.Run(m))
}

// testAccess gives the test an access layer of its own: a store of a
// fresh folder with these pages (wiki rel → text, as the wiki's testWiki takes them: main/x, dev/x; pages
// under main/secret/ are not for sharing) and the settings testWiki writes (store.NewIn), the access
// layer on it with the task store's two hooks from above doing nothing (no
// pages to catch up with or carry into), and the main space's first list
// written, as testWiki does. Of the store's hooks, a change of the
// settings ends the grants of who is gone (access's part of the wiki's
// settingsTaken); a commit is real, but nothing follows it (no mark of the
// task files: that is the wiki's). When the test ends, a pack it started
// has ended, so that its folder can go.
func testAccess(t testing.TB, pages map[string]string) *Access {
	t.Helper()
	for rel := range pages {
		if _, _, ok := place.StoreOf(rel); !ok {
			t.Fatalf("the test's page %q is in no space's store: name the page's space (main/%s, dev/…, ~/alice/home/…)", rel, rel)
		}
	}
	var ac *Access
	st, err := store.NewIn(t.TempDir(), nil, "noshare = #noshare, main/secret/\n",
		func(store.Commit) {},
		func(old, s *people.Settings) { ac.EndGoneUsersGrants(old, s) }, func() {})
	if err != nil {
		t.Fatal(err)
	}
	ac = NewAccess(st, func([]string) error { return nil }, func([]taskfiles.Moved) ([]storage.Write, []storage.Expect, error) { return nil, nil, nil })
	t.Cleanup(func() { settleAccess(ac) })
	if err := st.StartFolder(st.Settings()); err != nil { // without git: a test's GitOn commits the pages
		t.Fatal(err)
	}
	if err := ac.WriteMainSpace(""); err != nil {
		t.Fatal(err)
	}
	storetest.PagesInStores(t, st, pages)
	if storetest.KeptWhole() {
		texts := map[string]*string{}
		for rel, text := range pages {
			texts[rel+".md"] = &text
		}
		if len(texts) > 0 {
			accessByHandAll(t, ac, texts)
		}
		return ac
	}
	for rel, text := range pages {
		p := filepath.Join(st.Cfg.Data, filepath.FromSlash(rel)+".md")
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	return ac
}

// settleAccess: what the store still has running ended, as Wiki.Settle
// waits for it: a pack in any store (PackingNow; waited for up to ten seconds).
func settleAccess(ac *Access) {
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if !ac.PackingNow() || time.Now().After(end) {
			break
		}
	}
}

// writeTasks writes owner's open tasks as a file edited by hand has them.
func writeTasks(t *testing.T, ac *Access, owner Owner, tasks ...*Task) {
	t.Helper()
	path := ac.TaskFiles.OpenPath(owner)
	if storetest.KeptWhole() { // written apart, then landed by hand in the wiki's own store
		path = filepath.Join(t.TempDir(), "tasks.json")
	}
	if err := taskfiles.Write(path, tasks, false); err != nil {
		t.Fatal(err)
	}
	if storetest.KeptWhole() {
		rel, err := filepath.Rel(ac.Cfg.Data, ac.TaskFiles.OpenPath(owner))
		if err != nil {
			t.Fatal(err)
		}
		text := plaintest.FileText(t, path)
		accessByHand(t, ac, filepath.ToSlash(rel), &text)
	}
}

func withUsers(t *testing.T, ac *Access, names ...string) {
	t.Helper()
	ac.Settings().Users = map[string]*people.User{}
	for _, n := range names {
		ac.Settings().Users[n] = &people.User{Name: n}
	}
	storetest.StartStores(t, ac.Store, ac.Settings()) // each user's personal store
}

// configAccess: a test wiki with this settings file, Zonewiki started on it,
// and a space's file for each group it names (writeGroupSpaces).
func configAccess(t *testing.T, text string) (*Access, string) {
	t.Helper()
	ac := testAccess(t, nil)
	return ac, configAccessTake(t, ac, text)
}

// configAccessTake: configAccess's settings, text, written into ac and
// taken; the settings file's path.
func configAccessTake(t *testing.T, ac *Access, text string) string {
	t.Helper()
	path := ac.ConfigPath()
	if text != "" {
		if err := settingsfile.Write(path, text); err != nil {
			t.Fatal(err)
		}
	}
	f, err := people.ReadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	writeGroupSpaces(t, ac, s)
	ac.StartSettings(s)
	storetest.StartStores(t, ac.Store, s)
	return path
}

// withGroups: users as "name" or "name:group,group", and the groups made of
// groups (group → what it includes), as a settings file would give them;
// each group's folder its people's, as a space's file of @<group>:writes
// makes it (writeGroupSpaces).
func withGroups(t *testing.T, ac *Access, includes map[string][]string, users ...string) {
	t.Helper()
	s := ac.Settings()
	s.Users, s.Includes = map[string]*people.User{}, includes
	for _, u := range users {
		name, groups, _ := strings.Cut(u, ":")
		s.Users[name] = &people.User{Name: name}
		if groups != "" {
			s.Users[name].Groups = strings.Split(groups, ",")
		}
	}
	s.JoinGroups()
	writeGroupSpaces(t, ac, s)
	storetest.StartStores(t, ac.Store, s) // each user's and group's store
}

// writeGroupSpaces: a space's file for each group the settings s name that has
// none: @<group>:writes and the group's owners as its owners, so each group's
// folder is its people's, as when a group was its folder's one member; each
// with its line in .zone/spaces.log, by Zonewiki. A group whose name is no
// space's (main, admins) gets none; an owner called everyone or admins, which
// a member list reads as the word, or who is no user of s, is left out.
// accesstest's WriteGroupSpaces, which imports access: a change is made in both.
func writeGroupSpaces(t *testing.T, ac *Access, s *people.Settings) {
	t.Helper()
	for _, g := range KnownGroups(s) {
		if !place.SpaceName(g) {
			continue
		}
		if _, err := os.Stat(ac.StatePath(people.SpaceFilesDir, g)); !errors.Is(err, os.ErrNotExist) {
			continue
		}
		entries := []people.SpaceEntry{{Who: "@" + g, Role: people.SpaceWrites}}
		for _, o := range s.Owners[g] {
			e, ok := people.ParseSpaceEntry(o + ":owns")
			if ok && !people.UserNameKept(o) && s.Users[o] != nil && !slices.Contains(entries, e) {
				entries = append(entries, e)
			}
		}
		if err := ac.SetSpaceMembers("", g, entries); err != nil {
			t.Fatal(err)
		}
	}
}

func writeTestPage(t *testing.T, ac *Access, rel string) {
	t.Helper()
	if storetest.KeptWhole() { // a page by hand in the wiki's own store
		text := "# P\n"
		accessByHand(t, ac, rel, &text)
		return
	}
	p := filepath.Join(ac.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("# P\n"), 0o666); err != nil {
		t.Fatal(err)
	}
}

func refusedWith(err error, kind refusal.Refusal) bool {
	rf, ok := refusal.RefusalOf(err)
	return ok && rf.Kind == kind
}

// opsAccess: membersWiki (alice in dev and ops, bob in design, carol in dev
// and disabled, dana an admin in no group, vera a viewer in ops) with
// frank, an editor in no group, and the space garden that alice owns and
// bob writes in, with a page.
func opsAccess(t *testing.T) *Access {
	t.Helper()
	ac := membersWiki(t)
	ac.Settings().Users["frank"] = &people.User{Name: "frank"}
	writeSpaceFile(t, ac, "garden", "title = The garden\nmembers = alice:owns, bob:writes\n")
	writeTestPage(t, ac, "garden/beds.md")
	storetest.StartStores(t, ac.Store, ac.Settings()) // garden's store, its page in it
	return ac
}

// clock replaces now for a test.
func clock(t *testing.T, ac *Access, at time.Time) *time.Time {
	t.Helper()
	cur := at
	plaintest.Set(t, &ac.Clock, func() time.Time { return cur })
	return &cur
}

// lockRead: tf's lock taken and every task user sees read for the write that
// follows, as each write does first. A read that fails is not told here: it
// refuses that write.
func lockRead(tf *taskfiles.Store, user string) {
	tf.Lock()
	_, _, _ = tf.ReadForWriteLocked(AsUser(user))
}
