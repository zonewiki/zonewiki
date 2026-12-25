package mcp

import (
	"errors"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/search"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/textsearch"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// The searching tools beside a space that can't be read, or whose tasks
// can't: who doesn't see it is answered as before, to the byte; who sees
// it is told that a part couldn't be read, no place named. grep_wiki past
// a damaged first row of the store too.
func TestSearchToolsPastAnUnreadSpaceOnSQLiteToo(t *testing.T) {
	asks := map[string]struct {
		call func(tl *Tools, who string) (string, error)
	}{
		"search_wiki": {call: func(tl *Tools, who string) (string, error) {
			return tl.searchWiki(storeReadsArgs("query", "ferry"), "", access.AsUser(who))
		}},
		"search_tasks": {call: func(tl *Tools, who string) (string, error) {
			return tl.searchTasks(storeReadsArgs("query", "ferry"), "", access.AsUser(who))
		}},
		"search_tasks, no words": {call: func(tl *Tools, who string) (string, error) {
			return tl.searchTasks(storeReadsArgs("status", "open"), "", access.AsUser(who))
		}},
		"grep_wiki": {call: func(tl *Tools, who string) (string, error) {
			return tl.grepWiki(storeReadsArgs("pattern", "ferry"), "", access.AsUser(who))
		}},
	}
	for _, shut := range []string{"pages", "tasks"} {
		t.Run(shut, func(t *testing.T) {
			wk := wikitest.New(t, map[string]string{"main/a": "# A\n\nThe ferry leaves.\n"})
			wikitest.WithGroups(t, wk, nil, "alice", "bob:dev")
			storetest.GitOn(t, wk.Store, "dev")
			text := "# D\n\nThe ferry of dev.\n"
			wikitest.LandTexts(t, wk, "bob", "Add dev's page", map[string]*string{"dev/a.md": &text})
			wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
				wikitest.NewTask(ph, t, wk, "alice", "Paint the ferry", false)
				wikitest.NewTask(ph, t, wk, "bob", "Sink the ferry", false, "list", "dev/general")
			})
			tl, before := toolsFor(wk), map[string]string{}
			for name, ask := range asks {
				got, err := ask.call(tl, "alice")
				if err != nil || !strings.Contains(got, "ferry") {
					t.Fatalf("%s: %q, %v", name, got, err)
				}
				before[name] = got
			}
			if shut == "pages" {
				wikitest.Unlisted(t, wk, "dev", "dev/a")
			} else {
				wikitest.TasksUnread(t, wk, "dev", "lists/general/tasks.json")
			}
			for name, ask := range asks {
				if got, err := ask.call(tl, "alice"); err != nil || got != before[name] {
					t.Errorf("%s, alice: %q, %v; want as before: %q", name, got, err, before[name])
				}
				got, err := ask.call(tl, "bob")
				var told *toolError
				switch {
				case name == "grep_wiki" && shut == "tasks", name == "search_tasks, no words" && shut == "pages" && err == nil:
				case !errors.As(err, &told) || !strings.Contains(err.Error(), "couldn't") || strings.Contains(err.Error(), "dev"):
					t.Errorf("%s, bob: %q, %v; want told that a part couldn't be read", name, got, err)
				}
			}
		})
	}
}

// searchUnreadWiki: alice, and bob in dev, which has a page with the tag
// deep and a task on dev/general with the tag boats (so some tag is in use
// even with no page read, without which no tag is called new); mine is bob's new task in the main space,
// with the tags deep and odd.
func searchUnreadWiki(t *testing.T) (wk *wiki.Wiki, mine *access.Task) {
	t.Helper()
	wk = wikitest.New(t, map[string]string{"main/a": "---\ntags: [plain]\n---\n# A\n\nThe ferry leaves.\n"})
	wikitest.WithGroups(t, wk, nil, "alice", "bob:dev")
	storetest.GitOn(t, wk.Store, "dev")
	text := "---\ntags: [deep]\n---\n# D\n\nThe ferry of dev.\n"
	wikitest.LandTexts(t, wk, "bob", "Add dev's page", map[string]*string{"dev/a.md": &text})
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		wikitest.NewTask(ph, t, wk, "bob", "Sink the ferry", false, "list", "dev/general", "tags", "boats")
		mine = wikitest.NewTask(ph, t, wk, "bob", "Paint the ferry", false, "tags", "deep, odd")
	})
	return wk, mine
}

// A list of dev asked for while dev's tasks can't be read: who sees dev is
// told a part couldn't be read, not that there is no such list; who doesn't
// is told there is none, as ever.
func TestSearchTasksInAListThatCantBeReadOnSQLiteToo(t *testing.T) {
	wk, _ := searchUnreadWiki(t)
	tl := toolsFor(wk)
	asked := func(who string) string {
		got, err := tl.searchTasks(storeReadsArgs("list", "dev/general"), "", access.AsUser(who))
		if err != nil {
			return err.Error()
		}
		return got
	}
	alices := asked("alice")
	if got := asked("bob"); !strings.Contains(alices, "No list") || !strings.Contains(got, "Sink the ferry") {
		t.Fatalf("alice %q, bob %q", alices, got)
	}
	wikitest.TasksUnread(t, wk, "dev", "lists/general/tasks.json")
	if got := asked("alice"); got != alices {
		t.Errorf("alice: %q; want as before: %q", got, alices)
	}
	if got := asked("bob"); !strings.Contains(got, "couldn't be read") {
		t.Errorf("bob: %q; want told that a part couldn't be read", got)
	}
}

// No tag is called new while a page its user sees, which may have it, can't
// be read.
func TestNoTagIsNewBesideAnUnreadPageOnSQLiteToo(t *testing.T) {
	wk, mine := searchUnreadWiki(t)
	tl := toolsFor(wk)
	alices := tl.tagHints(mine, access.AsUser("alice"))
	if got := tl.tagHints(mine, access.AsUser("bob")); !strings.Contains(got, "nowhere else yet: #odd.") || !strings.Contains(alices, "#deep, #odd.") {
		t.Fatalf("bob %q, alice %q", got, alices)
	}
	wikitest.Unlisted(t, wk, "dev", "dev/a")
	if got := tl.tagHints(mine, access.AsUser("bob")); strings.Contains(got, "nowhere else") {
		t.Errorf("bob: %q", got)
	}
	if got := tl.tagHints(mine, access.AsUser("alice")); got != alices {
		t.Errorf("alice: %q; want as before: %q", got, alices)
	}
}

// dev's tasks fail once a search has asked whether all could be read: it is
// refused after it for bob, who sees dev, not for alice.
func TestAToolsSearchIsRefusedForWhatFailsMeanwhileOnSQLiteToo(t *testing.T) {
	for _, who := range []string{"alice", "bob"} {
		t.Run(who, func(t *testing.T) {
			wk, _ := searchUnreadWiki(t)
			tl, rqs := toolsFor(wk), [2]*shared.Req{}
			for i := range rqs {
				rqs[i] = &shared.Req{User: access.AsUser(who)}
				if err := wk.Search.PagesListed(rqs[i]); err != nil {
					t.Fatal(err)
				}
			}
			wikitest.TasksUnread(t, wk, "dev", "lists/general/tasks.json")
			if _, err := tl.retrieved(rqs[0], "ferry", 8, "", false); errors.Is(err, search.ErrPartUnread) != (who == "bob") {
				t.Errorf("search_wiki: %v", err)
			}
			if _, err := tl.rankTasks(rqs[1], textsearch.ParseQuery("ferry"), nil); (err != nil) != (who == "bob") {
				t.Errorf("search_tasks: %v", err)
			}
		})
	}
}

// list_tags while dev's tasks can't be read: who sees dev gets the tags of
// the rest and is told that a part couldn't be read, no place named, never
// that there are no tags yet; who doesn't is answered as before, to the
// byte.
func TestListTagsPastUnreadTasksOnSQLiteToo(t *testing.T) {
	for _, tag := range []string{"", "plain"} {
		t.Run("tag "+tag, func(t *testing.T) {
			wk := wikitest.New(t, map[string]string{"main/a": "---\ntags: [" + tag + "]\n---\n# A\n"})
			wikitest.WithGroups(t, wk, nil, "alice", "bob:dev")
			storetest.GitOn(t, wk.Store, "dev")
			wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
				wikitest.NewTask(ph, t, wk, "bob", "Sink the ferry", false, "list", "dev/general", "tags", "boats")
			})
			tl := toolsFor(wk)
			said := func(who string) string {
				got, err := tl.listTags(storeReadsArgs(), "", access.AsUser(who))
				if err != nil {
					t.Fatal(err)
				}
				return got
			}
			alices := said("alice")
			if got := said("bob"); !strings.Contains(got, "\nboats | 0 | 1 | 0") || strings.HasSuffix(got, partUnread) || strings.Contains(alices, "boats") {
				t.Fatalf("alice %q, bob %q", alices, got)
			}
			wikitest.TasksUnread(t, wk, "dev", "lists/general/tasks.json")
			if got := said("alice"); got != alices {
				t.Errorf("alice: %q; want as before: %q", got, alices)
			}
			got := said("bob")
			if !strings.HasSuffix(got, partUnread) || strings.Contains(got, "No tags yet") || strings.Contains(got, "0 open") || !strings.Contains(got, tag) {
				t.Errorf("bob: %q; want the rest, and told that a part couldn't be read", got)
			}
		})
	}
}

// sqliteInUse: the opener of the SQLite store this build's tests are on, as
// storetest's doubles take it; nil on git's.
func sqliteInUse() func(testing.TB) func(string, storage.NameRules, bool) (storage.Store, error) {
	if !storetest.KeptWhole() {
		return nil
	}
	sqlite := storetest.OpenerInUse().Open
	return func(testing.TB) func(string, storage.NameRules, bool) (storage.Store, error) { return sqlite }
}

// dev's tasks fail while list_tags reads, from any one of its reads of
// them on, its lists' after its tags' too: bob, who sees dev, is told that
// a part couldn't be read, or has the whole answer (all was read before),
// and never of a list with 0 open.
func TestListTagsSaysWhatFailsMeanwhileOnSQLite(t *testing.T) {
	fault, _ := storetest.OnSQLite(t, sqliteInUse(), "tasks that fail while they are read")
	wk, _ := searchUnreadWiki(t)
	tl, unreadable, reads := toolsFor(wk), storetest.FailUnreadable("dev/_tasks"), 0
	said := func(failFrom int) string {
		reads = 0
		*fault = func(op, arg string) error {
			err := unreadable(op, arg)
			if err != nil {
				reads++
			}
			if reads < failFrom {
				return nil
			}
			return err
		}
		defer func() { *fault = nil }()
		got, err := tl.listTags(storeReadsArgs(), "", access.AsUser("bob"))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	never := 1 << 30
	whole := said(never)
	all := reads
	if !strings.Contains(whole, "- dev/general (1 open") || strings.HasSuffix(whole, partUnread) || all < 2 {
		t.Fatalf("before, in %d reads: %q", all, whole)
	}
	for from := 1; from <= all; from++ {
		if got := said(from); got != whole && !strings.HasSuffix(got, partUnread) || strings.Contains(got, "dev/general (0 open") {
			t.Errorf("failing from read %d of %d on: %q", from, all, got)
		}
		if got := said(never); got != whole {
			t.Fatalf("readable again: %q; want %q", got, whole)
		}
	}
}
