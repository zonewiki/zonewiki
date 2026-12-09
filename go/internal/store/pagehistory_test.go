package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// pageHistoryRepo: a store with git on, its wiki a repository with its
// first commit, for the tests of a page's history (pagehistory.go).
func pageHistoryRepo(t *testing.T) *Store {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	st.Cfg.GitEnabled = true
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	return st
}

// pageHistoryWrite writes text to the file rel and, with a message,
// commits it; its commit's id ("" without a message).
func pageHistoryWrite(t *testing.T, st *Store, rel, text, message string) string {
	t.Helper()
	p := filepath.Join(st.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	if message == "" {
		return ""
	}
	if err := st.GitCommit("", message, p); err != nil {
		t.Fatal(err)
	}
	return pageHistoryHead(t, st)
}

// pageHistoryHead: the commit HEAD is at.
func pageHistoryHead(t *testing.T, st *Store) string {
	t.Helper()
	r := st.RunGit("rev-parse", "HEAD")
	if r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	return strings.TrimSpace(r.Stdout)
}

// pageHistoryRename renames the file from to to and commits it; the commit.
func pageHistoryRename(t *testing.T, st *Store, from, to string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(st.Cfg.Data, filepath.FromSlash(to))), 0o777); err != nil {
		t.Fatal(err)
	}
	if r := st.RunGit("mv", from, to); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if r := st.RunGit("commit", "-q", "-m", "Rename "+from); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	return pageHistoryHead(t, st)
}

// A file's log: newest first, what each commit did to it, at most max,
// from before a commit on; no rename followed.
func TestFileLogReadsOneFilesCommits(t *testing.T) {
	t.Parallel()
	st := pageHistoryRepo(t)
	first := pageHistoryWrite(t, st, "a.md", "# A\none\n", "Create a")
	second := pageHistoryWrite(t, st, "a.md", "# A\ntwo\nthree\n", "Update a")
	pageHistoryWrite(t, st, "b.md", "# B\n", "Create b")
	log, err := st.FileLog("", "a.md", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(log) != 2 || log[0].Sha != second || log[1].Sha != first {
		t.Fatalf("%+v", log)
	}
	if e := log[0]; e.Created || e.Added != 2 || e.Deleted != 1 || e.Msg != "Update a" || e.Path != "a.md" {
		t.Errorf("the update: %+v", e)
	}
	if e := log[1]; !e.Created || e.Added != 2 || e.Deleted != 0 {
		t.Errorf("the creation: %+v", e)
	}
	if log, err := st.FileLog("", "a.md", 1); err != nil || len(log) != 1 || log[0].Sha != second {
		t.Errorf("at most one: %+v %v", log, err)
	}
	if log, err := st.FileLog(second, "a.md", 0); err != nil || len(log) != 1 || log[0].Sha != first {
		t.Errorf("before the update: %+v %v", log, err)
	}
	moved := pageHistoryRename(t, st, "a.md", "c.md")
	if log, err := st.FileLog("", "c.md", 0); err != nil || len(log) != 1 || log[0].Sha != moved || !log[0].Created {
		t.Errorf("no rename followed: %+v %v", log, err)
	}
}

// A log git couldn't give is an error, not a file without commits; and a
// before that isn't a commit's id is refused before git is asked.
func TestFileLogSaysWhenGitCant(t *testing.T) {
	t.Parallel()
	st := pageHistoryRepo(t)
	pageHistoryWrite(t, st, "a.md", "# A\n", "Create a")
	if _, err := st.FileLog("--all", "a.md", 0); err == nil || !strings.Contains(err.Error(), "not a commit") {
		t.Errorf("an option as the commit: %v", err)
	}
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, ".git", "HEAD"), []byte("garbage\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if log, err := st.FileLog("", "a.md", 0); err == nil {
		t.Errorf("a broken repository: %+v", log)
	}
}

// What commits renamed, old → new, from one git; a commit that renamed
// nothing has none, and what isn't a commit's id isn't asked.
func TestCommitsRenamesOfSeveralCommits(t *testing.T) {
	t.Parallel()
	st := pageHistoryRepo(t)
	created := pageHistoryWrite(t, st, "a.md", "# A\nsome text to find again\n", "Create a")
	moved := pageHistoryRename(t, st, "a.md", "b/a.md")
	got := st.CommitsRenames([]string{created, moved, "--all"})
	want := map[string]map[string]string{moved: {"a.md": "b/a.md"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
	if got := st.CommitsRenames(nil); len(got) != 0 {
		t.Errorf("none asked: %v", got)
	}
}

// A page's uncommitted change as a patch: all of a file git never saw, a
// committed file's change, none for a file as committed.
func TestUncommittedDiffOfAPage(t *testing.T) {
	t.Parallel()
	st := pageHistoryRepo(t)
	path := filepath.Join(st.Cfg.Data, "a.md")
	pageHistoryWrite(t, st, "a.md", "# A\nnew\n", "")
	if d := st.UncommittedDiff(path); !strings.Contains(d, "+# A\n+new") {
		t.Errorf("never committed: %q", d)
	}
	pageHistoryWrite(t, st, "a.md", "# A\nnew\n", "Create a")
	if d := st.UncommittedDiff(path); d != "" {
		t.Errorf("as committed: %q", d)
	}
	pageHistoryWrite(t, st, "a.md", "# A\nchanged\n", "")
	if d := st.UncommittedDiff(path); !strings.Contains(d, "-new\n+changed") {
		t.Errorf("changed: %q", d)
	}
}

// Whether a page's file is uncommitted, and else when it was committed
// last under its name.
func TestPageChangeOfAPage(t *testing.T) {
	t.Parallel()
	st := pageHistoryRepo(t)
	path := filepath.Join(st.Cfg.Data, "a.md")
	pageHistoryWrite(t, st, "a.md", "# A\n", "")
	if dirty, at := st.PageChange("a.md", path); !dirty || !at.IsZero() {
		t.Errorf("never committed: %v %v", dirty, at)
	}
	pageHistoryWrite(t, st, "a.md", "# A\n", "Create a")
	if dirty, at := st.PageChange("a.md", path); dirty || at.IsZero() {
		t.Errorf("committed: %v %v", dirty, at)
	}
	pageHistoryWrite(t, st, "a.md", "# A\nmore\n", "")
	if dirty, _ := st.PageChange("a.md", path); !dirty {
		t.Error("changed: not dirty")
	}
	if dirty, at := st.PageChange("b.md", filepath.Join(st.Cfg.Data, "b.md")); dirty || !at.IsZero() {
		t.Errorf("no such file: %v %v", dirty, at)
	}
}
