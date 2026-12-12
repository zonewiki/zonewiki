package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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

// IsAncestor, Parents and HasFile answer of a short history,
// a commit's id whole, its start or its first parent ("^"); a rev that
// is none of these (an option, a range) isn't handed to git: ok false.
func TestCommitsAnswer(t *testing.T) {
	t.Parallel()
	st, g := deletedHistoryRepo(t)
	root := commitsHead(t, st)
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
	if ps, ok := st.Parents(root); len(ps) != 0 || !ok {
		t.Errorf("the root commit's parents: %v %v", ps, ok)
	}
	if ps, ok := st.Parents(third); !slices.Equal(ps, []string{second}) || !ok {
		t.Errorf("the third commit's parents: %v %v", ps, ok)
	}
	if ps, ok := st.Parents("-p"); ps != nil || ok {
		t.Errorf("an option's parents: %v %v", ps, ok)
	}
	for _, c := range []struct {
		at, rel string
		has, ok bool
	}{{first, "d/a.md", true, true}, {third, "d/a.md", false, true}, {third + "^", "d/a.md", true, true}, {third, "D/A.md", false, true}, {"HEAD", "b.md", true, true}, {"-r", "b.md", false, false}} {
		if has, ok := st.HasFile(c.at, c.rel); has != c.has || ok != c.ok {
			t.Errorf("HasFile(%.9s, %s) = %v %v", c.at, c.rel, has, ok)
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

// IsAncestor, HasFile and Parents answer ok false where git
// fails (here every git), never "no".
func TestCommitsRefuseWhereGitFails(t *testing.T) {
	st, g := deletedHistoryRepo(t)
	g.write(st, "a.md", "# A\n")
	head := commitsHead(t, st)
	deletedHistoryFailingGit(t, "merge-base", "ls-tree", "rev-list", "log", "cat-file")
	if _, ok := st.IsAncestor(head, head); ok {
		t.Error("IsAncestor answered")
	}
	if _, ok := st.HasFile(head, "a.md"); ok {
		t.Error("HasFile answered")
	}
	if _, ok := st.Parents(head); ok {
		t.Error("Parents answered")
	}
	if found, err := st.HasCommit(""); found || err == nil {
		t.Errorf("HasCommit: %v %v", found, err)
	}
}

// HasCommit finds a commit by its author, or one in a folder in any case
// (the folder's name literal: "*" is no pattern); none without a
// repository or without a commit, with no error.
func TestHasCommit(t *testing.T) {
	t.Parallel()
	st, _ := deletedHistoryRepo(t)
	commitsUnborn(t, st)
	if found, err := st.HasCommit("", "Dev"); found || err != nil {
		t.Errorf("no commit yet: %v %v", found, err)
	}
	p := filepath.Join(st.Cfg.Data, "spaces", "dev", "x.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil || os.WriteFile(p, []byte("# X\n"), 0o666) != nil {
		t.Fatal("the page")
	}
	if err := st.GitCommit("alice", "Save x", p); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		user    string
		folders []string
		want    bool
	}{{"alice", nil, true}, {"bob", nil, false}, {"", []string{"Spaces/DEV"}, true}, {"", []string{"spaces/*"}, false}, {"", []string{"spaces/ops", "spaces/dev"}, true}, {"", []string{"spaces/de"}, false}} {
		if found, err := st.HasCommit(c.user, c.folders...); found != c.want || err != nil {
			t.Errorf("HasCommit(%q, %q) = %v %v", c.user, c.folders, found, err)
		}
	}
	// A user who committed only as Zonewiki wrote it from 2026-10-27 to
	// 10-31 (name@leaf) has commits too; one by hand elsewhere doesn't.
	for _, author := range []string{"carol <carol@leaf>", "dave <dave@example.org>"} {
		if r := st.RunGit("commit", "-q", "--allow-empty", "-m", "Save y", "--author="+author); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
	}
	if found, err := st.HasCommit("carol"); !found || err != nil {
		t.Errorf("carol@leaf's commit: %v %v", found, err)
	}
	if found, err := st.HasCommit("dave"); found || err != nil {
		t.Errorf("dave's commit by hand: %v %v", found, err)
	}
	if err := os.RemoveAll(filepath.Join(st.Cfg.Data, ".git")); err != nil {
		t.Fatal(err)
	}
	if found, err := st.HasCommit("alice"); found || err != nil {
		t.Errorf("no repository: %v %v", found, err)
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
// without a repository: HasCommit and LogError say git couldn't answer.
func TestHasCommitWhereGitFolderCantBeRead(t *testing.T) {
	t.Parallel()
	st, g := deletedHistoryRepo(t)
	g.write(st, "a.md", "# A\n")
	dotGit := filepath.Join(st.Cfg.Data, ".git")
	if err := os.Rename(dotGit, dotGit+"-away"); err != nil || os.Symlink(".git", dotGit) != nil {
		t.Fatal("the link")
	}
	if found, err := st.HasCommit(""); found || err == nil {
		t.Errorf("HasCommit: %v %v", found, err)
	}
	if err := st.LogError(GitResult{Code: 128, Stderr: "fatal"}, "log"); err == nil {
		t.Error("LogError: no error")
	}
}

// A .git that is a link to nothing (a volume gone while Zonewiki runs) is
// no wiki without a repository either: HasCommit and LogError say git
// couldn't answer.
func TestHasCommitWhereGitFolderLinksToNothing(t *testing.T) {
	t.Parallel()
	st, g := deletedHistoryRepo(t)
	g.write(st, "a.md", "# A\n")
	dotGit := filepath.Join(st.Cfg.Data, ".git")
	if err := os.Rename(dotGit, dotGit+"-away"); err != nil || os.Symlink("gone", dotGit) != nil {
		t.Fatal("the link")
	}
	if found, err := st.HasCommit(""); found || err == nil {
		t.Errorf("HasCommit: %v %v", found, err)
	}
	if err := st.LogError(GitResult{Code: 128, Stderr: "fatal"}, "log"); err == nil {
		t.Error("LogError: no error")
	}
}

// HasCommit counts a user's commit that changed no file (an empty one, by
// hand or from a remote: git's log of everything lists it) where no folder
// is asked, and with folders a file at a folder's own name, in any case,
// as git's pathspec matched it; never "no past" for either.
func TestHasCommitCountsAnEmptyCommitAndAFileAtAFoldersName(t *testing.T) {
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
	if found, err := st.HasCommit("mallory"); err != nil || !found {
		t.Errorf("HasCommit(mallory), an empty commit: %v %v", found, err)
	}
	if committed, ok := st.CommittedSince(since); !ok || !committed {
		t.Errorf("CommittedSince, an empty commit since: %v %v", committed, ok)
	}
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, "Users"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "Users")
	git("commit", "-q", "--author=eve <eve@zone>", "-m", "a file")
	for folders, want := range map[string]bool{"users": true, "users/eve": false, "user": false} {
		if found, err := st.HasCommit("", folders); err != nil || found != want {
			t.Errorf("HasCommit of %s: %v %v, want %v", folders, found, err, want)
		}
	}
}
