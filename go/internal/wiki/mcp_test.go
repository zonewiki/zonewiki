package wiki_test

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

func TestQueryLogMovesAsideWhenFull(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"golf": "# Golf\n\nMechaniker, Bremsen.\n"})
	wk.Settings().QueryLog = true
	wikitest.Set(t, &wiki.QueryLogMax, 10)
	for _, q := range []string{"git push", "Mechaniker", "Bremsen"} {
		wk.LogQuery(q, "", nil)
	}
	log, _ := os.ReadFile(wk.QueryLogPath())
	old, _ := os.ReadFile(filepath.Join(filepath.Dir(wk.QueryLogPath()), "queries.1.jsonl"))
	if strings.Count(string(log), "\n") != 1 || !strings.Contains(string(log), `"Bremsen"`) || !strings.Contains(string(old), `"Mechaniker"`) {
		t.Errorf("log %q, moved aside %q", log, old)
	}
}

// Zonewiki's own state that holds users' words is its owner's alone to read on
// the host, as the settings file is: the query log (every user's queries,
// and the private pages they found), a task archive's records (private
// tasks' titles), what a user has seen, the semantic cache's pages, who
// pasted a file for a task not made yet.
func TestStateWithUsersWordsIsOwnerOnly(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"golf": "# Golf\n"})
	wk.Settings().QueryLog = true
	old := filepath.Join(filepath.Dir(wk.QueryLogPath()), "queries.jsonl")
	if err := os.MkdirAll(filepath.Dir(old), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("{}\n"), 0o644); err != nil { // a log from before
		t.Fatal(err)
	}
	wk.LogQuery("golf", "", nil)
	archive := filepath.Join(wk.Cfg.Data, "spaces/~/alice/_tasks/closed-2001-01.json")
	wk.SaveArchiveDocs(archive, "stamp", nil)
	seen := wk.SeenPath("alice")
	if err := os.MkdirAll(filepath.Dir(seen), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(seen, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wk.MarkSeen("alice", &access.Task{ID: "t1"})
	wikitest.WithUsers(t, wk, "alice")
	if !wk.ClaimUnsaved(access.AsUser("alice"), "0a1b2c3d-0000-4000-8000-00000000abcd") {
		t.Fatal("no claim")
	}
	for _, path := range []string{wk.QueryLogPath(), wk.ArchiveDocsPath(archive), seen, wk.StatePath("unsaved-files.json")} {
		if st, err := os.Stat(path); err != nil || st.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s: %v %v", path, st.Mode(), err)
		}
	}
}

func TestGrepTimeout(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"a": "# A\n"})
	wk.Cfg.GitEnabled = true
	wikitest.Set(t, &history.GrepTimeout, time.Nanosecond)
	if _, err := wk.GrepPages(access.Asker{}, "(a+)+$", false); err == nil || !strings.Contains(err.Error(), "took longer than") {
		t.Errorf("err %v", err)
	}
}

// git grep is told folders as patterns: one whose name holds a wildcard is
// itself, and what is below Zonewiki's own folders (_…, .…) isn't searched.
func TestGrepFoldersAreThemselves(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"top": "needle", "a[1]*?/x": "needle", "a1/x": "hay", "notes/_drafts/y": "needle",
		"notes/.old/z": "needle", "notes/n": "needle"})
	wk.Cfg.GitEnabled = true
	hits, err := wk.GrepPages(access.Asker{}, "needle", false)
	var slugs []string
	for _, h := range hits {
		slugs = append(slugs, h.Slug)
	}
	if sort.Strings(slugs); err != nil || strings.Join(slugs, " ") != "a[1]*?/x notes/n top" {
		t.Errorf("%v %v", slugs, err)
	}
}
