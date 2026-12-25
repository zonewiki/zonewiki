package content

import (
	"os/exec"
	"path/filepath"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/store/storetest"
)

// A history git couldn't give is no history that is empty: a page's log
// whose rename git couldn't tell fails (it isn't cut short at the rename),
// and so does the wiki's log; a wiki with no commit yet has an empty one.
func TestAHistoryGitCantGiveFails(t *testing.T) {
	storeOnDiskOnly(t, "git mv, git diff-tree and git log failing: only git has them")
	cn := testContent(t, nil)
	cn.Cfg.Caps.History = true
	if out, err := gitLogFailGit(cn, "init", "-q"); err != nil { // main's repository with no commit yet: GitOn makes one
		t.Fatal(err, out)
	}
	b := filepath.Join(cn.Cfg.Data, "main/b.md")
	if got, err := cn.GitLog(b, 0); len(got) != 0 || err != nil {
		t.Fatalf("no commit yet: %v %v", got, err)
	}
	if got, err := cn.changesLog("", nil, []string{""}, 10, nil, nil); len(got) != 0 || err != nil {
		t.Fatalf("no commit yet: %v %v", got, err)
	}
	if err := cn.GitSetup(); err != nil {
		t.Fatal(err)
	}
	accesstest.WritePage(t, cn.Access, "main/a.md")
	accesstest.Commit(t, cn.Access, "", "Add a", filepath.Join(cn.Cfg.Data, "main/a.md"))
	storetest.GitIn(t, cn.Store, "main", "mv", "a.md", "b.md")
	if r := storetest.GitIn(t, cn.Store, "main", "commit", "-q", "-m", "Rename a"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if got := plaintest.Must(cn.GitLog(b, 0)); len(got) != 2 {
		t.Fatalf("across the rename: %d", len(got))
	}
	plaintest.FailingGit(t, "diff-tree")
	if got, err := cn.GitLog(b, 0); err == nil {
		t.Errorf("a rename git couldn't tell: %d versions, no error", len(got))
	}
	plaintest.FailingGit(t, "log")
	if got, err := cn.changesLog("", nil, []string{""}, 10, nil, nil); err == nil {
		t.Errorf("the wiki's log git couldn't give: %v, no error", got)
	}
}

// gitLogFailGit: git run by hand in the main space's folder, which holds
// no repository yet (storetest.GitIn wants one).
func gitLogFailGit(cn *Content, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = filepath.Join(cn.Cfg.Data, "main")
	out, err := cmd.CombinedOutput()
	return string(out), err
}
