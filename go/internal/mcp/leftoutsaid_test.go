package mcp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// leftOutWiki: alice, and bob in dev; "ferry" is in a page and a task of
// main, of dev and of bob's own place, dev/sub has a page, and dev and bob
// have a list.
func leftOutWiki(t *testing.T) *wiki.Wiki {
	t.Helper()
	wk := wikitest.New(t, map[string]string{"main/a": "---\ntags: [plain]\n---\n# A\n\nThe ferry leaves.\n"})
	wikitest.WithGroups(t, wk, nil, "alice", "bob:dev")
	storetest.GitOn(t, wk.Store, "dev")
	for rel, text := range map[string]string{"dev/a.md": "# D\n\nThe ferry of dev.\n", "dev/b.md": "# B\n\nThe other ferry.\n",
		"dev/sub/c.md": "# C\n\nA small ferry.\n", "~/bob/home/p.md": "# P\n\nMy ferry.\n"} {
		wikitest.LandTexts(t, wk, "bob", "Add a page", map[string]*string{rel: &text})
	}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		wikitest.NewTask(ph, t, wk, "alice", "Paint the ferry", false, "list", "general")
		wikitest.NewTask(ph, t, wk, "bob", "Sink the ferry", false, "list", "dev/general")
		wikitest.NewTask(ph, t, wk, "bob", "Sell the ferry", true)
	})
	return wk
}

// leftOutAsks: the tools whose answers may lack something, each asked for
// what is there, what isn't, and a part of the wiki.
func leftOutAsks(tl *Tools) map[string]func(user asker.Asker) (string, error) {
	out := map[string]func(user asker.Asker) (string, error){
		"list_tags": func(user asker.Asker) (string, error) { return tl.listTags(storeReadsArgs(), "", user) },
		"tasks":     func(user asker.Asker) (string, error) { return tl.searchTasks(storeReadsArgs(), "", user) },
	}
	for name, args := range map[string][]string{
		"wiki": {"query", "ferry"}, "wiki, none": {"query", "zeppelin"}, "wiki, main": {"query", "ferry", "under", "main"},
		"wiki, dev": {"query", "ferry", "under", "dev"}, "wiki, tasks": {"query", "ferry is:task"}, "wiki, in main": {"query", "ferry in:main"},
	} {
		out[name] = func(user asker.Asker) (string, error) { return tl.searchWiki(storeReadsArgs(args...), "", user) }
	}
	for name, args := range map[string][]string{
		"tasks, words": {"query", "ferry"}, "tasks, none": {"query", "zeppelin"}, "tasks, main's list": {"list", "general"},
		"tasks, dev's list": {"list", "dev/general"}, "tasks, inbox": {"list", "inbox"}, "tasks, updated": {"status", "updated"},
	} {
		out[name] = func(user asker.Asker) (string, error) { return tl.searchTasks(storeReadsArgs(args...), "", user) }
	}
	return out
}

// What the asker sees and a tool couldn't read is told at its answer's end,
// where it was asked for what lies there: a page, a folder of a space, a
// task file, a registry of lists, by the second search as by the first.
// Who doesn't see it, a connection of bob's not given it among them, is
// answered as in the healthy wiki, to the byte; nothing names it but the log,
// which has it, and doesn't again at each ask; and what is gone tells nothing.
func TestToolsSayWhatTheyLeftOutToWhoSeesIt(t *testing.T) { // no t.Parallel: privateToldLog
	wikitest.OnDiskOnly(t, "a file and a folder with a mode")
	bob := access.AsUser("bob")
	askers := map[string]asker.Asker{"alice": access.AsUser("alice"), "bob": bob, "bob without dev": bob.WithSpaces([]string{"main"}),
		"bob without Private": {Name: "bob", NoPrivate: true}}
	pageAsks := []string{"wiki", "wiki, none"}
	taskAsks := []string{"list_tags", "wiki", "wiki, none", "wiki, tasks", "tasks", "tasks, words", "tasks, none", "tasks, updated"}
	for name, c := range map[string]struct {
		rel    string // what is broken
		page   bool   // by its mode, else by its text
		hidden string // whom of bob's connections it is hidden from
		told   []string
	}{
		"a page":            {"dev/b.md", true, "bob without dev", append([]string{"list_tags", "wiki, dev"}, pageAsks...)},
		"a page of his own": {"~/bob/home/p.md", true, "bob without Private", append([]string{"list_tags"}, pageAsks...)},
		"a folder":          {"dev/sub", true, "bob without dev", append([]string{"list_tags", "wiki, dev"}, pageAsks...)},
		"tasks":             {"dev/_tasks/lists/general/tasks.json", false, "bob without dev", append([]string{"tasks, dev's list"}, taskAsks...)},
		"tasks of his own":  {"~/bob/home/_tasks/tasks.json", false, "bob without Private", append([]string{"tasks, inbox"}, taskAsks...)},
		"lists": {"dev/_tasks/lists.json", false, "bob without dev",
			// Its list can't be named on a task found, in main alone neither: whose lists these are isn't told apart.
			[]string{"list_tags", "wiki", "wiki, tasks", "wiki, in main", "tasks", "tasks, words", "tasks, none", "tasks, updated", "tasks, dev's list"}},
	} {
		t.Run(name, func(t *testing.T) {
			wk := leftOutWiki(t)
			asks := leftOutAsks(toolsFor(wk))
			healthy := map[string]string{}
			answer := func(ask string, user asker.Asker) string {
				got, err := asks[ask](user)
				if err != nil {
					return "refused: " + err.Error()
				}
				return got
			}
			for ask := range asks {
				for who, user := range askers {
					if healthy[ask+who] = answer(ask, user); strings.Contains(healthy[ask+who], "couldn't be read") {
						t.Fatalf("%s, %s, healthy: %q", ask, who, healthy[ask+who])
					}
				}
			}
			broken := func(wk *wiki.Wiki) string {
				path := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(c.rel))
				if c.page {
					if err := os.Chmod(path, 0); err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { _ = os.Chmod(path, 0o755) })
				} else if err := os.WriteFile(path, []byte("{nonsense"), 0o600); err != nil {
					t.Fatal(err)
				}
				return path
			}
			path := broken(wk)
			told := map[string]bool{}
			for _, ask := range c.told {
				told[ask] = true
			}
			round := func() {
				for ask := range asks {
					for who, user := range askers {
						got := answer(ask, user)
						sees := who != "alice" && who != c.hidden
						switch {
						case !sees && got != healthy[ask+who]:
							t.Errorf("%s, %s: %q; want as before: %q", ask, who, got, healthy[ask+who])
						case sees && strings.HasSuffix(got, partUnread) != told[ask]:
							t.Errorf("%s, %s: %q; want told %v", ask, who, got, told[ask])
						case sees && strings.Contains(got, filepath.Base(c.rel)):
							t.Errorf("%s, %s: %q names it", ask, who, got)
						case sees && told[ask] && strings.Contains(ask, "none") && !strings.Contains(got, "in what could be read."):
							t.Errorf("%s, %s: %q; want none of what could be read", ask, who, got)
						}
					}
				}
			}
			for _, ask := range []string{"list_tags", "wiki", "tasks"} { // each by its own reads alone
				if !told[ask] {
					continue
				}
				fresh := leftOutWiki(t)
				broken(fresh)
				if log := privateToldLog(t, func() { _, _ = leftOutAsks(toolsFor(fresh))[ask](bob) }); !strings.Contains(log, strings.TrimSuffix(c.rel, ".md")) {
					t.Errorf("%s: not in the log: %q", ask, log)
				}
			}
			round()
			for line := range strings.Lines(privateToldLog(t, round)) {
				if !strings.Contains(line, "couldn't all be listed") { // a strict listing's, said at each
					t.Errorf("logged again: %s", line)
				}
			}

			if c.page {
				_ = os.Chmod(path, 0o755)
			}
			if err := os.RemoveAll(path); err != nil {
				t.Fatal(err)
			}
			for ask := range asks {
				if got := answer(ask, bob); strings.Contains(got, "couldn't be read") {
					t.Errorf("%s, gone: %q", ask, got)
				}
			}
		})
	}
}

// A page's text that can't be read again for a search over the kept index
// is told as well, to who sees it, once more by the next search, and no
// longer once it can be read: nothing of the failure is kept.
func TestSearchSaysATextItCouldntReadAgainOnSQLite(t *testing.T) {
	fail, wrap := storetest.Failing(t)
	storetest.WrapStores(t, sqliteInUse(), "a page whose read fails is a double's of the SQLite store", wrap)
	wk := leftOutWiki(t)
	tl := toolsFor(wk)
	for _, query := range []string{"other ferry", `"other ferry"`} {
		ask := func(who string) string {
			got, err := tl.searchWiki(storeReadsArgs("query", query), "", access.AsUser(who))
			if err != nil {
				t.Fatal(err)
			}
			return got
		}
		alices, bobs := ask("alice"), ask("bob")
		if !strings.Contains(bobs, "slug: dev/b") || strings.HasSuffix(bobs, partUnread) {
			t.Fatalf("%s: bob %q", query, bobs)
		}
		wikitest.ForgetTexts(wk)
		*fail = "Read dev/b"
		for range 2 {
			if got := ask("bob"); !strings.HasSuffix(got, partUnread) || strings.Contains(got, "dev/b") {
				t.Errorf("%s: bob %q; want told, and no page named", query, got)
			}
			if got := ask("alice"); got != alices {
				t.Errorf("%s: alice %q; want as before: %q", query, got, alices)
			}
		}
		*fail = ""
		if got := ask("bob"); got != bobs {
			t.Errorf("%s, read again: bob %q; want as before: %q", query, got, bobs)
		}
	}
	// A task found by its title is shown without the rest of it, and that is told.
	for name, answer := range map[string]func(asker.Asker) (string, error){
		"search_wiki": func(user asker.Asker) (string, error) {
			return tl.searchWiki(storeReadsArgs("query", "ferry"), "", user)
		},
		"search_tasks": func(user asker.Asker) (string, error) {
			return tl.searchTasks(storeReadsArgs("query", "ferry"), "", user)
		},
		"search_tasks without words": func(user asker.Asker) (string, error) { return tl.searchTasks(storeReadsArgs(), "", user) },
	} {
		ask := func(who string) string {
			got, err := answer(access.AsUser(who))
			if err != nil {
				t.Fatal(err)
			}
			return got
		}
		alices, bobs := ask("alice"), ask("bob")
		wk.Access.TaskFiles.ForgetParsed()
		*fail = "Open dev/_tasks/lists/general/tasks.json"
		if got := ask("bob"); !strings.Contains(got, "Sink the ferry") || !strings.HasSuffix(got, partUnread) {
			t.Errorf("%s: bob %q; want the task, and told", name, got)
		}
		if got := ask("alice"); got != alices {
			t.Errorf("%s: alice %q; want as before: %q", name, got, alices)
		}
		*fail = ""
		if got := ask("bob"); got != bobs {
			t.Errorf("%s, read again: bob %q; want as before: %q", name, got, bobs)
		}
	}
}

// The news of a closed task are in its archive, which its kept doc doesn't
// need: search_tasks for the updated ones says that it can't be read each
// time, to who sees it.
func TestUpdatedTasksSayAnArchiveUnreadOnSQLite(t *testing.T) {
	fail, wrap := storetest.Failing(t)
	storetest.WrapStores(t, sqliteInUse(), "an archive whose opening fails is a double's of the SQLite store", wrap)
	wk := leftOutWiki(t)
	tl := toolsFor(wk)
	now := time.Now()
	last := now.AddDate(0, 0, 10-now.Day()).AddDate(0, -1, 0)
	rel := "dev/_tasks/lists/general/closed-" + last.Format("2006-01") + ".json"
	text := fmt.Sprintf(`[{"id":"feed1234","title":"Scrub the ferry","list":"general","done":true,"status":"done","closed_at":"%[1]sT10:00:00","completed_at":"%[1]sT10:00:00","created_at":"%[1]sT08:00:00","created_by":"bob","assignee":"alice","history":[{"at":"%[1]sT08:00:00","by":"bob","what":"created"},{"at":"%[1]sT10:00:00","by":"alice","what":"done","change":"done"}],"comments":[{"at":"%[1]sT10:00:00","by":"alice","user":"alice","text":"@bob all done"}]}]`, last.Format("2006-01-02"))
	wikitest.LandTexts(t, wk, "bob", "Archive", map[string]*string{rel: &text})
	ask := func(who string) string {
		got, err := tl.searchTasks(storeReadsArgs("status", "updated"), "", access.AsUser(who))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	alices, bobs := ask("alice"), ask("bob")
	if !strings.Contains(bobs, "Scrub the ferry") || strings.HasSuffix(bobs, partUnread) {
		t.Fatalf("bob %q", bobs)
	}
	wk.Access.TaskFiles.ForgetParsed()
	*fail = "Open " + rel
	for range 2 {
		if got := ask("bob"); !strings.HasSuffix(got, partUnread) || strings.Contains(got, "Scrub") {
			t.Errorf("bob %q; want told, and no task", got)
		}
		if got := ask("alice"); got != alices {
			t.Errorf("alice %q; want as before: %q", got, alices)
		}
	}
	*fail = ""
	if got := ask("bob"); got != bobs {
		t.Errorf("read again: bob %q; want as before: %q", got, bobs)
	}
}
