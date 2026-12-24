package shared

// The helpers shared's own tests call: a Shared alone (testShared), made
// as content's testContent makes a content, without pages or tasks, and
// content's test helpers its moved tests use, copied with a *Shared.

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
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
		func(old, s *people.Settings) { sh.EndGoneUsersGrants(old, s) })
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
// waits for it: a pack a commit started (waited for up to ten seconds).
func settleShared(sh *Shared) {
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		sh.Packing.Lock()
		running := sh.Packing.Running
		sh.Packing.Unlock()
		if !running || time.Now().After(end) {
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
			withUsers(t, cn, "alice")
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
	storeByHand(t, cn, "main/index.md", plaintest.TextPtr("# Home\n\nWelcome.\n"))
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
	writeSpace(t, cn, "garden", "title = The garden\nmembers = alice:owns, bob:writes\n")
	writeTestPage(t, cn, layouttest.Space("garden", "beds.md"))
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
	withGroups(t, cn, nil, "alice:dev,ops", "carol:dev", "bob:ops,far", "erin", "dana", "vera:dev")
	cn.Settings().Users["dana"].Role = people.RoleAdmin
	cn.Settings().Users["vera"].Role = people.RoleViewer
	writeSpace(t, cn, "owned", "members = alice:owns\n")
	writeSpace(t, cn, "written", "members = alice:writes, carol:owns\n")
	writeSpace(t, cn, "twin", "title = Twin team\nmembers = @dev:owns\n")
	for _, f := range []string{"", "~/alice/home/", "dev/", "ops/", "far/", "owned/",
		"written/", "twin/", "nobody/"} {
		writeTestPage(t, cn, f+"x.md")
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

// putFile writes data at rel in the wiki, its folders made (by hand in
// the store too, where it isn't git: storeMirror).
func putFile(t *testing.T, cn *Shared, rel string, data []byte) {
	t.Helper()
	path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o666); err != nil {
		t.Fatal(err)
	}
	storeMirror(t, cn, rel) // and in the store, where it isn't git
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

// storeByHand: text put at rel (nil: removed) as a hand does it, outside
// Zonewiki: the file written in (or removed from) the wiki's folder on
// git, or landed in the SQLite store's database by hand.
func storeByHand(t testing.TB, cn *Shared, rel string, text *string) {
	t.Helper()
	if storetest.KeptWhole() {
		storeLandByHand(t, cn, "", "", []storage.Write{{Rel: rel, Text: text}})
		return
	}
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if text == nil {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(*text), 0o666); err != nil {
		t.Fatal(err)
	}
}

// storeLand: texts (rel to text; a nil *string removes) landed as user's
// version with message through the wiki's store, whichever keeps it: a
// test's setup of pages as Zonewiki writes them (wikitest.LandTexts), in
// place of files written on disk and committed by path. Returns the
// version's id.
func storeLand[S string | *string](t testing.TB, cn *Shared, user, message string, texts map[string]S) string {
	t.Helper()
	rels := make([]string, 0, len(texts))
	for rel := range texts {
		rels = append(rels, rel)
	}
	slices.Sort(rels)
	writes := make([]storage.Write, 0, len(rels))
	for _, rel := range rels {
		w := storage.Write{Rel: rel}
		switch v := any(texts[rel]).(type) {
		case string:
			w.Text = &v
		case *string:
			w.Text = v
		}
		writes = append(writes, w)
	}
	cn.PageStore() // opens the pages, which a Landing of Writes lands in
	id, err := cn.Land(store.Landing{User: user, Message: message, Writes: writes})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// versionsTestWrite writes rel's text and, with a message, commits it; the
// commit ("" without one).
func versionsTestWrite(t *testing.T, cn *Shared, rel, text, message string) string {
	t.Helper()
	if message != "" {
		return storeLand(t, cn, "", message, map[string]*string{rel: &text})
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
	writeSpace(t, cn, "garden", "title = The garden\nmembers = alice:owns, bob:writes\nlisted = yes\n")
	cn.Settings().ListedSpaces = true
	clock := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	plaintest.Set(t, &cn.Clock, func() time.Time { return clock })
	return cn, &clock
}

// withGroups: users as "name" or "name:group,group", and the groups made of
// groups (group → what it includes), as a settings file would give them;
// each group's folder its people's, as a space's file of @<group>:writes
// makes it (WriteGroupSpaces).
func withGroups(t *testing.T, cn *Shared, includes map[string][]string, users ...string) {
	t.Helper()
	s := cn.Settings()
	s.Users, s.Includes = map[string]*people.User{}, includes
	for _, u := range users {
		name, groups, _ := strings.Cut(u, ":")
		s.Users[name] = &people.User{Name: name}
		if groups != "" {
			s.Users[name].Groups = strings.Split(groups, ",")
		}
	}
	s.JoinGroups()
	if err := cn.WriteGroupSpaces(s); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.Store.StartStores(cn.Settings()); err != nil { // a user's own space, which no space's file makes
		t.Fatal(err)
	}
}

func withUsers(t *testing.T, cn *Shared, names ...string) {
	t.Helper()
	cn.Settings().Users = map[string]*people.User{}
	for _, n := range names {
		cn.Settings().Users[n] = &people.User{Name: n}
	}
	if _, err := cn.Store.StartStores(cn.Settings()); err != nil {
		t.Fatal(err)
	}
}

// writeSpace: the space name's file is text, written past Zonewiki and
// taken up as a running Zonewiki takes it up.
func writeSpace(t *testing.T, cn *Shared, name, text string) {
	t.Helper()
	p := cn.StatePath(people.SpaceFilesDir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	cn.TakeSpacesNow()
}

func writeTestPage(t *testing.T, cn *Shared, rel string) {
	t.Helper()
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("# P\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	storeMirror(t, cn, rel) // and in the store, where it isn't git
}

// writersLand: rel's text landed by user, as a draft or as a version.
func writersLand(t *testing.T, cn *Shared, user, rel, text string, draft bool) {
	t.Helper()
	l := store.Landing{User: user, Message: "Edit " + rel, Draft: draft, Writes: []storage.Write{{Rel: rel, Text: &text}}}
	if _, err := cn.LandWrites(context.Background(), l); err != nil {
		t.Fatal(err)
	}
}

// x4OnSQLite: the SQLite store's opener swapped in for the rest of the
// test (storetest.WrapStores), each store it opens an storetest.FaultStore asking *fault (nil:
// none fails); skipped in a build without the tag sqlitestore, git's
// store's case being the disk's tests (of: which). inner: the store under the double opened last and still open,
// to land on beside the wiki's own landings.
func x4OnSQLite(t *testing.T, of string) (fault *storetest.Fault, inner func() storage.Store) {
	t.Helper()
	fault = new(storetest.Fault)
	inner = storetest.WrapStores(t, writersSQLiteOpen, "the SQLite store's case of "+of+", which is git's", func(s storage.Store) storage.Store {
		return storetest.FaultStore{Store: s, Fault: fault}
	})
	return fault, inner
}

// configContent: a test content with this settings file, Zonewiki started
// on it, and a space's file for each group it names (WriteGroupSpaces).
func configContent(t *testing.T, text string) (*Shared, string) {
	t.Helper()
	cn := testShared(t, nil)
	return cn, configTake(t, cn, text)
}

// membersWiki: a wiki whose users are in groups every way there is: alice
// in two (dev, ops) and, as dev is part of it, in product; bob in design
// and so in product; carol in dev but disabled; dana an admin in none; vera
// a viewer in ops; and the group old, which nobody is in.
func membersWiki(t *testing.T) *Shared {
	t.Helper()
	cn := testShared(t, nil)
	withGroups(t, cn, map[string][]string{"product": {"dev", "design"}, "old": {}}, "alice:dev,ops", "bob:design", "carol:dev", "dana", "vera:ops")
	cn.Settings().Users["dana"].Role = people.RoleAdmin
	cn.Settings().Users["vera"].Role = people.RoleViewer
	cn.Settings().Users["carol"].Disabled = true
	return cn
}

// movesPage: a page "# P" at rel in cn's wiki, put there by hand
// (storeByHand: on disk, or through the SQLite store's own handle).
func movesPage(t *testing.T, cn *Shared, rel string) {
	t.Helper()
	storeByHand(t, cn, rel, plaintest.TextPtr("# P\n"))
}

// storeLandByHand: writes landed in the SQLite store's database through a
// handle of its own, no hook told (wikitest.ByHand's way), as user's
// version with message ("": "By hand"; any name, an upload too, a move by
// From); the version's id ("" for no writes).
func storeLandByHand(t testing.TB, cn *Shared, user, message string, writes []storage.Write) string {
	t.Helper()
	return storeLandByHandAs(t, cn, user, "", message, writes)
}

// storeMirror: the files at rels (paths from the wiki's folder) as the
// test wrote them on disk, taken into the wiki's store as a hand does it:
// nothing more on git, which reads the disk; on the SQLite store each
// landed by hand, the file there now or gone. A hidden one (.zone, .git)
// stays on disk alone.
func storeMirror(t testing.TB, cn *Shared, rels ...string) {
	t.Helper()
	if !storetest.KeptWhole() {
		return
	}
	writes := make([]storage.Write, 0, len(rels))
	for _, rel := range rels {
		if strings.HasPrefix(rel, ".") || strings.Contains(rel, "/.") {
			continue // Zonewiki's and git's own (.zone, .git), on disk on every store
		}
		w := storage.Write{Rel: rel}
		if b, err := os.ReadFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))); err == nil {
			w.Text = plaintest.TextPtr(string(b))
		} else if !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		writes = append(writes, w)
	}
	storeLandByHand(t, cn, "", "", writes)
}

// writersSQLiteOpen: the SQLite store's opener for a test, set in the
// build with the tag sqlitestore alone (writers_sqlite_test.go); nil:
// the tests on it are skipped.
var writersSQLiteOpen func(t testing.TB) func(db string, rules storage.NameRules, sync bool) (storage.Store, error)

// configTake: configContent's settings, text, written into cn and taken;
// the settings file's path.
func configTake(t *testing.T, cn *Shared, text string) string {
	t.Helper()
	path := cn.ConfigPath()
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
	if err := cn.WriteGroupSpaces(s); err != nil {
		t.Fatal(err)
	}
	cn.StartSettings(s)
	if _, err := cn.Store.StartStores(s); err != nil {
		t.Fatal(err)
	}
	return path
}

// storeLandByHandAs: storeLandByHand with the author's address email, as
// a hand committing as "user <email>" gives it.
func storeLandByHandAs(t testing.TB, cn *Shared, user, email, message string, writes []storage.Write) string {
	t.Helper()
	all := func(string) bool { return true }
	s, err := storetest.OpenerInUse().Open(filepath.Join(cn.Cfg.Data, store.DBName), storage.NameRules{Page: all, File: all}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.(io.Closer).Close()
	if len(writes) == 0 {
		return ""
	}
	if message == "" {
		message = "By hand"
	}
	l, err := s.Land(context.Background(), storage.Landing{User: user, Email: email, Message: message, Writes: writes})
	if err != nil {
		t.Fatal(err)
	}
	return string(l.Version)
}
