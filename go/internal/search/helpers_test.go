package search_test

// The helpers search's own tests call: a search over a content of its own
// (testSearch), made as wikitest.New makes a wiki, but without one, and
// copies of the wikitest helpers its tests moved from the wiki use, each
// with a *searchWiki. Named search…, so none meets a name of another
// package's tests.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/content"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/search"
	"zonewiki/internal/semantic"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasks"
	"zonewiki/internal/tasksyntax"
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

// searchWiki: a content and the search over it, side by side, embedded,
// so that a test reaches both as wk.X, as the layers' own code does (a
// wiki spells each layer, wk.Search.X).
type searchWiki struct {
	*content.Content
	*search.Search
}

// testSearch gives the test a search of its own, over a content as
// wikitest.New makes a wiki: a fresh folder made a new wiki of a
// repository per space (StartFolder), these pages in it by hand (wiki
// rels → text: main/x, dev/x, ~/alice/home/x; a rel in no space's store
// fails the test at once; pages under main/secret/ are not for sharing),
// and the main space's first list written.
// Of the store's hooks, a commit does nothing (no git), and a change of
// the settings does access's part of the wiki's
// settingsTaken; a task written tells no one. When the test ends, what it still had running has ended, as
// Wiki.Settle waits for it.
func testSearch(t testing.TB, pages map[string]string) *searchWiki {
	t.Helper()
	for rel := range pages {
		if _, _, ok := place.StoreOf(rel); !ok {
			t.Fatalf("the test's page %q is in no space's store: name the page's space (main/%s, dev/…, ~/alice/home/…)", rel, rel)
		}
	}
	var cn *content.Content
	cn, err := content.NewIn(t.TempDir(), nil, "noshare = #noshare, main/secret/\n",
		// Nothing to note: NewIn keeps no git, so no commit has the sha
		// the wiki's hook (NoteTaskCommit) needs.
		func(store.Commit) {},
		func(old, s *people.Settings) {
			_ = cn.EndGoneUsersGrants(old, s)
		}, func() {},
		tasks.Hooks{TaskWritten: func(...tasks.TaskWrite) {}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleSearch(cn) })
	if err := cn.StartFolder(cn.Settings()); err != nil {
		t.Fatal(err)
	}
	if err := cn.WriteMainSpace(""); err != nil {
		t.Fatal(err)
	}
	wk := &searchWiki{Content: cn, Search: search.New(cn)}
	for rel, text := range pages {
		searchByHand(t, wk, rel+".md", &text)
	}
	storetest.PagesInStores(t, cn.Store, pages)
	return wk
}

// searchRecordMaker gives the record of a task of any id, list and owner, one
// no store keeps too, for a doc made by hand: only package tasks makes a
// record, so each is read from a file of its own, in a content of the maker's.
func searchRecordMaker(t testing.TB) func(id string, owner access.Owner, list string) *tasks.TaskRecord {
	wk, n, rel := testSearch(t, nil), 0, ""
	return func(id string, owner access.Owner, list string) *tasks.TaskRecord {
		t.Helper()
		files := wk.TaskFiles
		files.Users, files.Groups = func() []string { return nil }, func(access.Asker) []string { return nil }
		if user, ok := owner.User(); ok {
			files.Users = func() []string { return []string{user} }
		} else if group, ok := owner.Group(); ok {
			files.Groups = func(access.Asker) []string { return []string{group} }
		}
		files.Folder = func(o access.Owner) string {
			if o == owner {
				return "main"
			}
			return "main/none"
		}
		text, err := taskmodel.Encode([]*access.Task{{ID: id, List: list}})
		if err != nil {
			t.Fatal(err)
		}
		if rel != "" {
			searchByHand(t, wk, rel, nil)
		}
		n++ // a list's folder never read before
		rel, _ = wk.WikiRel(files.PathIn(owner, fmt.Sprintf("made%d", n), "tasks.json"))
		searchByHand(t, wk, rel, &text)
		recs, _, _ := wk.TaskRecords()
		if len(recs) != 1 || recs[0].Task().ID != id || recs[0].Task().Owner != owner || recs[0].Task().List != list {
			t.Fatalf("the record of %s's task %s: %+v", owner, id, recs)
		}
		return recs[0]
	}
}

// settleSearch: what the content still has running ended, as Wiki.Settle
// waits for it: a pack in any store (PackingNow; waited for up to ten seconds), and
// the mark that follows a commit of task files not written (EndTasksMark).
func settleSearch(cn *content.Content) {
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if !cn.PackingNow() || time.Now().After(end) {
			break
		}
	}
	cn.EndTasksMark()
}

// searchWithUsers: the wiki's users are these names alone, without groups
// or roles, as a settings file with a [user …] section each would give
// them (wikitest.WithUsers).
func searchWithUsers(t *testing.T, wk *searchWiki, names ...string) {
	t.Helper()
	wk.Settings().Users = map[string]*people.User{}
	for _, n := range names {
		wk.Settings().Users[n] = &people.User{Name: n}
	}
	storetest.StartStores(t, wk.Store, wk.Settings()) // each user's own space
}

// searchWithGroups: users as "name" or "name:group,group", and the groups
// made of groups (group → what it includes), as a settings file would give
// them; each group's folder its people's, as a space's file of
// @<group>:writes makes it (wikitest.WithGroups).
func searchWithGroups(t *testing.T, wk *searchWiki, includes map[string][]string, users ...string) {
	t.Helper()
	s := wk.Settings()
	s.Users, s.Includes = map[string]*people.User{}, includes
	for _, u := range users {
		name, groups, _ := strings.Cut(u, ":")
		s.Users[name] = &people.User{Name: name}
		if groups != "" {
			s.Users[name].Groups = strings.Split(groups, ",")
		}
	}
	s.JoinGroups()
	accesstest.WriteGroupSpaces(t, wk.Access, s)
	storetest.StartStores(t, wk.Store, s) // a user's own space, which no space's file makes
}

// searchNarrowedMain: users in groups every way there is (alice in dev and
// ops, so in product; bob in design, so in product; carol in dev,
// disabled; dana an admin in no group; vera a viewer in ops; the group
// old, which nobody is in), erin, who waits for approval and is in dev,
// and frank, an editor in no group; the main space narrowed to the group
// dev and its owners the admins (the wiki's narrowedMain on spacesWiki on
// membersWiki).
func searchNarrowedMain(t *testing.T) *searchWiki {
	t.Helper()
	wk := testSearch(t, nil)
	searchWithGroups(t, wk, map[string][]string{"product": {"dev", "design"}, "old": {}}, "alice:dev,ops", "bob:design", "carol:dev", "dana", "vera:ops")
	wk.Settings().Users["dana"].Role = people.RoleAdmin
	wk.Settings().Users["vera"].Role = people.RoleViewer
	wk.Settings().Users["carol"].Disabled = true
	s := wk.Settings()
	s.Users["erin"] = &people.User{Name: "erin", Groups: []string{"dev"}, Disabled: true, Pending: true}
	s.Users["frank"] = &people.User{Name: "frank"}
	s.JoinGroups()
	searchWriteSpace(t, wk, place.MainSpaceFile, "members = @dev, admins:owns\n")
	return wk
}

// searchWriteSpace: the space name's file is text, written past Zonewiki
// and taken up as a running Zonewiki takes it up.
func searchWriteSpace(t *testing.T, wk *searchWiki, name, text string) {
	t.Helper()
	p := wk.StatePath(people.SpaceFilesDir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.TakeSpacesNow()
}

// restartSearch: search's caches as a start finds them, empty, but for the
// index files in .zone/index (wikitest.RestartSearch).
func restartSearch(wk *searchWiki) {
	wk.SearchDocCache = search.PageCache[*search.SearchDoc]{}
	wk.ChunkDocCache = search.PageCache[[]*search.SearchDoc]{}
	wk.SearchIndexCache = search.IndexCache{File: "pages.idx"}
	wk.ChunkIndexCache = search.IndexCache{File: "sections.idx"}
	wk.DocTexts = search.TextCache{}
}

// searchSharedDocs: the shared place's pages (those that say no task's
// title).
var searchSharedDocs = search.DocPlace{Place: place.Everyone()}

// searchSharedIn: the shared place's pages in c with their index, as the
// cache has them among its places (none yet: an empty one).
func searchSharedIn(c *search.IndexCache) *search.PlaceDocs {
	if p := c.Places[searchSharedDocs]; p != nil {
		return p
	}
	return &search.PlaceDocs{}
}

// searchDocsOf: the docs an index is over, in order.
func searchDocsOf(x *search.DocIndex) []*search.SearchDoc {
	var docs []*search.SearchDoc
	for _, d := range x.All() {
		docs = append(docs, d)
	}
	return docs
}

// searchWritePageNow: a page's file written, at another mtime each time.
func searchWritePageNow(t *testing.T, wk *searchWiki, slug, content string) {
	t.Helper()
	searchByHand(t, wk, slug+".md", &content)
	if storetest.KeptWhole() {
		return // a landing stamps the page anew
	}
	path := filepath.Join(wk.Cfg.Data, filepath.FromSlash(slug)+".md")
	at := time.Now().Add(time.Duration(wk.PageReads.Add(1)) * time.Second)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

// searchByHand: text put at rel (nil: removed) as a hand does it, outside
// Zonewiki: the file written or removed in the wiki's folder, or, where
// the wiki is kept in another store (storetest.OpenerInUse(): SQLite), landed in
// its database through a handle of its own, no hook told.
func searchByHand(t testing.TB, wk *searchWiki, rel string, text *string) {
	t.Helper()
	if !storetest.KeptWhole() {
		path := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		var err error
		if text == nil {
			err = os.Remove(path)
		} else if err = os.MkdirAll(filepath.Dir(path), 0o777); err == nil {
			err = os.WriteFile(path, []byte(*text), 0o666)
		}
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	all := func(string) bool { return true }
	s, err := storetest.OpenerInUse().Open(filepath.Join(wk.Cfg.Data, store.DBName), storage.NameRules{Page: all, File: all}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.(io.Closer).Close()
	if _, err := s.Land(context.Background(), storage.Landing{Message: "By hand", Writes: []storage.Write{{Rel: rel, Text: text}}}); err != nil {
		t.Fatal(err)
	}
}

// searchTouch: the page at slug changed as its docs' keys see it, its
// text the same: its file's time an hour on, or, in another store, its
// text landed again by hand (a new stamp).
func searchTouch(t testing.TB, wk *searchWiki, slug string) {
	t.Helper()
	if storetest.KeptWhole() {
		text, _, err := wk.PageStore().Read(context.Background(), slug)
		if err != nil {
			t.Fatal(err)
		}
		searchByHand(t, wk, slug+".md", &text)
		return
	}
	path := filepath.Join(wk.Cfg.Data, filepath.FromSlash(slug)+".md")
	fi, err := os.Stat(path)
	if err == nil {
		later := fi.ModTime().Add(time.Hour)
		err = os.Chtimes(path, later, later)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// searchSet changes a variable for one test.
func searchSet[T any](t *testing.T, v *T, to T) {
	old := *v
	*v = to
	t.Cleanup(func() { *v = old })
}

// searchFileText: the file's text, "" when it can't be read.
func searchFileText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

// searchEvalWiki: a wiki of two pages for zonewiki eval's tests, golf (in
// German, with two sections) and git-remote.
func searchEvalWiki(t *testing.T) *searchWiki {
	wk := testSearch(t, map[string]string{
		"main/golf":       "# Golf\n\n## Werkstatt\n\nTermin beim Mechaniker, Bremsen quietschen.\n\n## Reifen\n\nWinterreifen im Keller.\n",
		"main/git-remote": "# Git remote\n\nSet ZONE_GIT_REMOTE, then push to copy every commit.\n",
	})
	return wk
}

// searchConcepts: the tests' embedder's words and their concepts (as
// tests/semantic.py's), so texts sharing no words can still be similar.
var searchConcepts = map[string]int{
	"backup": 0, "remote": 0, "push": 0, "copy": 0, "git": 0,
	"car": 1, "repair": 1, "werkstatt": 1, "mechaniker": 1, "bremsen": 1, "golf": 1,
	"sleep": 2, "bed": 2, "tired": 2, "evening": 2, "routine": 2,
	"money": 3, "budget": 3, "rent": 3, "savings": 3, "insurance": 3,
}

// searchSemanticIndex: an index of the tests' embedder (semantic.ForTest)
// over what wk hands it but its tasks, its floors 0.5, not synced yet.
func searchSemanticIndex(t *testing.T, wk *searchWiki) *semantic.Index {
	t.Helper()
	spec, _ := json.Marshal(map[string]any{"name": "fake:concepts", "model_name": "fake", "concepts": searchConcepts, "dim": 4,
		"min_score": 0.5, "related_min_score": 0.5, "task_min_score": 0.5})
	src := wk.SemanticSource()
	src.Tasks = nil
	x, err := semantic.ForTest(string(spec), filepath.Join(wk.Cfg.Data, ".zone", "index", "embeddings.json"), src)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// searchSemanticPages: pages each of a concept of searchConcepts but one
// (money), for the semantic index's tests.
var searchSemanticPages = map[string]string{
	"main/git-remote": "# Git remote\n\nSet ZONE_GIT_REMOTE, then push to copy every commit.\n",
	"main/golf":       "# Golf\n\n## Werkstatt\n\nTermin beim Mechaniker, Bremsen quietschen.\n",
	"main/evening":    "# Evening routine\n\nNo screens late, bed by eleven.\n",
	"main/money":      "# Budget\n\nRent and savings.\n",
}

// searchMustList makes a list, unpinned (as an assistant's
// create_task_list does).
func searchMustList(t *testing.T, wk *searchWiki, user, name string, private bool) string {
	t.Helper()
	var ref string
	var err error
	wk.Content.WithPagesLocked(func(ph shared.PagesHeld) {
		ref, err = wk.CreateListOp(ph, access.AsUser(user), name, private, false, "", "")
	})
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

// searchNewTask creates a task as user through the API's path; private
// asks for it to be theirs alone: in their private list "own". With users
// a shared task is always in a list: one that isn't private and names none
// (more: "list") is in the shared list "team"; pass "list", "" for the
// user's Inbox. Without users it is in no list (wikitest.NewTask).
func searchNewTask(t *testing.T, wk *searchWiki, user, title string, private bool, more ...string) *access.Task {
	t.Helper()
	data := jsonobj.Obj{}
	data.Set("title", title)
	if private {
		if _, ok := wk.TaskLists(access.AsUser(user))["private/own"]; !ok {
			var err error
			wk.Content.WithPagesLocked(func(ph shared.PagesHeld) {
				_, err = wk.CreateListOp(ph, access.AsUser(user), "own", true, false, "", "")
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		data.Set("list", "private/own")
	} else if !wk.InboxOwner(access.AsUser(user)).Shared() && !slices.Contains(more, "list") {
		if _, ok := tasksyntax.ResolveList("team", wk.TaskLists(access.AsUser(user))); !ok {
			var err error
			wk.Content.WithPagesLocked(func(ph shared.PagesHeld) {
				_, err = wk.CreateListOp(ph, access.AsUser(user), "team", false, false, "", "")
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		data.Set("list", "team")
	}
	for i := 0; i+1 < len(more); i += 2 {
		data.Set(more[i], more[i+1])
	}
	task, err := wk.CreateTask(access.AsUser(user), data, commitwords.TaskCreated.Say())
	if err != nil {
		t.Fatal(err)
	}
	return task
}

// searchOnDiskOnly: the test skipped where the wiki is kept in a store
// other than git's (storetest.OpenerInUse(): the SQLite store, under the tag
// sqlitestore), since what it looks at only a disk has (why).
func searchOnDiskOnly(t testing.TB, why string) {
	t.Helper()
	storetest.OnDiskOnly(t, why)
}
