package mcp

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// Where the pages can't be listed as a whole (the wiki's folder gone),
// search_wiki and search_tasks with words answer an error, never "no
// matching sections" or no tasks, and a task just created gets no tag
// hints rather than hints from an empty index (#rosecare, which page a
// uses, "used nowhere else yet").
func TestTheSearchToolsSayThePagesCouldntBeListed(t *testing.T) {
	wikitest.OnDiskOnly(t, "the wiki's folder moved away under the files it lists")
	wk := wikitest.New(t, map[string]string{"main/a": "---\ntags: [rosecare]\n---\n# A\n\nalpha roses\n"})
	var task *access.Task
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		list := wikitest.TeamList(ph, t, wk, "")
		wikitest.NewTask(ph, t, wk, "", "water the roses", false, "list", list, "tags", "garden")
		task = wikitest.NewTask(ph, t, wk, "", "prune the roses", false, "list", list, "tags", "rosecare")
	})
	tl, user := toolsFor(wk), access.AsUser("")
	query := func(q string) jsonobj.Obj {
		o := jsonobj.Obj{}
		o["query"], _ = json.Marshal(q)
		return o
	}
	if got, err := tl.searchTasks(query("roses"), "", user); err != nil || !strings.Contains(got, "water the roses") {
		t.Fatalf("search_tasks before: %q, %v", got, err)
	}
	if got := tl.tagHints(task, user); !strings.Contains(got, "#garden") || strings.Contains(got, "used nowhere") {
		t.Fatalf("tag hints before: %q", got)
	}
	gone := wk.Store.Cfg.Data + ".gone"
	if err := os.Rename(wk.Store.Cfg.Data, gone); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Rename(gone, wk.Store.Cfg.Data) })
	if got, err := tl.searchWiki(query("alpha"), "", user); err == nil || !strings.Contains(err.Error(), "couldn't be listed") {
		t.Errorf("search_wiki: %q, %v", got, err)
	}
	if got, err := tl.searchTasks(query("roses"), "", user); err == nil || !strings.Contains(err.Error(), "couldn't be listed") {
		t.Errorf("search_tasks: %q, %v", got, err)
	}
	if got := tl.tagHints(task, user); got != "" {
		t.Errorf("tag hints: %q", got)
	}
}
