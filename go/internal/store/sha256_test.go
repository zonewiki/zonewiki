package store

import (
	"os/exec"
	"strings"
	"testing"
	"zonewiki/internal/history"
)

// sha256Repo: a wiki with git whose repository names its objects by
// SHA-256 (64 hex digits), and its storeGitWrites.
func sha256Repo(t *testing.T) (*Store, storeGitWrites) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	st.Cfg.GitEnabled = true
	if r := st.RunGit("init", "-q", "--object-format=sha256"); r.Code != 0 {
		t.Skip("no SHA-256 repositories here: ", r.Stderr)
	}
	st.SetCommitter()
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	return st, storeGitWrites{t}
}

// A SHA-256 wiki's commit ids (64 hex digits) are commits to the history's
// operations as SHA-1's are: Deleted Pages, a page's log before a
// commit, a version's commit; anything not hex still isn't (an option, a
// range, HEAD, upper case, more than 64 digits).
func TestSHA256CommitIDsAreCommits(t *testing.T) {
	t.Parallel()
	st, g := sha256Repo(t)
	g.write(st, "a.md", "# A\n")
	g.write(st, "a.md", "# A\nmore\n")
	g.remove(st, "a.md")
	head := commitsHead(t, st)
	if len(head) != 64 {
		t.Fatalf("head %q: not SHA-256", head)
	}
	if _, rs, ok := st.RemovalsSince("", head); !ok || len(rs) == 0 || rs[0].Path != "a.md" {
		t.Errorf("RemovalsSince: %+v %v", rs, ok)
	}
	if log, err := st.FileLog(head, "a.md", 0); err != nil || len(log) != 2 {
		t.Errorf("FileLog before the deletion: %+v %v", log, err)
	}
	if sha, _, ok := st.CommitOf(head); !ok || sha != head {
		t.Errorf("CommitOf: %q %v", sha, ok)
	}
	if sha, _, ok := st.CommitOf(head[:12]); !ok || sha != head {
		t.Errorf("CommitOf its start: %q %v", sha, ok)
	}
	for _, s := range []string{head, head[:7], strings.Repeat("0", 40)} {
		if !history.ShaRE.MatchString(s) {
			t.Errorf("%q is no commit id", s)
		}
	}
	for _, s := range []string{"", "abcdef", head + "0", strings.ToUpper(head), "--all", "HEAD", head[:7] + ".." + head[:8], head[:7] + "^", "-" + head[:7], head[:7] + "\n"} {
		if history.ShaRE.MatchString(s) {
			t.Errorf("%q taken for a commit id", s)
		}
	}
}
