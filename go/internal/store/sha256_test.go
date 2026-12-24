package store

import (
	"os/exec"
	"strings"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// sha256Repo: a wiki with git whose main/ is a repository that names its objects by
// SHA-256 (64 hex digits), and its storeGitWrites.
func sha256Repo(t *testing.T) (*Store, storeGitWrites) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := startedStore(t, nil)
	st.Cfg.Caps.History = true
	if r := gitStoreMain(st).RunGit("init", "-q", "--object-format=sha256"); r.Code != 0 {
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
	h, ctx, cancel, err := portHistory(st)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	var gone []string
	if err := h.Deleted(ctx, storage.DeletedAsk{In: storage.Whole()}, func(rm storage.Removal) bool { gone = append(gone, rm.Rel); return true }); err != nil || len(gone) != 1 || gone[0] != "a.md" {
		t.Errorf("Deleted: %q %v, want a.md", gone, err)
	}
	if log, err := portChanges(st, storage.LogAsk{Rel: "a.md", Before: storage.Version(head)}); err != nil || len(log) != 2 {
		t.Errorf("Log of a.md before the deletion: %+v %v", log, err)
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
