package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// Only what comes before the first @@ is a header: a removed line "-- x"
// reads "--- x" in the diff and stays.
func TestDiffLines(t *testing.T) {
	if diffLines("") != nil {
		t.Error("an empty diff has lines")
	}
	got := diffLines("diff --git a/x b/x\nindex 1..2 100644\n--- a/x\n+++ b/x\n@@ -1,2 +1,2 @@\n context\n--- x\n+++ y")
	want := []diffLine{{"diff-hunk", "⋯"}, {"diff-ctx", " context"}, {"diff-del", "--- x"}, {"diff-add", "+++ y"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

// A page view asks git about a page once, and again only after the page's
// file or the repository changed: Zonewiki's own commit, a change on disk, a
// commit made in a terminal.
func TestLastChangedAsksGitOnce(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	path := filepath.Join(wk.Cfg.Data, "p.md")
	writeTestPage(t, wk, "p.md")
	view := func() (changed *changedView, commit *commitView, asked int64) {
		before := wk.ChangeLookups.Load()
		changed, commit = web(wk).lastChanged("p", path, "P")
		return changed, commit, wk.ChangeLookups.Load() - before
	}
	if changed, commit, asked := view(); changed == nil || commit == nil || commit.Filepath != "p.md" || asked != 1 {
		t.Fatalf("a new page, not committed: %v %v, asked %d", changed, commit, asked)
	}
	if _, commit, asked := view(); commit == nil || asked != 0 {
		t.Errorf("seen again: %v, asked %d", commit, asked)
	}
	wk.GitCommit("", "Add p", path)
	changed, commit, asked := view()
	if changed == nil || commit != nil || asked != 1 || !strings.HasPrefix(changed.At, wk.Now().Format("2006-01-02 ")) || changed.Rel != "just now" {
		t.Fatalf("after Zonewiki's commit: %+v %v, asked %d", changed, commit, asked)
	}
	for range 3 {
		if _, commit, asked := view(); commit != nil || asked != 0 {
			t.Errorf("committed, seen again: %v, asked %d", commit, asked)
		}
	}
	// A change on disk, as from an editor: another size.
	if err := os.WriteFile(path, []byte("# P\n\nMore.\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, commit, asked := view(); commit == nil || asked != 1 {
		t.Errorf("after a change on disk: %v, asked %d", commit, asked)
	}
	// A commit made in a terminal, not by Zonewiki.
	if r := wk.RunGit("commit", "-q", "-m", "by hand", "--", "p.md"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if _, commit, asked := view(); commit != nil || asked != 1 {
		t.Errorf("after a commit by hand: %v, asked %d", commit, asked)
	}
	// A page git never saw, and no repository's reflog: asked each time.
	if changed, commit, _ := view(); changed == nil || commit != nil {
		t.Errorf("committed: %v %v", changed, commit)
	}
	if err := os.Remove(filepath.Join(wk.Cfg.Data, ".git", "logs", "HEAD")); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, _, asked := view(); asked != 1 {
			t.Errorf("without a reflog: asked %d", asked)
		}
	}
}

func writeTestPage(t *testing.T, wk *wiki.Wiki, rel string) {
	t.Helper()
	p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("# P\n"), 0o666); err != nil {
		t.Fatal(err)
	}
}
