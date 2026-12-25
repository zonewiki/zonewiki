package wiki_test

import (
	"context"
	"strings"
	"testing"

	"zonewiki/internal/commitwords"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// On SQLite too, whose store has no upkeep, the start gives a task file an
// earlier run left without a version one, in Zonewiki's name with its
// writer beside it, before any other version of the start (on git:
// TestAStartCommitsALeftTaskFileFirst); a page's draft stays its writer's.
func TestSQLiteAStartCommitsALeftTaskFileFirst(t *testing.T) {
	spacesAwayOn(t, "SQLite")
	wk, _ := wikitest.ConfigWikiSpaces(t, "[user alice]\npassword = "+people.HashPassword("pw")+"\nrole = admin\n", nil)
	wk.Store.Cfg.Caps = storetest.OpenerInUse().Caps
	t.Cleanup(wk.Store.ClosePages)
	wk.Access.PageStore()
	const tasks, page = "main/_tasks/tasks.json", "main/a.md"
	for _, w := range []struct {
		rel, text string
		draft     bool
	}{{"main/b.md", "# B\n", false}, {tasks, `[{"id": "2026-12-22_left", "title": "Left behind"}]` + "\n", true}, {page, "# A draft\n", true}} {
		if _, err := wk.Store.Land(store.Landing{User: "alice", Message: commitwords.Subject("Save " + w.rel), Draft: w.draft, Writes: []storage.Write{{Rel: w.rel, Text: &w.text}}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := wk.Store.CheckWikiFormat(); err != nil {
		t.Fatal(err)
	}
	wk.Store.ClosePages() // a new process: MakeReady opens them
	wk.MakeReady(store.Named)
	left, err := wk.Tasks.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Whole()})
	if err != nil || len(left) != 1 || left[0].Rel != page {
		t.Errorf("without a version after the start: %+v, %v; want alice's draft of the page alone", left, err)
	}
	h, err := wk.Access.HistoryIn("")
	if err != nil {
		t.Fatal(err)
	}
	var versions []storage.Change // newest first, main/b.md's the last
	if err := h.Log(context.Background(), storage.LogAsk{In: storage.Whole()}, func(c storage.Change) bool { versions = append(versions, c); return true }); err != nil {
		t.Fatal(err)
	}
	if len(versions) < 2 {
		t.Fatalf("the versions: %+v", versions)
	}
	first := versions[len(versions)-2]
	if first.Author != "" || !strings.HasPrefix(first.Message, commitwords.TasksUncommittedSaved.Words()) ||
		!strings.Contains(first.Message, "Task: 2026-12-22_left") || !strings.Contains(first.Message, "Co-authored-by: alice") {
		t.Errorf("the start's first version: by %q, %q", first.Author, first.Message)
	}
}
