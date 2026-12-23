package store

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/storage"
)

// commitsUnborn takes every ref out of st's repository: HEAD names a
// branch with no commit, as in a repository just made.
func commitsUnborn(t *testing.T, st *Store) {
	t.Helper()
	for _, ref := range strings.Fields(gitStoreMain(st).RunGit("for-each-ref", "--format=%(refname)").Stdout) {
		if r := gitStoreMain(st).RunGit("update-ref", "-d", ref); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
	}
}

// Head: "" and no error in a repository with no commit at all; an error
// where HEAD is detached at a commit git can't find, though no ref is
// there.
func TestHeadWithoutACommit(t *testing.T) {
	t.Parallel()
	st, _ := deletedHistoryRepo(t)
	commitsUnborn(t, st)
	if sha, err := portHeadErr(st); sha != "" || err != nil {
		t.Errorf("a repository without a commit: %q %v", sha, err)
	}
	head := filepath.Join(gitStoreMain(st).dir(), ".git", "HEAD")
	if err := os.WriteFile(head, []byte(strings.Repeat("0123456789", 4)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if sha, err := portHeadErr(st); sha != "" || err == nil {
		t.Errorf("a detached HEAD at no commit: %q %v", sha, err)
	}
}

// History's Log from a commit up to another answers whether the first is
// in the second's history: no error where it is, ErrNoVersion where it
// isn't.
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
		a, b string
		is   bool
	}{{first, third, true}, {third, first, false}, {second, second, true}} {
		_, err := portChanges(st, storage.LogAsk{In: storage.Whole(), After: storage.Version(c.a), Upto: storage.Version(c.b), Max: 1})
		if is := err == nil; is != c.is || !is && !errors.Is(err, storage.ErrNoVersion) {
			t.Errorf("%.9s in %.9s's history: %v, want %v", c.a, c.b, err, c.is)
		}
	}
}

// The Log from a commit answers an error where git fails (here every
// git), never "no".
func TestCommitsRefuseWhereGitFails(t *testing.T) {
	st, g := deletedHistoryRepo(t)
	g.write(st, "a.md", "# A\n")
	head := commitsHead(t, st)
	deletedHistoryFailingGit(t, "merge-base", "ls-tree", "rev-list", "log", "cat-file")
	if _, err := portChanges(st, storage.LogAsk{In: storage.Whole(), After: storage.Version(head), Upto: storage.Version(head), Max: 1}); err == nil {
		t.Error("Log answered")
	}
}

// Log after a commit counts a commit that changed no file (an empty one, by
// hand or from a remote: git's log of everything lists it).
func TestCommittedSinceCountsAnEmptyCommit(t *testing.T) {
	t.Parallel()
	st, g := deletedHistoryRepo(t)
	g.write(st, "a.md", "# A\n")
	since := commitsHead(t, st)
	git := func(args ...string) {
		t.Helper()
		if r := gitStoreMain(st).RunGitEnv(time.Minute, "", nil, append([]string{"-c", "user.name=x", "-c", "user.email=x@zone"}, args...)...); r.Code != 0 {
			t.Fatalf("git %v: %s", args, r.Stderr)
		}
	}
	git("commit", "-q", "--allow-empty", "--author=mallory <mallory@zone>", "-m", "empty")
	if cs, err := portChanges(st, storage.LogAsk{In: storage.Whole(), After: storage.Version(since), Max: 1}); err != nil || len(cs) != 1 {
		t.Errorf("Log, an empty commit since: %v %v", cs, err)
	}
}

// NoRepository: a folder with no .git where GitSetup set none up has none;
// a .git that can't be looked at is an error; once GitSetup found
// the repository, a .git gone is no proof of none, for that folder only;
// noRepositoryOf answers for the folder it was bound to.
func TestNoRepositoryOnlyWhereNoneWasSetUp(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := startedStore(t, nil)
	st.Cfg.Caps.History = true
	if none, err := st.NoRepository(mainStore); !none || err != nil {
		t.Errorf("no .git, none set up: %v %v", none, err)
	}
	dotGit := filepath.Join(gitStoreMain(st).dir(), ".git")
	if err := os.Symlink(".git", dotGit); err != nil {
		t.Fatal(err)
	}
	if none, err := st.NoRepository(mainStore); none || err == nil {
		t.Errorf("a .git that can't be looked at: %v %v", none, err)
	}
	if err := os.Remove(dotGit); err != nil {
		t.Fatal(err)
	}
	// Made here, as GitSetup makes none in a space's folder: it finds it.
	if r := gitStoreMain(st).RunGitIn(time.Minute, "", "init", "-q"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dotGit, dotGit+"-away"); err != nil {
		t.Fatal(err)
	}
	if none, err := st.NoRepository(mainStore); none || err != nil {
		t.Errorf(".git gone after GitSetup: %v %v", none, err)
	}
	data := st.Cfg.Data
	bound := gitStoreMain(st).noRepositoryOf(gitStoreMain(st).dir())
	st.Cfg.Data = t.TempDir()
	if none, err := st.NoRepository(mainStore); !none || err != nil {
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

// Log after a version in a scope: whether a commit after one touched a
// folder; ErrNoVersion for a commit git doesn't have.
func TestCommittedSince(t *testing.T) {
	t.Parallel()
	st, shas := committedSinceRepo(t, "d/a.md", "e/b.md", "e/c.md")
	for _, c := range []struct {
		sha       string
		folders   []string
		committed bool
	}{
		{shas[0], []string{"d"}, false},
		{shas[0], []string{"e"}, true},
		{shas[0], []string{"d", "e"}, true},
		{shas[0], nil, true},
		{shas[2], []string{"e"}, false},
	} {
		scope := storage.Whole()
		if len(c.folders) > 0 {
			scope = storage.Under(c.folders...)
		}
		cs, err := portChanges(st, storage.LogAsk{In: scope, After: storage.Version(c.sha), Max: 1})
		if err != nil || (len(cs) > 0) != c.committed {
			t.Errorf("Log after %.9s in %v = %v %v", c.sha, c.folders, cs, err)
		}
	}
	if _, err := portChanges(st, storage.LogAsk{In: storage.Under("d"), After: storage.Version(strings.Repeat("0", 40)), Max: 1}); !errors.Is(err, storage.ErrNoVersion) {
		t.Errorf("a commit git hasn't: %v", err)
	}
}

// A merge-base that fails with exit 1 and says why (as git's "no" never
// does, and as gitrepo answers a git that couldn't start) isn't "not in
// that line": the Log from a commit says it couldn't, never ErrNoVersion,
// so no caller takes it as sure.
func TestLogAfterWithAMergeBaseFailingWithOneIsNoAnswer(t *testing.T) {
	st, g := deletedHistoryRepo(t)
	g.write(st, "a.md", "# A\n")
	first := commitsHead(t, st)
	g.write(st, "a.md", "# A\ntwo\n")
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
	if cs, err := portChanges(st, storage.LogAsk{In: storage.Whole(), After: storage.Version(first), Upto: storage.Version(head), Max: 1}); err == nil || errors.Is(err, storage.ErrNoVersion) {
		t.Errorf("a failing merge-base (exit 1, an error said) answered %v, %v as sure", cs, err)
	}
}
