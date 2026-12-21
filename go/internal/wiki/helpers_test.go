package wiki

// The helpers the wiki's internal tests call, each a copy of its twin in
// wikitest (go/internal/wiki/wikitest), which these tests can't import,
// since it imports the wiki: TestTheWikisHelpersAreWikitests
// (go/twins_guard_test.go) holds each to its twin, so a change to one is
// made to both. The external tests (package wiki_test) use wikitest's.

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/tasksyntax"
)

func withUsers(t *testing.T, wk *Wiki, names ...string) {
	t.Helper()
	s := wk.Store.Settings()
	s.Users = map[string]*User{}
	for _, n := range names {
		s.Users[n] = &User{Name: n, Role: people.RoleEditor}
	}
	if _, err := wk.Store.StartStores(s); err != nil {
		t.Fatal(err)
	}
}

// withGroups: users as "name" or "name:group,group", and the groups made of
// groups (group → what it includes), as a settings file would give them;
// each group's folder its people's, as a space's file of @<group>:writes
// makes it (WriteGroupSpaces); the stores read again by them, so each
// user's personal space is a store.
func withGroups(t *testing.T, wk *Wiki, includes map[string][]string, users ...string) {
	t.Helper()
	s := wk.Store.Settings()
	s.Users, s.Includes = map[string]*User{}, includes
	for _, u := range users {
		name, groups, _ := strings.Cut(u, ":")
		s.Users[name] = &User{Name: name, Role: people.RoleEditor}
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

// configWiki: a test wiki with this settings file, Zonewiki started on it,
// and a space's file for each group it names (WriteGroupSpaces).
func configWiki(t *testing.T, text string) (*Wiki, string) {
	t.Helper()
	return configWikiOn(t, testWiki(t, nil), text)
}

func mustParse(t *testing.T, text string) *settingsfile.File {
	t.Helper()
	f, err := people.ParseConfig(text)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func writeTestPage(t *testing.T, wk *Wiki, rel string) {
	t.Helper()
	p := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("# P\n"), 0o666); err != nil {
		t.Fatal(err)
	}
}

// importOpWiki: a wiki with git and users: alice in the group dev, bob, and
// vera a viewer; its home page committed.
func importOpWiki(t *testing.T) *Wiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	wk, _ := configWiki(t, user("alice", "groups = dev\n")+user("bob", "")+user("vera", "role = viewer\n"))
	if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, place.MainSpaceName, "index.md"), []byte("# Home\n\nWelcome.\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	storetest.GitOn(t, wk.Store)
	return wk
}

// set changes a variable for one test.
func set[T any](t *testing.T, v *T, to T) {
	old := *v
	*v = to
	t.Cleanup(func() { *v = old })
}

// testWiki gives the test a wiki of its own: a fresh folder with these pages
// (wiki rel → text; pages under main/secret/ are not for sharing), and a new Wiki
// with its config pointed at it and its settings, which it returns
// (NewWikiIn; wikitest.New makes package main's tests theirs the same way).
// When the test ends, what that wiki still had running has ended (Settle).
func testWiki(t testing.TB, pages map[string]string) *Wiki {
	t.Helper()
	for rel := range pages {
		if _, _, ok := place.StoreOf(place.SpaceStores, rel); !ok {
			t.Fatalf("the test's page %q is in no space's store: name the page's space (main/%s, dev/…, ~/alice/home/…)", rel, rel)
		}
	}
	wk := newIn(t, nil, true)
	storetest.PagesInStores(t, wk.Store, pages)
	for rel, text := range pages {
		p := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel)+".md")
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	return wk
}

// clock replaces now for a test.
func clock(t *testing.T, wk *Wiki, at time.Time) *time.Time {
	t.Helper()
	cur := at
	set(t, &wk.Store.Clock, func() time.Time { return cur })
	return &cur
}

// openByID: the open tasks user sees, by id.
func openByID(wk *Wiki, user string) map[string]*access.Task {
	out := map[string]*access.Task{}
	for _, t := range wk.Access.TaskFiles.Open(access.AsUser(user)) {
		out[t.ID] = t
	}
	return out
}

// mustList makes a list, unpinned (as an assistant's create_task_list does).
func mustList(ph shared.PagesHeld, t *testing.T, wk *Wiki, user, name string, private bool) string {
	t.Helper()
	ref, err := wk.Tasks.CreateListOp(ph, access.AsUser(user), name, private, false, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

// askDigest: the digest of the question err asks (an AskError: a move to
// another space), as an operation is given its yes; fails where err asks
// nothing.
func askDigest(t *testing.T, err error) string {
	t.Helper()
	var ask *shared.AskError
	if !errors.As(err, &ask) {
		t.Fatalf("asked nothing: %v", err)
	}
	return ask.Digest()
}

func refusedWith(err error, kind Refusal) bool {
	rf, ok := refusal.RefusalOf(err)
	return ok && rf.Kind == kind
}

// ownList: user's private list "own", made when it isn't there.
func ownList(ph shared.PagesHeld, t *testing.T, wk *Wiki, user string) string {
	t.Helper()
	if _, ok := wk.Tasks.TaskLists(access.AsUser(user))["private/own"]; !ok {
		if _, err := wk.Tasks.CreateListOp(ph, access.AsUser(user), "own", true, false, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	return "private/own"
}

// teamList: the shared list "team", made when it isn't there.
func teamList(ph shared.PagesHeld, t *testing.T, wk *Wiki, user string) string {
	t.Helper()
	if _, ok := tasksyntax.ResolveList("team", wk.Tasks.TaskLists(access.AsUser(user))); !ok {
		if _, err := wk.Tasks.CreateListOp(ph, access.AsUser(user), "team", false, false, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	return "team"
}

// newTestTask creates a task as user through the API's path; private asks
// for it to be theirs alone: in their private list "own". With users a
// shared task is always in a list: one that isn't private and names none
// (more: "list") is in the shared list "team"; pass "list", "" for the
// user's Inbox. Without users it is in no list.
func newTestTask(ph shared.PagesHeld, t *testing.T, wk *Wiki, user, title string, private bool, more ...string) *access.Task {
	t.Helper()
	data := jsonobj.Obj{}
	data.Set("title", title)
	if private {
		data.Set("list", ownList(ph, t, wk, user))
	} else if !wk.Tasks.InboxOwner(access.AsUser(user)).Shared() && !slices.Contains(more, "list") {
		data.Set("list", teamList(ph, t, wk, user))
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

func fileText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

// must: v, where err is nil; a panic, failing the test, otherwise.
func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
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

// newIn: testWiki's wiki of the folder dir (wikitest's newIn).
func newIn(t testing.TB, pages map[string]string, spaced bool) *Wiki {
	t.Helper()
	noshare := "noshare = #noshare, secret/\n"
	if spaced { // the main space's secret/, where rule 3 puts a test's secret pages
		noshare = "noshare = #noshare, main/secret/\n"
	}
	wk, err := NewWikiIn(t.TempDir(), pages, noshare)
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

// configWikiOn: configWiki's settings file text put on wk (wikitest's configWikiOn).
func configWikiOn(t *testing.T, wk *Wiki, text string) (*Wiki, string) {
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
		set(t, &people.ReloadEvery, 0)
	}
	if _, err := wk.Store.StartStores(s); err != nil {
		t.Fatal(err)
	}
	return wk, path
}
