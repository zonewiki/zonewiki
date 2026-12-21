package shared

// The helpers shared's own tests call: a Shared alone (testShared), made
// as content's testContent makes a content, without pages or tasks, and
// content's test helpers its moved tests use, copied with a *Shared.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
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
// test that writes task files needs tasks, and is content's). A commit and
// a swap of the settings tell no one; a change of the settings ends the
// grants of users gone, as access's part of the wiki's settingsTaken.
// When the test ends, what it still had running has ended.
func testShared(t testing.TB, pages map[string]string) *Shared {
	t.Helper()
	for rel := range pages {
		if _, _, ok := place.StoreOf(place.SpaceStores, rel); !ok {
			t.Fatalf("the test's page %q is in no space's store: name the page's space (main/%s, dev/…, ~/alice/home/…)", rel, rel)
		}
	}
	var sh *Shared
	st, err := store.NewIn(t.TempDir(), nil, "noshare = #noshare, main/secret/\n",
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

func answersOf(cn *Shared, p place.Place, user access.Asker, dir string) placeAnswers {
	a := placeAnswers{personal: p.Personal(), forMembers: p.ForMembers(), author: p.Author(), listsOwner: p.ListsOwner(),
		from: access.NewFrom(p), home: place.SpaceStores.Home(p), indexName: p.IndexName(), who: cn.PlaceWho(p).String(), opens: cn.WhoOpens(p),
		name: access.PlaceName(p), icon: access.PlaceIcon(p), label: cn.FolderLabel(p, dir), homeText: access.HomeText(p),
		uploadRel: pagefiles.UploadRel(place.SpaceStores, p, "a b.png"), uploadURL: pagefiles.UploadURL(p, "a b.png")}
	if folder, ok := place.SpaceStores.Uploads(p); ok {
		a.uploads = folder
	}
	a.mark[0], a.mark[1] = cn.PlaceMark(p)
	a.private, a.group, _ = access.MarkedAs(p)
	a.linkClass, a.linkTitle = access.LinkMark(p)
	if c, ok := cn.PlaceCrumb(p, user); ok {
		a.crumb = c
	}
	if d := cn.UploadDir(p); d != "" {
		rel, _ := filepath.Rel(cn.Cfg.Data, d)
		a.uploadDir = filepath.ToSlash(rel)
	}
	return a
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

// failingGit: from here to the test's end git exits 1, saying nothing on
// its standard output, when one of its arguments is sub, and is itself
// otherwise ("": it always fails). It changes PATH: no t.Parallel().
func failingGit(t *testing.T, sub string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nfor a in \"$@\"; do [ -z '" + sub + "' ] || [ \"$a\" = '" + sub + "' ] && { echo 'fatal: failing on purpose' >&2; exit 1; }; done\n" +
		"[ -z '" + sub + "' ] && exit 1\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// foldersOnStores: run on a content kept in git's store and, under the
// tag sqlitestore, in the SQLite store (store.OpenerInUse() with
// writersSQLiteOpen, put back after),
// alice its user. Not parallel: store.OpenerInUse() is the process's.
func foldersOnStores(t *testing.T, run func(t *testing.T, cn *Shared)) {
	for _, name := range []string{"git", "sqlite"} {
		t.Run(name, func(t *testing.T) {
			if name == "sqlite" {
				if writersSQLiteOpen == nil {
					t.Skip("the SQLite store is in the build with the tag sqlitestore alone")
				}
				before := store.OpenerInUse()
				store.UseStore(&store.Opener{Caps: storage.Caps{History: true}, Open: writersSQLiteOpen(t)})
				t.Cleanup(func() { store.UseStore(before) })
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
	storeByHand(t, cn, "main/index.md", storeText("# Home\n\nWelcome.\n"))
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
	if store.OpenerInUse() != nil {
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

// placeAnswers: what a place answers, each question of place in place.go,
// membership.go and access.go
// that code outside the access code asks, every function of placewords.go
// that takes a place (PageSeenBy and PageMark, which take a slug, are
// TestWhoSeesAPageInWords'), and the uploads' paths, for one asker where
// the answer is theirs (PlaceCrumb).
type placeAnswers struct {
	personal, forMembers   bool
	author                 string
	listsOwner             access.Owner
	from                   string // access.NewFrom
	home                   string
	uploads                string // "": it keeps none
	indexName              string
	who, opens, name, icon string
	mark                   [2]string
	private                bool // access.MarkedAs
	group                  string
	linkClass, linkTitle   string
	label                  string       // FolderLabel of the folder dir
	crumb                  access.Crumb // PlaceCrumb's; Label "": none
	homeText               string
	uploadRel, uploadURL   string
	uploadDir              string // relative to the wiki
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

// stderrOf: what f writes on standard error, Zonewiki's log among it.
// It swaps os.Stderr, the process's: never from a test that runs in parallel,
// or the log of another test races with the swap.
func stderrOf(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stderr
	os.Stderr = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	f()
	os.Stderr = was
	w.Close()
	return <-done
}

// storeByHand: text put at rel (nil: removed) as a hand does it, outside
// Zonewiki: the file written in (or removed from) the wiki's folder on
// git, or landed in the SQLite store's database by hand.
func storeByHand(t testing.TB, cn *Shared, rel string, text *string) {
	t.Helper()
	if store.OpenerInUse() != nil {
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

// storeOnDiskOnly: the test skipped on a store other than git's, since
// what it looks at only a disk or git has (wikitest.OnDiskOnly).
func storeOnDiskOnly(t testing.TB, why string) {
	t.Helper()
	if store.OpenerInUse() != nil {
		t.Skip("only a wiki kept as files on disk has it: " + why)
	}
}

// storeText: the address of a copy of s, a text for storeLand.
func storeText(s string) *string { return &s }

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
	set(t, &cn.Clock, func() time.Time { return clock })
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
// taken up as a running Zonewiki takes it up between requests.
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

// x4Failing: a fault failing each op of ops whatever its arg.
func x4Failing(ops ...string) x4Fault {
	return func(op, _ string) error {
		if slices.Contains(ops, op) {
			return errX4Unreadable
		}
		return nil
	}
}

// x4OnSQLite: the SQLite store's opener swapped in for the rest of the
// test (x4WrapStores), each store it opens an x4Store asking *fault (nil:
// none fails); skipped in a build without the tag sqlitestore, git's
// store's case being the disk's tests (of: which). inner: the store under the double opened last and still open,
// to land on beside the wiki's own landings.
func x4OnSQLite(t *testing.T, of string) (fault *x4Fault, inner func() storage.Store) {
	t.Helper()
	fault = new(x4Fault)
	inner = x4WrapStores(t, "the SQLite store's case of "+of+", which is git's", func(s storage.Store) storage.Store {
		return x4Store{Store: s, fault: fault}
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

// errX4Unreadable: what the double fails with.
var errX4Unreadable = errors.New("the store can't read it (a test's double)")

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
	storeByHand(t, cn, rel, storeText("# P\n"))
}

// set changes a variable for one test.
func set[T any](t *testing.T, v *T, to T) {
	old := *v
	*v = to
	t.Cleanup(func() { *v = old })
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
	if store.OpenerInUse() == nil {
		return
	}
	writes := make([]storage.Write, 0, len(rels))
	for _, rel := range rels {
		if strings.HasPrefix(rel, ".") || strings.Contains(rel, "/.") {
			continue // Zonewiki's and git's own (.zone, .git), on disk on every store
		}
		w := storage.Write{Rel: rel}
		if b, err := os.ReadFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))); err == nil {
			w.Text = storeText(string(b))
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

// x4Fault: the double's answer to op on arg, in place of the store's: an
// error fails it, nil lets the store answer (the fault may act first, as
// a writer landing meanwhile). op: "Files.Stat", "Files.Open" (arg: the
// rel), "Files.List" (arg: the folder), "Files.Entries" (arg: each of
// the scope's prefixes, the walk failing; then each entry's rel, a failed
// one skipped as an entry the store can't read, storage.Skipped.Files),
// "Unversioned" (arg: the ask's Rel), "At" (TextAt, OpenAt, CopyAt,
// SizeAt, SameAt; arg: "version:rel"), "Log" (arg: the ask's Rel),
// "Change" (arg: the version), "Changes", "Head", "Diff" (arg: the ask's
// FromRel), "Land" (arg: the landing's message).
type x4Fault func(op, arg string) error

// x4Store: a store whose answers *fault may fail.
type x4Store struct {
	storage.Store
	fault *x4Fault
}

func (s x4Store) Files() storage.Files { return x4Files{Files: s.Store.Files(), fault: s.fault} }

func (s x4Store) Unversioned(ctx context.Context, ask storage.UnversionedAsk) ([]storage.Unversioned, error) {
	if err := x4Ask(s.fault, "Unversioned", ask.Rel); err != nil {
		return nil, err
	}
	return s.Store.Unversioned(ctx, ask)
}

func (s x4Store) TextAt(ctx context.Context, v storage.Version, rel string) (string, error) {
	if err := x4Ask(s.fault, "At", x4At(v, rel)); err != nil {
		return "", err
	}
	return s.Store.TextAt(ctx, v, rel)
}

func (s x4Store) OpenAt(ctx context.Context, v storage.Version, rel string) (io.ReadCloser, error) {
	if err := x4Ask(s.fault, "At", x4At(v, rel)); err != nil {
		return nil, err
	}
	return s.Store.OpenAt(ctx, v, rel)
}

func (s x4Store) CopyAt(ctx context.Context, v storage.Version, rel string, w io.Writer) error {
	if err := x4Ask(s.fault, "At", x4At(v, rel)); err != nil {
		return err
	}
	return s.Store.CopyAt(ctx, v, rel, w)
}

func (s x4Store) SizeAt(ctx context.Context, v storage.Version, rel string) (int64, error) {
	if err := x4Ask(s.fault, "At", x4At(v, rel)); err != nil {
		return 0, err
	}
	return s.Store.SizeAt(ctx, v, rel)
}

func (s x4Store) SameAt(ctx context.Context, v storage.Version, rel string) (bool, error) {
	if err := x4Ask(s.fault, "At", x4At(v, rel)); err != nil {
		return false, err
	}
	return s.Store.SameAt(ctx, v, rel)
}

func (s x4Store) Log(ctx context.Context, ask storage.LogAsk, see func(storage.Change) bool) error {
	if err := x4Ask(s.fault, "Log", ask.Rel); err != nil {
		return err
	}
	return s.Store.Log(ctx, ask, see)
}

func (s x4Store) Change(ctx context.Context, v storage.Version) (storage.Change, error) {
	if err := x4Ask(s.fault, "Change", string(v)); err != nil {
		return storage.Change{}, err
	}
	return s.Store.Change(ctx, v)
}

func (s x4Store) Changes(ctx context.Context, ids []storage.Version, ask storage.ChangesAsk, see func(storage.Change) bool) error {
	if err := x4Ask(s.fault, "Changes", ""); err != nil {
		return err
	}
	return s.Store.Changes(ctx, ids, ask, see)
}

func (s x4Store) Head(ctx context.Context) (storage.Version, error) {
	if err := x4Ask(s.fault, "Head", ""); err != nil {
		return "", err
	}
	return s.Store.Head(ctx)
}

func (s x4Store) Diff(ctx context.Context, ask storage.DiffAsk) (string, error) {
	if err := x4Ask(s.fault, "Diff", ask.FromRel); err != nil {
		return "", err
	}
	return s.Store.Diff(ctx, ask)
}

func (s x4Store) Land(ctx context.Context, l storage.Landing) (storage.Landed, error) {
	if err := x4Ask(s.fault, "Land", l.Message); err != nil {
		return storage.Landed{}, err
	}
	return s.Store.Land(ctx, l)
}

// x4WrapStores: the SQLite store's opener (writersSQLiteOpen, set under
// the tag sqlitestore) in store.OpenerInUse() for the rest of the test,
// each store it opens handed out as wrap makes it (a test's double around
// it), closed by the wiki or, when the test ends, by the opener; skipped
// with skip where writersSQLiteOpen is nil (a build without the tag). Not
// parallel: store.OpenerInUse() is the process's, put back after. The one
// swap of the store's opener for a double in shared's tests (x4OnSQLite,
// writersOnSQLiteAs). inner: the store under the double opened last and
// still open.
func x4WrapStores(t *testing.T, skip string, wrap func(storage.Store) storage.Store) (inner func() storage.Store) {
	t.Helper()
	if writersSQLiteOpen == nil {
		t.Skip(skip)
	}
	before, sqliteOpen := store.OpenerInUse(), writersSQLiteOpen(t)
	var mu sync.Mutex
	var open []storage.Store
	closed := func(s storage.Store) {
		mu.Lock()
		defer mu.Unlock()
		open = slices.DeleteFunc(open, func(o storage.Store) bool { return o == s })
	}
	o := store.Opener{Caps: storage.Caps{History: true}}
	o.Open = func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
		s, err := sqliteOpen(db, rules, sync)
		if err != nil {
			return nil, err
		}
		mu.Lock()
		defer mu.Unlock()
		open = append(open, s)
		return x4Closing{Store: wrap(s), close: func() error {
			closed(s)
			return s.(interface{ Close() error }).Close()
		}}, nil
	}
	store.UseStore(&o)
	t.Cleanup(func() { store.UseStore(before) })
	return func() storage.Store {
		mu.Lock()
		defer mu.Unlock()
		if len(open) == 0 {
			t.Fatal("no store open")
		}
		return open[len(open)-1]
	}
}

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
	s, err := store.OpenerInUse().Open(filepath.Join(cn.Cfg.Data, store.DBName), storage.NameRules{Page: all, File: all}, false)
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

// x4Ask: the fault's answer to op on arg; nil without a fault.
func x4Ask(fault *x4Fault, op, arg string) error {
	if f := *fault; f != nil {
		return f(op, arg)
	}
	return nil
}

// x4At: arg of an "At" op.
func x4At(v storage.Version, rel string) string { return string(v) + ":" + rel }

// x4Closing: a wrapped store whose Close closes the store under it, once
// noted as closed (x4WrapStores).
type x4Closing struct {
	storage.Store
	close func() error
}

func (c x4Closing) Close() error { return c.close() }

// x4Files: a store's files whose answers *fault may fail.
type x4Files struct {
	storage.Files
	fault *x4Fault
}

func (f x4Files) Stat(ctx context.Context, rel string) (storage.FileInfo, error) {
	if err := x4Ask(f.fault, "Files.Stat", rel); err != nil {
		return storage.FileInfo{}, err
	}
	return f.Files.Stat(ctx, rel)
}

func (f x4Files) List(ctx context.Context, folder string) ([]storage.FileInfo, error) {
	if err := x4Ask(f.fault, "Files.List", folder); err != nil {
		return nil, err
	}
	return f.Files.List(ctx, folder)
}

func (f x4Files) Open(ctx context.Context, rel string) (storage.File, error) {
	if err := x4Ask(f.fault, "Files.Open", rel); err != nil {
		return nil, err
	}
	return f.Files.Open(ctx, rel)
}

// Entries: the store's; its error where the fault fails one of the
// scope's prefixes (the walk itself failing), an entry the fault fails
// skipped as the SQLite store skips a row it can't read (Skipped.Files,
// by its rel).
func (f x4Files) Entries(ctx context.Context, in storage.Scope, see func(storage.Entry) bool) error {
	for _, pre := range in.Prefixes() {
		if err := x4Ask(f.fault, "Files.Entries", pre); err != nil {
			return err
		}
	}
	var skipped storage.Skipped
	err := f.Files.Entries(ctx, in, func(e storage.Entry) bool {
		if err := x4Ask(f.fault, "Files.Entries", e.Rel); err != nil {
			skipped.Entries = append(skipped.Entries, fmt.Sprintf("%s: %v", e.Rel, err))
			skipped.Files = append(skipped.Files, e.Rel)
			return true
		}
		return see(e)
	})
	if err == nil && skipped.Entries != nil {
		return &skipped
	}
	return err
}
