package content

import (
	"path/filepath"
	"testing"
)

// A history git couldn't give is no history that is empty: a page's log
// whose rename git couldn't tell fails (it isn't cut short at the rename),
// and so does the wiki's log; a wiki with no commit yet has an empty one.
func TestAHistoryGitCantGiveFails(t *testing.T) {
	storeOnDiskOnly(t, "git mv, git diff-tree and git log failing: only git has them")
	cn := testContent(t, nil)
	cn.Cfg.Caps.History = true
	if r := cn.RunGit("init", "-q"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	b := filepath.Join(cn.Cfg.Data, "b.md")
	if got, err := cn.GitLog(b, 0); len(got) != 0 || err != nil {
		t.Fatalf("no commit yet: %v %v", got, err)
	}
	if got, err := cn.changesLog("", nil, 10, nil, nil); len(got) != 0 || err != nil {
		t.Fatalf("no commit yet: %v %v", got, err)
	}
	if err := cn.GitSetup(); err != nil {
		t.Fatal(err)
	}
	writeTestPage(t, cn, "main/a.md")
	storeCommit(t, cn, "", "Add a", filepath.Join(cn.Cfg.Data, "main/a.md"))
	if r := cn.RunGit("mv", "a.md", "b.md"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if r := cn.RunGit("commit", "-q", "-m", "Rename a"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if got := must(cn.GitLog(b, 0)); len(got) != 2 {
		t.Fatalf("across the rename: %d", len(got))
	}
	failingGit(t, "diff-tree")
	if got, err := cn.GitLog(b, 0); err == nil {
		t.Errorf("a rename git couldn't tell: %d versions, no error", len(got))
	}
	failingGit(t, "log")
	if got, err := cn.changesLog("", nil, 10, nil, nil); err == nil {
		t.Errorf("the wiki's log git couldn't give: %v, no error", got)
	}
}
