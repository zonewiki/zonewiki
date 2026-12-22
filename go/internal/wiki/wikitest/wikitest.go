// Package wikitest gives the tests of the packages above the wiki (the
// tools, the web, package main's commands) and the wiki's external tests
// (package wiki_test) a wiki of their own, made as the wiki's internal tests
// make theirs (wiki.NewWikiIn), and the helpers they share. A test file
// can't be imported, so this is a package; the wiki's internal tests can't
// import it (it imports the wiki), so they keep copies of the helpers they
// call (internal/wiki/helpers_test.go), which a guard holds to these.
package wikitest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/search"
	"zonewiki/internal/semantic"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
)

// New gives the test a wiki of its own, kept in a repository per space
// (place.SpaceStores): a fresh folder made a wiki as a start makes a new
// one (StartFolder: main/ made and listed, the format file written, the
// folder taken and its stores read by its settings), then these pages
// put in it by hand (wiki rel without .md → text: main/x, dev/x,
// ~/alice/home/x; pages under main/secret/ are not for sharing), and a new
// Wiki with its config pointed at it and its settings, which it returns.
// A rel in no store's folder (a bare slug, a file at the top, spaces/…)
// fails the test: no test passes on a page that is no one's. Whether a
// space other than main is a store is the settings' (WithGroups,
// ConfigWikiSpaces, WithUsers read the stores again). When the test
// ends, what that wiki still had running has ended.
func New(t testing.TB, pages map[string]string) *wiki.Wiki {
	t.Helper()
	for rel := range pages {
		if _, _, ok := place.StoreOf(place.SpaceStores, rel); !ok {
			t.Fatalf("the test's page %q is in no space's store: name the page's space (main/%s, dev/…, ~/alice/home/…)", rel, rel)
		}
	}
	wk := newIn(t, nil, true)
	storetest.PagesInStores(t, wk.Store, pages)
	if err := wk.Store.PagesByHand(pages); err != nil {
		t.Fatal(err)
	}
	return wk
}

// newIn: a test's wiki of a fresh folder with these pages (slug → text),
// made a new wiki of a repository per space as a start makes it where
// spaced (StartFolder), else left on one store (OneStore: no format
// file), with the main space's first list.
func newIn(t testing.TB, pages map[string]string, spaced bool) *wiki.Wiki {
	t.Helper()
	noshare := "noshare = #noshare, secret/\n"
	if spaced { // the main space's secret/, where rule 3 puts a test's secret pages
		noshare = "noshare = #noshare, main/secret/\n"
	}
	wk, err := wiki.NewWikiIn(t.TempDir(), pages, noshare)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(wk.Settle)
	if spaced {
		if err := wk.Store.StartFolder(wk.Store.Settings()); err != nil {
			t.Fatal(err)
		}
	}
	// The main space's first list, as a wiki made with users has it: asked
	// nothing until the test gives the wiki users.
	if err := wk.Access.WriteMainSpace(""); err != nil {
		t.Fatal(err)
	}
	return wk
}

// oneStoreWiki: a wiki of the layout before a repository per space
// (place.OneStore, no format file), for the helpers whose subject is
// that layout (OldLayout, DoorsTwins' twin): pages by their slug.
func oneStoreWiki(t testing.TB, pages map[string]string) *wiki.Wiki {
	t.Helper()
	return newIn(t, pages, false)
}

// WithUsers: the wiki's users are these names alone, without groups, each
// an editor, as a settings file with a [user …] section each would give
// them (a role unset is editor there); the stores read again by them, so
// each user's personal space is a store.
func WithUsers(t *testing.T, wk *wiki.Wiki, names ...string) {
	t.Helper()
	s := wk.Store.Settings()
	s.Users = map[string]*wiki.User{}
	for _, n := range names {
		s.Users[n] = &wiki.User{Name: n, Role: people.RoleEditor}
	}
	if _, err := wk.Store.StartStores(s); err != nil {
		t.Fatal(err)
	}
}

// WithGroups: users as "name" or "name:group,group", and the groups made of
// groups (group → what it includes), as a settings file would give them;
// each group's folder its people's, as a space's file of @<group>:writes
// makes it (WriteGroupSpaces); the stores read again by them, so each
// user's personal space is a store.
func WithGroups(t *testing.T, wk *wiki.Wiki, includes map[string][]string, users ...string) {
	t.Helper()
	s := wk.Store.Settings()
	s.Users, s.Includes = map[string]*wiki.User{}, includes
	for _, u := range users {
		name, groups, _ := strings.Cut(u, ":")
		s.Users[name] = &wiki.User{Name: name, Role: people.RoleEditor}
		if groups != "" {
			s.Users[name].Groups = strings.Split(groups, ",")
		}
	}
	s.JoinGroups()
	if err := wk.Access.WriteGroupSpaces(s); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.Store.StartStores(wk.Store.Settings()); err != nil { // a user's own space, which no space's file makes
		t.Fatal(err)
	}
}

// ConfigWiki: a test wiki with this settings file, Zonewiki started on it
// (its stores read by it: StartStores), and a space's file for each group
// it names (WriteGroupSpaces).
func ConfigWiki(t *testing.T, text string) (*wiki.Wiki, string) {
	t.Helper()
	return configWikiOn(t, New(t, nil), text)
}

// configWikiOn: ConfigWiki's settings file text put on wk.
func configWikiOn(t *testing.T, wk *wiki.Wiki, text string) (*wiki.Wiki, string) {
	t.Helper()
	path := wk.Store.ConfigPath()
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
	if err := wk.Access.WriteGroupSpaces(s); err != nil {
		t.Fatal(err)
	}
	if people.ReloadEvery != 0 { // the wiki's own tests set it once, for tests that run at once (TestMain)
		Set(t, &people.ReloadEvery, 0)
	}
	if _, err := wk.Store.StartStores(s); err != nil {
		t.Fatal(err)
	}
	return wk, path
}

// ConfigWikiSpaces: ConfigWiki, and these spaces' files (name in
// .zone/spaces/ → text) taken up as a start takes them up.
func ConfigWikiSpaces(t *testing.T, text string, spaceFiles map[string]string) (*wiki.Wiki, string) {
	t.Helper()
	wk, path := ConfigWiki(t, text)
	for name, text := range spaceFiles {
		p := filepath.Join(filepath.Dir(path), people.SpaceFilesDir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := wk.Store.StartStores(wk.Store.Settings()); err != nil {
		t.Fatal(err)
	}
	return wk, path
}

// Rewrite gives the file new text, and a new mtime and size (the reload
// looks at both).
func Rewrite(t *testing.T, path, text string) {
	t.Helper()
	if err := settingsfile.Write(path, text); err != nil {
		t.Fatal(err)
	}
}

// MustParse: the settings file of this text, parsed; the test fails if it
// isn't one.
func MustParse(t *testing.T, text string) *settingsfile.File {
	t.Helper()
	f, err := people.ParseConfig(text)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// EvalWiki: a wiki of two pages for zonewiki eval's tests, main/golf (in
// German, with two sections) and main/git-remote.
func EvalWiki(t *testing.T) *wiki.Wiki {
	wk := New(t, map[string]string{
		"main/golf":       "# Golf\n\n## Werkstatt\n\nTermin beim Mechaniker, Bremsen quietschen.\n\n## Reifen\n\nWinterreifen im Keller.\n",
		"main/git-remote": "# Git remote\n\nSet ZONE_GIT_REMOTE, then push to copy every commit.\n",
	})
	return wk
}

// WritePage: a file at rel in the wiki's folder (a page "# P"), its folders
// made, written past the wiki's operations.
func WritePage(t *testing.T, wk *wiki.Wiki, rel string) {
	t.Helper()
	p := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("# P\n"), 0o666); err != nil {
		t.Fatal(err)
	}
}

// ByHand: text put at rel (nil: removed) as a hand does it, outside
// Zonewiki: the file written or removed in the wiki's folder, or, where
// the wiki is kept in another store (store.OpenerInUse(), which a test file
// under the tag sqlitestore sets: the SQLite store), landed in its
// database through a handle of its own, no hook told.
func ByHand(t testing.TB, wk *wiki.Wiki, rel string, text *string) {
	t.Helper()
	if store.OpenerInUse() == nil {
		p := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))
		var err error
		if text == nil {
			err = os.Remove(p)
		} else if err = os.MkdirAll(filepath.Dir(p), 0o777); err == nil {
			err = os.WriteFile(p, []byte(*text), 0o666)
		}
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	all := func(string) bool { return true }
	s, err := store.OpenerInUse().Open(filepath.Join(wk.Store.Cfg.Data, store.DBName), storage.NameRules{Page: all, File: all}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.(io.Closer).Close()
	if _, err := s.Land(context.Background(), storage.Landing{Message: "By hand", Writes: []storage.Write{{Rel: rel, Text: text}}}); err != nil {
		t.Fatal(err)
	}
}

// NotYetOnSQLite: the test skipped where the wiki is kept in a store
// other than git's (store.OpenerInUse()), since Zonewiki doesn't yet do there
// what it checks (why: the gap, and the piece or list that owes it). Not
// for what only a disk has (OnDiskOnly): each of these is a gap to close.
func NotYetOnSQLite(t testing.TB, why string) {
	t.Helper()
	if store.OpenerInUse() != nil {
		t.Skip("not yet on this store: " + why)
	}
}

// LandTexts: texts (rel to text; nil removes) landed as user's version
// with message through the wiki's store, whichever keeps it (the git
// store writes the files and commits them, the SQLite store its rows):
// a test's setup of pages as Zonewiki writes them, in place of files
// written on disk and committed by path, which only git can land.
func LandTexts(t testing.TB, wk *wiki.Wiki, user, message string, texts map[string]*string) {
	t.Helper()
	rels := make([]string, 0, len(texts))
	for rel := range texts {
		rels = append(rels, rel)
	}
	slices.Sort(rels)
	writes := make([]storage.Write, 0, len(rels))
	for _, rel := range rels {
		writes = append(writes, storage.Write{Rel: rel, Text: texts[rel]})
	}
	wk.Access.PageStore() // opens the pages, which a Landing of Writes lands in
	if _, err := wk.Store.Land(store.Landing{User: user, Message: message, Writes: writes}); err != nil {
		t.Fatal(err)
	}
}

// OnDiskOnly: the test skipped where the wiki is kept in a store other
// than git's (store.OpenerInUse(): the SQLite store, under the tag
// sqlitestore), since what it looks at only a disk or git has (why).
func OnDiskOnly(t testing.TB, why string) {
	t.Helper()
	if store.OpenerInUse() != nil {
		t.Skip("only a wiki kept as files on disk has it: " + why)
	}
}

// Unlisted: the pages of the space folder (a store's key, "dev") can't be
// listed until the test's end: on git its folder can't be read, in the
// SQLite store the row of the page rel in it is damaged, which every
// listing that comes to it fails at.
func Unlisted(t testing.TB, wk *wiki.Wiki, folder, rel string) {
	t.Helper()
	unread(t, wk, folder, rel+".md")
}

// LinkLoops: in each of the spaces' folders the page loop and the folder
// loop are links to themselves, which no lookup gets through; in a store
// that keeps no files on disk there are none.
func LinkLoops(t testing.TB, wk *wiki.Wiki, folders ...string) {
	t.Helper()
	if store.OpenerInUse() != nil {
		return
	}
	for _, folder := range folders {
		for _, name := range []string{"loop.md", "loop"} {
			if err := os.Symlink(name, filepath.Join(wk.Store.Cfg.Data, folder, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// TasksUnread: the tasks of the space folder alone can't be read until
// the test's end: on git its _tasks folder can't be, in the SQLite store
// the row of its task file rel (below _tasks/) is damaged.
func TasksUnread(t testing.TB, wk *wiki.Wiki, folder, rel string) {
	t.Helper()
	unread(t, wk, folder+"/_tasks", folder+"/_tasks/"+rel)
}

// unread: on git the folder can't be read until the test's end, in
// the SQLite store the row of the file rel is damaged.
func unread(t testing.TB, wk *wiki.Wiki, folder, rel string) {
	t.Helper()
	data := wk.Store.Cfg.Data
	if store.OpenerInUse() == nil {
		shut := filepath.Join(data, filepath.FromSlash(folder))
		if err := os.Chmod(shut, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(shut, 0o755) })
		return
	}
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: filepath.Join(data, store.DBName)}).EscapedPath()+"?_pragma=busy_timeout(10000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	res, err := db.Exec("UPDATE entries SET stamp = 'broken' WHERE rel = ?", rel)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := res.RowsAffected(); n != 1 || err != nil {
		t.Fatalf("%s: %d rows damaged, %v; want one", rel, n, err)
	}
}

// ImportOpWiki: a wiki with git and users: alice in the group dev, bob, and
// vera a viewer; its home page committed.
func ImportOpWiki(t *testing.T) *wiki.Wiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	wk, _ := ConfigWiki(t, user("alice", "groups = dev\n")+user("bob", "")+user("vera", "role = viewer\n"))
	if err := wk.Store.PagesByHand(map[string]string{place.IndexOf(place.MainSpaceName): "# Home\n\nWelcome.\n"}); err != nil {
		t.Fatal(err)
	}
	storetest.GitOn(t, wk.Store)
	return wk
}

// OldLayout: a wiki of the layout before a repository per space
// (oneStoreWiki) with git and users (alice in dev and artemis, bob,
// carol an admin in neither, vera a viewer in dev; artemis went by apollo)
// whose history was written in the folders a user's and a group's pages
// were kept in before spaces/ (private/<user>/, groups/<group>/), then
// moved by one commit, as an upgrade moves them: private/alice/ to
// spaces/~/alice/, private/bob/ to spaces/~/bob/, groups/dev/ to spaces/dev/.
// What else was there stays on disk where it was (groups/apollo/,
// private/ghost/, groups/nobody/, Private/Alice/, private/alice.md,
// groups/x_y/), as a folder left by hand. Each commit's message names what
// it did ("Create
// private/alice/diary"); the move's is OldLayoutMove.
func OldLayout(t *testing.T) *wiki.Wiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	wk, _ := configWikiOn(t, oneStoreWiki(t, nil), user("alice", "groups = dev, artemis\n")+user("bob", "")+user("carol", "role = admin\n")+
		user("vera", "role = viewer\ngroups = dev\n")+"[group artemis]\nwas = apollo\n")
	wk.Store.Cfg.Caps.History = true
	wk.Store.GitSetup()
	at := func(rel string) string { return filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel)) }
	commit := func(msg string, rels ...string) {
		t.Helper()
		var paths []string
		for _, rel := range rels {
			paths = append(paths, at(rel))
		}
		if _, err := wk.Store.Land(store.Landing{User: "alice", Message: msg, Paths: paths}); err != nil {
			t.Fatal(err)
		}
	}
	write := func(rel, text, msg string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(at(rel)), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at(rel), []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
		commit(msg, rel)
	}
	move := func(from, to, msg string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(at(to)), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(at(from), at(to)); err != nil {
			t.Fatal(err)
		}
		commit(msg, from, to)
	}
	remove := func(rel, msg string) {
		t.Helper()
		if err := os.Remove(at(rel)); err != nil {
			t.Fatal(err)
		}
		commit(msg, rel)
	}
	long := "\n\nlong enough a text to be found again\nline\nline\n"
	write("private/alice/diary.md", "# Diary\n\nfirst\n", "Create private/alice/diary")
	write("private/alice/diary.md", "# Diary\n\nfirst\nsecond\n", "Update private/alice/diary")
	write("private/alice/old.md", "# Old\n\nher old words\n", "Create private/alice/old")
	remove("private/alice/old.md", "Delete private/alice/old")
	write("private/bob/b.md", "# B\n", "Create private/bob/b")
	write("groups/dev/plan.md", "# Plan\n\none\n", "Create groups/dev/plan")
	write("groups/dev/plan.md", "# Plan\n\none\ntwo\n", "Update groups/dev/plan")
	write("groups/dev/gone.md", "# Gone\n", "Create groups/dev/gone")
	remove("groups/dev/gone.md", "Delete groups/dev/gone")
	write("groups/apollo/a.md", "# A\n", "Create groups/apollo/a")
	write("private/ghost/g.md", "# G\n", "Create private/ghost/g")
	write("groups/nobody/n.md", "# N\n", "Create groups/nobody/n")
	write("Private/Alice/caps.md", "# Caps\n", "Create Private/Alice/caps")
	write("private/alice.md", "# Alice\n", "Create private/alice")
	write("groups/x_y/z.md", "# Z\n", "Create groups/x_y/z")
	write("notes/shared.md", "# Shared\n", "Create notes/shared")
	write("private/alice/moved.md", "# Moved"+long, "Create private/alice/moved")
	move("private/alice/moved.md", "notes/moved.md", "Rename private/alice/moved to notes/moved")
	write("groups/dev/out.md", "# Out"+long, "Create groups/dev/out")
	move("groups/dev/out.md", "notes/out.md", "Rename groups/dev/out to notes/out")
	// The upgrade: the folders moved whole, in one commit.
	var moved []string
	for from, to := range map[string]string{"private/alice": place.OneStore.UserFolder("alice"), "private/bob": place.OneStore.UserFolder("bob"), "groups/dev": place.OneStore.SpaceFolder("dev")} {
		if err := os.MkdirAll(filepath.Dir(at(to)), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(at(from), at(to)); err != nil {
			t.Fatal(err)
		}
		moved = append(moved, from, to)
	}
	commit(OldLayoutMove, moved...)
	return wk
}

// OldLayoutMove: the message of OldLayout's commit that moves the folders.
const OldLayoutMove = "Keep the users' and the groups' pages in spaces"

// LandFiles: a test's setup commit of paths by user, through the store's
// Land as every commit of content is (store.Landing), for the tests of the
// packages that don't import the store.
func LandFiles(wk *wiki.Wiki, user, message string, paths ...string) error {
	_, err := wk.Store.Land(store.Landing{User: user, Message: message, Paths: paths})
	return err
}

// AtCommitOf: do, each time a Land of user's that writes nothing itself
// (text left uncommitted, committed as it is: a draft committed before
// another's write) reaches its commit step: a hand edit between a write's
// read and its write, for the tests of what the write then does.
// do runs under the commit lock before git add, so that Land's commit
// takes do's change in user's name too: check the file, not the author.
func AtCommitOf(wk *wiki.Wiki, user string, do func()) {
	wk.Store.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepCommit && len(l.Writes) == 0 && l.User == user {
			do()
		}
		return nil
	}
}

// AfterSequenceGain: do, once, as a sequence (a move across stores)
// reaches its first part's landing step, after its intent is written
// and before its loss: what goes wrong between the two, for the tests
// of the doors that do not import the store.
func AfterSequenceGain(wk *wiki.Wiki, do func() error) {
	wk.Store.Steps = func(step store.Step, _ store.Landing) error {
		if step != store.StepPart {
			return nil
		}
		wk.Store.Steps = nil
		return do()
	}
}

// AtSequenceIntent: do, once, when the next sequence's intent is written,
// before its first part lands (store.StepIntent): a hand edit between a
// move's reads and its landing across stores, for the tests of what the
// move then answers.
func AtSequenceIntent(wk *wiki.Wiki, do func()) {
	wk.Store.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepIntent {
			wk.Store.Steps = nil
			do()
		}
		return nil
	}
}

// HeadSHA: the commit the repository of the space key is at
// (storetest.HeadSHA: "main", "dev", "~/alice/home"; "" for a wiki kept
// whole); the test fails where it holds no repository or git fails.
func HeadSHA(t testing.TB, wk *wiki.Wiki, key string) string {
	t.Helper()
	return storetest.HeadSHA(t, wk.Store, key)
}

// Set changes a variable for one test.
func Set[T any](t *testing.T, v *T, to T) {
	old := *v
	*v = to
	t.Cleanup(func() { *v = old })
}

// ExpectIn: each of want is in html; the test fails for each that isn't.
func ExpectIn(t *testing.T, html string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(html, w) {
			t.Errorf("missing %q in\n%s", w, html)
		}
	}
}

// RestartSearch: search's caches as a start finds them, empty, but for the
// index files in .zone/index.
func RestartSearch(wk *wiki.Wiki) {
	wk.Search.SearchDocCache = search.PageCache[*search.SearchDoc]{}
	wk.Search.ChunkDocCache = search.PageCache[[]*search.SearchDoc]{}
	wk.Search.SearchIndexCache = search.IndexCache{File: "pages.idx"}
	wk.Search.ChunkIndexCache = search.IndexCache{File: "sections.idx"}
	wk.Search.DocTexts = search.TextCache{}
}

// SharedDocs: the shared place's pages (those that say no task's title).
var SharedDocs = search.DocPlace{Place: place.Everyone()}

// SharedIn: the shared place's pages in c with their index, as the cache has
// them among its places (none yet: an empty one).
func SharedIn(c *search.IndexCache) *search.PlaceDocs {
	if p := c.Places[SharedDocs]; p != nil {
		return p
	}
	return &search.PlaceDocs{}
}

// DocsOf: the docs an index is over, in order.
func DocsOf(x *search.DocIndex) []*search.SearchDoc {
	var docs []*search.SearchDoc
	for _, d := range x.All() {
		docs = append(docs, d)
	}
	return docs
}

// WritePageNow: a page's file written, at another mtime each time.
func WritePageNow(t *testing.T, wk *wiki.Wiki, slug, content string) {
	t.Helper()
	path := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(slug)+".md")
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(time.Duration(wk.Search.PageReads.Add(1)) * time.Second)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

// Clock replaces now for a test.
func Clock(t *testing.T, wk *wiki.Wiki, at time.Time) *time.Time {
	t.Helper()
	cur := at
	Set(t, &wk.Store.Clock, func() time.Time { return cur })
	return &cur
}

// Concepts: the tests' embedder's words and their concepts (as
// tests/semantic.py's), so texts sharing no words can still be similar.
var Concepts = map[string]int{
	"backup": 0, "remote": 0, "push": 0, "copy": 0, "git": 0,
	"car": 1, "repair": 1, "werkstatt": 1, "mechaniker": 1, "bremsen": 1, "golf": 1,
	"sleep": 2, "bed": 2, "tired": 2, "evening": 2, "routine": 2,
	"money": 3, "budget": 3, "rent": 3, "savings": 3, "insurance": 3,
}

// CachePath: where the semantic index of wk keeps its vectors.
func CachePath(wk *wiki.Wiki) string {
	return filepath.Join(wk.Store.Cfg.Data, ".zone", "index", "embeddings.json")
}

// SemanticIndex: an index of the tests' embedder (semantic.ForTest) over what
// wk hands it but its tasks, its floors 0.5, not synced yet.
func SemanticIndex(t *testing.T, wk *wiki.Wiki) *semantic.Index {
	t.Helper()
	spec, _ := json.Marshal(map[string]any{"name": "fake:concepts", "model_name": "fake", "concepts": Concepts, "dim": 4,
		"min_score": 0.5, "related_min_score": 0.5, "task_min_score": 0.5})
	src := wk.Search.SemanticSource()
	src.Tasks = nil
	x, err := semantic.ForTest(string(spec), CachePath(wk), src)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// SemanticPages: pages of the main space, each of a concept of Concepts
// but one (main/money), for the semantic index's tests; New's keys.
var SemanticPages = map[string]string{
	"main/git-remote": "# Git remote\n\nSet ZONE_GIT_REMOTE, then push to copy every commit.\n",
	"main/golf":       "# Golf\n\n## Werkstatt\n\nTermin beim Mechaniker, Bremsen quietschen.\n",
	"main/evening":    "# Evening routine\n\nNo screens late, bed by eleven.\n",
	"main/money":      "# Budget\n\nRent and savings.\n",
}

// OpenByID: the open tasks user sees, by id.
func OpenByID(wk *wiki.Wiki, user string) map[string]*access.Task {
	out := map[string]*access.Task{}
	for _, t := range wk.Access.TaskFiles.Open(access.AsUser(user)) {
		out[t.ID] = t
	}
	return out
}

// MustList makes a list, unpinned (as an assistant's create_task_list does).
func MustList(ph shared.PagesHeld, t *testing.T, wk *wiki.Wiki, user, name string, private bool) string {
	t.Helper()
	ref, err := wk.Tasks.CreateListOp(ph, access.AsUser(user), name, private, false, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

// RefusedWith: err is a refusal of this kind.
func RefusedWith(err error, kind wiki.Refusal) bool {
	rf, ok := refusal.RefusalOf(err)
	return ok && rf.Kind == kind
}

// ConfirmOf: the yes to the question err asks (a move to another space, a
// shared.AskError) of a move to the name to, as a door sends it back
// (AskError.Confirm); the test fails where err asks nothing.
func ConfirmOf(t *testing.T, err error, to string) string {
	t.Helper()
	var ask *shared.AskError
	if !errors.As(err, &ask) {
		t.Fatalf("asked nothing: %v", err)
	}
	return ask.Confirm(to)
}

// AskDigest: the digest of the question err asks (ConfirmOf), as an operation
// that takes a yes alone is given it (AskError.Digest).
func AskDigest(t *testing.T, err error) string {
	t.Helper()
	var ask *shared.AskError
	if !errors.As(err, &ask) {
		t.Fatalf("asked nothing: %v", err)
	}
	return ask.Digest()
}

// OwnList: the address of user's private list "own", made when it isn't there.
func OwnList(ph shared.PagesHeld, t *testing.T, wk *wiki.Wiki, user string) string {
	t.Helper()
	if _, ok := wk.Tasks.TaskLists(access.AsUser(user))["private/own"]; !ok {
		if _, err := wk.Tasks.CreateListOp(ph, access.AsUser(user), "own", true, false, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	return "private/own"
}

// TeamList: the shared list "team", made when it isn't there.
func TeamList(ph shared.PagesHeld, t *testing.T, wk *wiki.Wiki, user string) string {
	t.Helper()
	if _, ok := tasksyntax.ResolveList("team", wk.Tasks.TaskLists(access.AsUser(user))); !ok {
		if _, err := wk.Tasks.CreateListOp(ph, access.AsUser(user), "team", false, false, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	return "team"
}

// NewTask creates a task as user through the API's path; private asks
// for it to be theirs alone: in their private list "own". With users a
// shared task is always in a list: one that isn't private and names none
// (more: "list") is in the shared list "team"; pass "list", "" for the
// user's Inbox. Without users it is in no list.
func NewTask(ph shared.PagesHeld, t *testing.T, wk *wiki.Wiki, user, title string, private bool, more ...string) *access.Task {
	t.Helper()
	data := jsonobj.Obj{}
	data.Set("title", title)
	if private {
		data.Set("list", OwnList(ph, t, wk, user))
	} else if !wk.Tasks.InboxOwner(access.AsUser(user)).Shared() && !slices.Contains(more, "list") {
		data.Set("list", TeamList(ph, t, wk, user))
	}
	for i := 0; i+1 < len(more); i += 2 {
		data.Set(more[i], more[i+1])
	}
	task, err := wk.Tasks.CreateTask(access.AsUser(user), data, commitwords.TaskCreated.Say())
	if err != nil {
		t.Fatal(err)
	}
	return task
}

// FileText: the file's text, "" when it can't be read.
func FileText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

// FailingGit: from here to the test's end git exits 1, saying nothing on
// its standard output, when one of its arguments is sub, and is itself
// otherwise ("": it always fails). It changes PATH: no t.Parallel().
func FailingGit(t *testing.T, sub string) {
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

// FailingSync: from here to the test's end a file's sync fails with a
// full disk (an *os.PathError naming the file) where fails says so of its
// path, and is itself otherwise: a store's write cut at its temporary
// file. It changes a package variable: no t.Parallel().
func FailingSync(t *testing.T, fails func(path string) bool) {
	t.Helper()
	was := atomicfile.SyncFile
	atomicfile.SyncFile = func(f *os.File) error {
		if fails(f.Name()) {
			return &os.PathError{Op: "sync", Path: f.Name(), Err: syscall.ENOSPC}
		}
		return was(f)
	}
	t.Cleanup(func() { atomicfile.SyncFile = was })
}

// Must: v, where err is nil; a panic, failing the test, otherwise.
func Must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
