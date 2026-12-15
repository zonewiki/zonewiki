package web

import (
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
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
	wikitest.OnDiskOnly(t, "a page left uncommitted on disk, git's commits by hand and its reflog")
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	wk.Store.Cfg.Caps.History = true
	wk.Store.GitSetup()
	path := filepath.Join(wk.Store.Cfg.Data, "p.md")
	wikitest.WritePage(t, wk, "p.md")
	sv := web(wk) // what git said is kept by the server: one for every view
	view := func() (changed *changedView, commit *commitView, asked int64) {
		before := sv.changeLookups.Load()
		changed, commit = sv.lastChanged("p", path, "P")
		return changed, commit, sv.changeLookups.Load() - before
	}
	if changed, commit, asked := view(); changed == nil || commit == nil || commit.Filepath != "p.md" || asked != 1 {
		t.Fatalf("a new page, not committed: %v %v, asked %d", changed, commit, asked)
	}
	if _, commit, asked := view(); commit == nil || asked != 0 {
		t.Errorf("seen again: %v, asked %d", commit, asked)
	}
	wikitest.LandFiles(wk, "", "Add p", path)
	changed, commit, asked := view()
	if changed == nil || commit != nil || asked != 1 || !strings.HasPrefix(changed.At, wk.Store.Now().Format("2006-01-02 ")) || changed.Rel != "just now" {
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
	byHand := exec.Command("git", "commit", "-q", "-m", "by hand", "--", "p.md")
	byHand.Dir = wk.Store.Cfg.Data
	if out, err := byHand.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	if _, commit, asked := view(); commit != nil || asked != 1 {
		t.Errorf("after a commit by hand: %v, asked %d", commit, asked)
	}
	// A page git never saw, and no repository's reflog: asked each time.
	if changed, commit, _ := view(); changed == nil || commit != nil {
		t.Errorf("committed: %v %v", changed, commit)
	}
	if err := os.Remove(filepath.Join(wk.Store.Cfg.Data, ".git", "logs", "HEAD")); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, _, asked := view(); asked != 1 {
			t.Errorf("without a reflog: asked %d", asked)
		}
	}
}

// Showing a page's uncommitted change leaves git's index as it is, though
// the file's time on disk no longer matches it: written back, the index is
// locked meanwhile, and a commit beside it failed ("index.lock: File exists").
func TestDiffUncommittedTakesNoLock(t *testing.T) {
	wikitest.OnDiskOnly(t, "git's index and a file's mtime")
	wk := wikitest.New(t, nil)
	wk.Store.Cfg.Caps.History = true
	if err := wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(wk.Store.Cfg.Data, "p.md")
	wikitest.WritePage(t, wk, "p.md")
	if err := wikitest.LandFiles(wk, "", "Add p", path); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(wk.Store.Cfg.Data, ".git", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(gateSignedIn(t, wk))
	defer srv.Close()
	if resp, body := fetch(t, srv, "/diff-uncommitted/p"); resp.StatusCode != 200 || !strings.Contains(string(body), "(no changes)") {
		t.Fatalf("%d: %.300s", resp.StatusCode, body)
	}
	if after, _ := os.ReadFile(index); string(after) != string(before) {
		t.Error("the diff wrote git's index back")
	}
}

// A page's uncommitted change that git couldn't show is an error (500),
// not "(no changes)": a diff that failed, or a status that failed of a
// page git never saw, or a git diff --no-index of it that exited 1 with
// nothing to show. A page git never saw is shown whole (git diff
// --no-index exits 1 for a difference: an answer, not a failure).
func TestDiffUncommittedSaysWhenGitCant(t *testing.T) {
	wikitest.OnDiskOnly(t, "changes left uncommitted on disk, git's commands failing")
	wk := wikitest.New(t, nil)
	wk.Store.Cfg.Caps.History = true
	if err := wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(wk.Store.Cfg.Data, "p.md")
	wikitest.WritePage(t, wk, "p.md")
	if err := wikitest.LandFiles(wk, "", "Add p", path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# P\n\nChanged.\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	wikitest.WritePage(t, wk, "q.md")
	srv := httptest.NewServer(gateSignedIn(t, wk))
	defer srv.Close()
	if resp, body := fetch(t, srv, "/diff-uncommitted/q"); resp.StatusCode != 200 || strings.Contains(string(body), "(no changes)") {
		t.Errorf("never committed: %d: %.300s", resp.StatusCode, body)
	}
	for _, failing := range []struct{ sub, page string }{{"diff-files", "p"}, {"status", "q"}, {"--no-index", "q"}} {
		t.Run(failing.sub, func(t *testing.T) {
			wikitest.FailingGit(t, failing.sub)
			if resp, body := fetch(t, srv, "/diff-uncommitted/"+failing.page); resp.StatusCode != 500 {
				t.Errorf("%d: %.300s", resp.StatusCode, body)
			}
		})
	}
}
