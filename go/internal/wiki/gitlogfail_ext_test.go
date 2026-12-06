package wiki_test

import (
	"path/filepath"
	"testing"
	"zonewiki/internal/wiki/wikitest"
)

// A history git couldn't give is no history that is empty: a page's log
// whose rename git couldn't tell fails (it isn't cut short at the rename),
// and so does the wiki's log; a wiki with no commit yet has an empty one.
func TestAHistoryGitCantGiveFails(t *testing.T) {
	wk := wikitest.New(t, nil)
	wk.Cfg.GitEnabled = true
	if r := wk.RunGit("init", "-q"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	b := filepath.Join(wk.Cfg.Data, "b.md")
	if got, err := wk.GitLog(b, 0); len(got) != 0 || err != nil {
		t.Fatalf("no commit yet: %v %v", got, err)
	}
	if got, err := wk.GitLogAll("", nil, 10, nil, nil); len(got) != 0 || err != nil {
		t.Fatalf("no commit yet: %v %v", got, err)
	}
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	wikitest.WritePage(t, wk, "a.md")
	wk.GitCommit("", "Add a", filepath.Join(wk.Cfg.Data, "a.md"))
	if r := wk.RunGit("mv", "a.md", "b.md"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if r := wk.RunGit("commit", "-q", "-m", "Rename a"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if got := wikitest.Must(wk.GitLog(b, 0)); len(got) != 2 {
		t.Fatalf("across the rename: %d", len(got))
	}
	wikitest.FailingGit(t, "diff-tree")
	if got, err := wk.GitLog(b, 0); err == nil {
		t.Errorf("a rename git couldn't tell: %d versions, no error", len(got))
	}
	wikitest.FailingGit(t, "log")
	if got, err := wk.GitLogAll("", nil, 10, nil, nil); err == nil {
		t.Errorf("the wiki's log git couldn't give: %v, no error", got)
	}
}
