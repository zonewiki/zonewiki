package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// commitsHead: the commit HEAD is at, failing the test where Head can't
// say.
func commitsHead(t *testing.T, st *Store) string {
	t.Helper()
	sha, ok := st.Head()
	if !ok {
		t.Fatal("Head couldn't say")
	}
	return sha
}

// commitsUnborn takes every ref out of st's repository: HEAD names a
// branch with no commit, as in a repository just made.
func commitsUnborn(t *testing.T, st *Store) {
	t.Helper()
	for _, ref := range strings.Fields(st.RunGit("for-each-ref", "--format=%(refname)").Stdout) {
		if r := st.RunGit("update-ref", "-d", ref); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
	}
}

// Head: "" and ok in a repository with no commit at all; ok false where
// HEAD is detached at a commit git can't find, though no ref is there.
func TestHeadWithoutACommit(t *testing.T) {
	t.Parallel()
	st, _ := deletedHistoryRepo(t)
	commitsUnborn(t, st)
	if sha, ok := st.Head(); sha != "" || !ok {
		t.Errorf("a repository without a commit: %q %v", sha, ok)
	}
	head := filepath.Join(st.Cfg.Data, ".git", "HEAD")
	if err := os.WriteFile(head, []byte(strings.Repeat("0123456789", 4)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if sha, ok := st.Head(); sha != "" || ok {
		t.Errorf("a detached HEAD at no commit: %q %v", sha, ok)
	}
}

// IsAncestor answers of a short history, a commit's id whole, or its
// start; a rev that is none of these (an option, a range) isn't handed to
// git: ok false.
func TestCommitsAnswer(t *testing.T) {
	t.Parallel()
	st, g := deletedHistoryRepo(t)
	g.write(st, "d/a.md", "# A\n")
	first := commitsHead(t, st)
	g.write(st, "b.md", "# B\n")
	second := commitsHead(t, st)
	g.remove(st, "d/a.md")
	third := commitsHead(t, st)
	for _, c := range []struct {
		a, b   string
		is, ok bool
	}{{first, third, true, true}, {third, first, false, true}, {second[:7], second, true, true}, {"--all", third, false, false}, {first, first + ".." + third, false, false}} {
		if is, ok := st.IsAncestor(c.a, c.b); is != c.is || ok != c.ok {
			t.Errorf("IsAncestor(%.9s, %.9s) = %v %v", c.a, c.b, is, ok)
		}
	}
}

// A commit id of SHA-256's length passes commitRev, as one of SHA-1's.
func TestCommitRevTakesBothLengths(t *testing.T) {
	t.Parallel()
	for rev, want := range map[string]bool{strings.Repeat("a", 64): true, strings.Repeat("a", 64) + "^": true, strings.Repeat("a", 40): true,
		"abc1234": true, "HEAD": true, "abc123": false, strings.Repeat("a", 65): false, "HEAD^": false, "-a": false, "ABC1234": false, "a..b": false} {
		if commitRev(rev) != want {
			t.Errorf("commitRev(%q) = %v", rev, !want)
		}
	}
}

// IsAncestor answers ok false where git fails (here every git), never
// "no".
func TestCommitsRefuseWhereGitFails(t *testing.T) {
	st, g := deletedHistoryRepo(t)
	g.write(st, "a.md", "# A\n")
	head := commitsHead(t, st)
	deletedHistoryFailingGit(t, "merge-base", "ls-tree", "rev-list", "log", "cat-file")
	if _, ok := st.IsAncestor(head, head); ok {
		t.Error("IsAncestor answered")
	}
}

// A merge-base that fails with exit 1 and says why (as git's "no" never
// does, and as gitrepo answers a git that couldn't start) isn't "a is not
// b's ancestor": IsAncestor can't say, so no caller caches it as sure.
func TestIsAncestorFailingWithOneIsNoAnswer(t *testing.T) {
	st, g := deletedHistoryRepo(t)
	g.write(st, "a.md", "# A\n")
	head := commitsHead(t, st)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nfor a in \"$@\"; do case \"$a\" in merge-base) echo 'fatal: failing on purpose' >&2; exit 1;; esac; done\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if is, ok := st.IsAncestor(head, head); ok {
		t.Errorf("a failing merge-base (exit 1, an error said) answered %v as sure", is)
	}
}

// A .git that can't be looked at (a link to itself: ELOOP) is no wiki
// without a repository: LogError says git couldn't answer.
func TestLogErrorWhereGitFolderCantBeRead(t *testing.T) {
	t.Parallel()
	st, g := deletedHistoryRepo(t)
	g.write(st, "a.md", "# A\n")
	dotGit := filepath.Join(st.Cfg.Data, ".git")
	if err := os.Rename(dotGit, dotGit+"-away"); err != nil || os.Symlink(".git", dotGit) != nil {
		t.Fatal("the link")
	}
	if err := st.LogError(GitResult{Code: 128, Stderr: "fatal"}, "log"); err == nil {
		t.Error("LogError: no error")
	}
}

// A .git that is a link to nothing (a volume gone while Zonewiki runs) is
// no wiki without a repository either: LogError says git couldn't
// answer.
func TestLogErrorWhereGitFolderLinksToNothing(t *testing.T) {
	t.Parallel()
	st, g := deletedHistoryRepo(t)
	g.write(st, "a.md", "# A\n")
	dotGit := filepath.Join(st.Cfg.Data, ".git")
	if err := os.Rename(dotGit, dotGit+"-away"); err != nil || os.Symlink("gone", dotGit) != nil {
		t.Fatal("the link")
	}
	if err := st.LogError(GitResult{Code: 128, Stderr: "fatal"}, "log"); err == nil {
		t.Error("LogError: no error")
	}
}

// CommittedSince counts a commit that changed no file (an empty one, by
// hand or from a remote: git's log of everything lists it).
func TestCommittedSinceCountsAnEmptyCommit(t *testing.T) {
	t.Parallel()
	st, g := deletedHistoryRepo(t)
	g.write(st, "a.md", "# A\n")
	since := commitsHead(t, st)
	git := func(args ...string) {
		t.Helper()
		if r := st.RunGitEnv(time.Minute, "", nil, append([]string{"-c", "user.name=x", "-c", "user.email=x@zone"}, args...)...); r.Code != 0 {
			t.Fatalf("git %v: %s", args, r.Stderr)
		}
	}
	git("commit", "-q", "--allow-empty", "--author=mallory <mallory@zone>", "-m", "empty")
	if committed, ok := st.CommittedSince(since); !ok || !committed {
		t.Errorf("CommittedSince, an empty commit since: %v %v", committed, ok)
	}
}

// NoRepository: a folder with no .git where GitSetup set none up has none;
// a .git that can't be looked at is an error; once GitSetup found or made
// the repository, a .git gone is no proof of none, for that folder only;
// noRepositoryOf answers for the folder it was bound to.
func TestNoRepositoryOnlyWhereNoneWasSetUp(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	st.Cfg.Caps.History = true
	if none, err := st.NoRepository(); !none || err != nil {
		t.Errorf("no .git, none set up: %v %v", none, err)
	}
	dotGit := filepath.Join(st.Cfg.Data, ".git")
	if err := os.Symlink(".git", dotGit); err != nil {
		t.Fatal(err)
	}
	if none, err := st.NoRepository(); none || err == nil {
		t.Errorf("a .git that can't be looked at: %v %v", none, err)
	}
	if err := os.Remove(dotGit); err != nil {
		t.Fatal(err)
	}
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dotGit, dotGit+"-away"); err != nil {
		t.Fatal(err)
	}
	if none, err := st.NoRepository(); none || err != nil {
		t.Errorf(".git gone after GitSetup: %v %v", none, err)
	}
	data := st.Cfg.Data
	bound := st.repoOf("").noRepositoryOf(data)
	st.Cfg.Data = t.TempDir()
	if none, err := st.NoRepository(); !none || err != nil {
		t.Errorf("another folder, none set up there: %v %v", none, err)
	}
	// The hook the git store is opened with stays bound to its own folder.
	if none, err := bound(); none || err != nil {
		t.Errorf("bound to the folder set up, after Cfg.Data moved: %v %v", none, err)
	}
	st.Cfg.Data = data
}

// committedSinceRepo: a wiki with git, and its commit after each of the
// files written (each a commit of its own).
func committedSinceRepo(t *testing.T, rels ...string) (*Store, []string) {
	t.Helper()
	st, g := deletedHistoryRepo(t)
	var shas []string
	for i, rel := range rels {
		g.write(st, rel, "# "+rel+" "+Itoa(i)+"\n")
		shas = append(shas, commitsHead(t, st))
	}
	return st, shas
}

// CommittedSince: whether a commit after one touched a folder; ok false
// for a commit git doesn't have, or a rev that is none.
func TestCommittedSince(t *testing.T) {
	t.Parallel()
	st, shas := committedSinceRepo(t, "d/a.md", "e/b.md", "e/c.md")
	for _, c := range []struct {
		sha           string
		folders       []string
		committed, ok bool
	}{
		{shas[0], []string{"d"}, false, true},
		{shas[0], []string{"e"}, true, true},
		{shas[0], []string{"d", "e"}, true, true},
		{shas[0], nil, true, true},
		{shas[2], []string{"e"}, false, true},
		{shas[0][:7] + "^", []string{"d"}, true, true},
		{strings.Repeat("0", 40), []string{"d"}, false, false},
		{"--all", []string{"d"}, false, false},
	} {
		if committed, ok := st.CommittedSince(c.sha, c.folders...); committed != c.committed || ok != c.ok {
			t.Errorf("CommittedSince(%.9s, %v) = %v %v", c.sha, c.folders, committed, ok)
		}
	}
}
