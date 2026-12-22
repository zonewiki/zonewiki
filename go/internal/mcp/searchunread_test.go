package mcp

import (
	"errors"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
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
