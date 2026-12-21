package search_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// storeRenamedWiki: a wiki on SpaceStores (main and the made space dev,
// whose members are alice and bob), with git: dev/plan says zebraword,
// dev/notes links to main/target, each landed by alice; and alice's task
// "Quaggaword errand" in dev's list todo.
func storeRenamedWiki(t *testing.T) *searchWiki {
	t.Helper()
	if store.OpenerInUse() != nil {
		t.Skip("the rename moves a store's folder with its .git")
	}
	wk := testSearch(t, nil)
	for _, k := range []string{"main", "dev"} {
		if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, k), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	wk.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev"})
	searchWithGroups(t, wk, nil, "alice:dev", "bob:dev")
	wk.Cfg.Caps.History = true
	wk.WriteIndexFiles = true // a made space's index is a file of its own (.zone/index/spaces/dev/)
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	plan, notes, target := "# Plan\n\nzebraword\n", "# Notes\n\n[[/main/target]] [[plan]]\n", "# Target\n"
	wk.PageStore() // opened, as the doors open it before a landing
	for _, l := range []store.Landing{
		{User: "alice", Message: "Add the target", Writes: []storage.Write{{Rel: "main/target.md", Text: &target}}},
		{User: "alice", Message: "Add the dev pages", Writes: []storage.Write{{Rel: "dev/notes.md", Text: &notes}, {Rel: "dev/plan.md", Text: &plan}}},
	} {
		if _, err := wk.Land(l); err != nil {
			t.Fatal(err)
		}
	}
	var list string
	var err error
	wk.Content.WithPagesLocked(func(ph shared.PagesHeld) {
		list, err = wk.CreateListOp(ph, access.AsUser("alice"), "todo", false, false, "dev", "")
	})
	if err != nil {
		t.Fatal(err)
	}
	searchNewTask(t, wk, "alice", "Quaggaword errand", false, "list", list)
	return wk
}

// storeRenamedTasks: the titles of user's search hits for quaggaword that
// are tasks, and whether the made space's tasks index file is there.
func storeRenamedTasks(t *testing.T, wk *searchWiki, user string) (titles []string, indexed bool) {
	t.Helper()
	for _, d := range wk.SearchIndex(&shared.Req{User: access.AsUser(user)}).Search("quaggaword", 10) {
		if d.IsTask() {
			titles = append(titles, d.Title)
		}
	}
	_, err := os.Stat(wk.StatePath("index", "spaces", "dev", "tasks-pages.idx"))
	return titles, err == nil
}

// storeRenamedMove: the store old's folder renamed to new's with its
// .git, the spaces' files given written (name under .zone/spaces → text,
// "" removes it) and taken up, and the wiki kept from now on in keys:
// the lowest steps a Share… or Make private makes that the pages see
// (B1b's rename, B2a's space files, the swap's table). No cache is told:
// each is keyed by what the listing and the stamps renew (see the test
// below).
func storeRenamedMove(t *testing.T, wk *searchWiki, old, new string, files map[string]string, keys ...storage.StoreKey) {
	t.Helper()
	data := wk.Cfg.Data
	to := filepath.Join(data, filepath.FromSlash(new))
	if err := os.MkdirAll(filepath.Dir(to), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(data, filepath.FromSlash(old)), to); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		p := wk.StatePath(people.SpaceFilesDir, filepath.FromSlash(name))
		if text == "" {
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	wk.SplitStores(place.SpaceStores, keys)
	wk.TakeSpacesNow()
}

// storeRenamedSeen: what user is shown of the pages whose slugs start
// with under: the search hits for zebraword, the pages listed, the
// backlinks of main/target, and the rows of Changes whose subject says
// dev pages.
func storeRenamedSeen(t *testing.T, wk *searchWiki, user, under string) (hits, listed, backlinks, changes []string) {
	t.Helper()
	rq := &shared.Req{User: access.AsUser(user)}
	for _, d := range wk.SearchIndex(rq).Search("zebraword", 10) {
		hits = append(hits, d.Slug)
	}
	for _, p := range wk.MetaPages(rq) {
		if strings.HasPrefix(p.Slug, under) && !wk.Content.HiddenPage(rq, p.Slug) {
			listed = append(listed, p.Slug)
		}
	}
	all, err := wk.Backlinks(rq, "main/target")
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range all {
		if !wk.Content.HiddenPage(rq, b.Slug) {
			backlinks = append(backlinks, b.Slug)
		}
	}
	entries, err := wk.WikiChanges(rq.User, history.ChangesOf{}, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Msg, "dev pages") {
			changes = append(changes, e.Msg)
		}
	}
	slices.Sort(listed)
	return hits, listed, backlinks, changes
}

// After Make private, without a restart, bob is shown nothing of the
// space: no search hit, no page listed, no backlink, no row in Changes,
// and the made space's index file is gone with its first search;
// alice finds it all at its new address. Before, bob saw each of them
// (the test's own control). After a Share… back, bob sees it again at
// the made space's address. The same of the space's task: its text and
// the made space's tasks index file.
func TestStoreRenamedMakePrivateShowsBobNothing(t *testing.T) {
	wk := storeRenamedWiki(t)
	hits, listed, backlinks, changes := storeRenamedSeen(t, wk, "bob", "dev/")
	if len(hits) != 1 || len(listed) != 2 || len(backlinks) != 1 || len(changes) != 1 {
		t.Fatalf("before: bob's hits %v, pages %v, backlinks %v, changes %v; want the space's", hits, listed, backlinks, changes)
	}
	index := wk.StatePath("index", "spaces", "dev", "pages.idx")
	if _, err := os.Stat(index); err != nil {
		t.Fatalf("before: the made space's index file: %v", err)
	}
	if titles, indexed := storeRenamedTasks(t, wk, "bob"); len(titles) != 1 || !indexed {
		t.Fatalf("before: bob's task hits %v, tasks index file there %v; want the space's task and its file", titles, indexed)
	}
	storeRenamedMove(t, wk, "dev", "~/alice/dev", map[string]string{"dev": "ended = private\nmembers = alice:owns\n", "~alice/dev": "title = Dev\n"}, "main", "~/alice/dev")
	hits, listed, backlinks, changes = storeRenamedSeen(t, wk, "bob", "")
	for _, s := range slices.Concat(hits, listed, backlinks) {
		if strings.Contains(s, "dev/") {
			t.Errorf("after Make private bob is shown %s", s)
		}
	}
	if len(changes) != 0 {
		t.Errorf("after Make private bob's Changes show %v", changes)
	}
	if _, err := os.Stat(index); !os.IsNotExist(err) {
		t.Errorf("after Make private the made space's index file: %v, want gone", err)
	}
	if titles, indexed := storeRenamedTasks(t, wk, "bob"); len(titles) != 0 || indexed {
		t.Errorf("after Make private bob's task hits %v, the made space's tasks index file there %v; want none", titles, indexed)
	}
	if titles, _ := storeRenamedTasks(t, wk, "alice"); len(titles) != 1 {
		t.Errorf("after Make private alice's task hits %v, want the space's task", titles)
	}
	hits, listed, backlinks, changes = storeRenamedSeen(t, wk, "alice", "~/alice/dev/")
	if !slices.Equal(hits, []string{"~/alice/dev/plan"}) || !slices.Equal(listed, []string{"~/alice/dev/notes", "~/alice/dev/plan"}) ||
		!slices.Equal(backlinks, []string{"~/alice/dev/notes"}) || len(changes) != 1 {
		t.Errorf("alice's hits %v, pages %v, backlinks %v, changes %v; want the space at ~/alice/dev", hits, listed, backlinks, changes)
	}
	storeRenamedMove(t, wk, "~/alice/dev", "dev", map[string]string{"dev": "members = alice:owns, bob\n", "~alice/dev": ""}, "main", "dev")
	hits, listed, backlinks, changes = storeRenamedSeen(t, wk, "bob", "dev/")
	if !slices.Equal(hits, []string{"dev/plan"}) || !slices.Equal(listed, []string{"dev/notes", "dev/plan"}) ||
		!slices.Equal(backlinks, []string{"dev/notes"}) || len(changes) != 1 {
		t.Errorf("after Share… bob's hits %v, pages %v, backlinks %v, changes %v; want the space at dev", hits, listed, backlinks, changes)
	}
	if titles, indexed := storeRenamedTasks(t, wk, "bob"); len(titles) != 1 || !indexed {
		t.Errorf("after Share… bob's task hits %v, tasks index file there %v; want the space's task and its file", titles, indexed)
	}
}
