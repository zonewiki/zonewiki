package store

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// textGitRepo: a store with git on, its wiki a repository with its first
// commit, for the tests of textgit.go.
func textGitRepo(t *testing.T) *Store {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	st.Cfg.Caps.History = true
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	return st
}

// textGitWrite writes text to the file rel in st's wiki.
func textGitWrite(t *testing.T, st *Store, rel, text string) {
	t.Helper()
	p := filepath.Join(st.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
}

// GitMerge merges line by line; where both changed a line, with markers.
func TestGitMergeCleanAndNot(t *testing.T) {
	t.Parallel()
	st := textGitRepo(t)
	if got, clean, err := st.GitMerge("A\nb\nc\nd\n", "a\nb\nc\nd\n", "a\nb\nc\nD\n", "bob"); err != nil || !clean || got != "A\nb\nc\nD\n" {
		t.Errorf("%q %v %v", got, clean, err)
	}
	got, clean, err := st.GitMerge("x\n", "a\n", "y\n", "bob")
	if err != nil || clean || !strings.Contains(got, "<<<<<<< yours") || !strings.Contains(got, ">>>>>>> bob") {
		t.Errorf("%q %v %v", got, clean, err)
	}
}

// The git side is the store's storage.Merger and storage.Remote, asked
// as of any store: its merge is GitMerge's, and pointRemote points origin
// at git-remote (added, then its url set), with git alone; Point says
// git's words where it can't.
func TestGitSideMergesAndPointsTheRemote(t *testing.T) {
	st := textGitRepo(t)
	st.Cfg.Caps = gitCaps(true) // with git: it takes git-remote (Caps.Remote)
	m, ok := storage.MergerOf(st.Side())
	if !ok {
		t.Fatal("the git side has no merge")
	}
	if got, clean, err := m.Merge(context.Background(), "A\nb\nc\nd\n", "a\nb\nc\nd\n", "a\nb\nc\nD\n", "bob"); err != nil || !clean || got != "A\nb\nc\nD\n" {
		t.Errorf("merged %q %v %v", got, clean, err)
	}
	origin := func() string { return strings.TrimSpace(st.RunGit("remote", "get-url", "origin").Stdout) }
	remote := func(url string) {
		s := *st.Current.Load()
		s.GitRemote = url
		st.Current.Store(&s)
		st.pointRemote()
	}
	remote("https://example.org/one.git")
	remote("https://example.org/two.git")
	if got := origin(); got != "https://example.org/two.git" {
		t.Errorf("origin %q after two settings, want the second", got)
	}
	st.Cfg.Caps = gitCaps(false)
	remote("https://example.org/three.git")
	if got := origin(); got != "https://example.org/two.git" {
		t.Errorf("origin %q without git, want it left", got)
	}
	plain := testStore(t, nil)
	r, ok := storage.RemoteOf(plain.Side())
	if !ok {
		t.Fatal("the git side has no remote")
	}
	if err := r.Point(context.Background(), "https://example.org/one.git"); err == nil {
		t.Error("pointed a folder with no repository")
	}
}

// TrackedFiles: those of the files git tracks; an error where git fails.
func TestTrackedFilesOfSome(t *testing.T) {
	st := textGitRepo(t)
	textGitWrite(t, st, "a.md", "a\n")
	textGitWrite(t, st, "b.md", "b\n")
	if err := st.GitCommit("", "A", filepath.Join(st.Cfg.Data, "a.md")); err != nil {
		t.Fatal(err)
	}
	if got, err := st.TrackedFiles([]string{"a.md", "b.md", "c.md"}); err != nil || !reflect.DeepEqual(got, map[string]bool{"a.md": true}) {
		t.Errorf("%v %v", got, err)
	}
	deletedHistoryFailingGit(t, "ls-files")
	if got, err := st.TrackedFiles([]string{"a.md"}); err == nil {
		t.Errorf("git failed: %v, no error", got)
	}
}
