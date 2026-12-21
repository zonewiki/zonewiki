package search_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/search"
)

func TestQueryLogMovesAsideWhenFull(t *testing.T) {
	wk := testSearch(t, map[string]string{"main/golf": "# Golf\n\nMechaniker, Bremsen.\n"})
	wk.Settings().QueryLog = true
	searchSet(t, &search.QueryLogMax, 10)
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
	wk := testSearch(t, map[string]string{"main/golf": "# Golf\n"})
	wk.Settings().QueryLog = true
	old := filepath.Join(filepath.Dir(wk.QueryLogPath()), "queries.jsonl")
	if err := os.MkdirAll(filepath.Dir(old), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("{}\n"), 0o644); err != nil { // a log from before
		t.Fatal(err)
	}
	wk.LogQuery("golf", "", nil)
	archive := filepath.Join(wk.Cfg.Data, layouttest.ClosedFile(layouttest.Own("alice"), "2001-01"))
	wk.SaveArchiveDocs(archive, "stamp", nil)
	seen := wk.SeenPath("alice")
	if err := os.MkdirAll(filepath.Dir(seen), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(seen, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wk.MarkSeen("alice", &access.Task{ID: "t1"})
	searchWithUsers(t, wk, "alice")
	if !wk.ClaimUnsaved(access.AsUser("alice"), "0a1b2c3d-0000-4000-8000-00000000abcd") {
		t.Fatal("no claim")
	}
	for _, path := range []string{wk.QueryLogPath(), wk.ArchiveDocsPath(archive), seen, wk.StatePath("unsaved-files.json")} {
		if st, err := os.Stat(path); err != nil || st.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s: %v %v", path, st.Mode(), err)
		}
	}
}
