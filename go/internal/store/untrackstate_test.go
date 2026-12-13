package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/history"
	"zonewiki/internal/pagefiles"
)

// trackedStateStore: a wiki with git whose .zone/config and .zone/secret_key
// git tracks, in a commit by hand as an early build made it, beside a page
// whose name begins with .zone and a file in .zonefoo/; uncommitted: an
// edit of index.md, and a page staged by hand.
func trackedStateStore(t *testing.T) *Store {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, map[string]string{"index": "# Home\n", ".zone-notes": "# Notes\n"})
	st.Cfg.Caps.History = true
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	history.ExcludeState(st.Cfg.Data)
	for rel, text := range map[string]string{".zone/config": "[user alice]\npassword = hash\n", ".zone/secret_key": "key", ".zonefoo/x.md": "# X\n"} {
		writeRel(t, st, rel, text)
	}
	gitIn(t, st, "add", "-f", ".zone/config", ".zone/secret_key", ".zonefoo/x.md", ".zone-notes.md")
	gitIn(t, st, "commit", "-q", "-m", "Save settings")
	writeRel(t, st, ".zone/config", "[user alice]\npassword = newer\n") // the file as it is now: modified
	writeRel(t, st, "index.md", "# Home\n\nedited\n")
	writeRel(t, st, "staged.md", "# Staged\n")
	gitIn(t, st, "add", "staged.md")
	return st
}

func writeRel(t *testing.T, st *Store, rel, text string) {
	t.Helper()
	p := filepath.Join(st.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil || os.WriteFile(p, []byte(text), 0o600) != nil {
		t.Fatal("can't write", rel)
	}
}

func gitIn(t *testing.T, st *Store, args ...string) string {
	t.Helper()
	r := st.RunGit(args...)
	if r.Code != 0 {
		t.Fatalf("git %v: %s", args, r.Stderr)
	}
	return strings.TrimSpace(r.Stdout)
}

// fileState: a file's bytes, mode and time, as a check that it is untouched.
func fileState(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	fi, err2 := os.Stat(path)
	if err != nil || err2 != nil {
		t.Fatal(err, err2)
	}
	return string(b) + fi.Mode().String() + fi.ModTime().Format(time.RFC3339Nano)
}

// What git tracks in .zone/ is untracked at start, the files on disk left
// as they are, in a commit by Zonewiki of those files alone: a page whose
// name begins with .zone and .zonefoo/ stay tracked, and what was
// uncommitted or staged stays so. A second start commits nothing.
func TestUntrackStateTakesOutZonewikisOwnFiles(t *testing.T) {
	t.Parallel()
	st := trackedStateStore(t)
	config := st.ConfigPath()
	old := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(config, old, old); err != nil {
		t.Fatal(err)
	}
	before, head := fileState(t, config), gitIn(t, st, "rev-parse", "HEAD")
	st.UntrackState()
	if got := gitIn(t, st, "ls-files", "--", ".zone/"); got != "" {
		t.Errorf("still tracked: %q", got)
	}
	if got := gitIn(t, st, "ls-files", "--", ".zonefoo/", ".zone-notes.md"); got != ".zone-notes.md\n.zonefoo/x.md" {
		t.Errorf("tracked beside .zone/: %q", got)
	}
	if got := gitIn(t, st, "log", "-1", "--format=%s%n%an", "--name-status"); got != history.UntrackMessage+"\nZonewiki\n\nD\t.zone/config\nD\t.zone/secret_key" {
		t.Errorf("the commit: %q", got)
	}
	if got := gitIn(t, st, "rev-parse", "HEAD~"); got != head {
		t.Errorf("one commit on %s, got parent %s", head, got)
	}
	if got := gitIn(t, st, "status", "--porcelain", "--untracked-files=all"); got != "M index.md\nA  staged.md" {
		t.Errorf("status: %q", got)
	}
	if fileState(t, config) != before || fileState(t, st.StatePath("secret_key")) == "" {
		t.Errorf("the settings file changed on disk")
	}
	if pagefiles.Exists(filepath.Join(st.Cfg.Data, ".git", "zonewiki-untrack-index")) {
		t.Errorf("the commit's own index is left")
	}
	head = gitIn(t, st, "rev-parse", "HEAD")
	st.UntrackState()
	if got := gitIn(t, st, "rev-parse", "HEAD"); got != head {
		t.Errorf("a second start committed")
	}
}

// A start of a wiki that tracks nothing in .zone/, one that is no git
// repository, and one with no commit yet (only staged: untracked, no
// commit) go on as before.
func TestUntrackStateLeavesOtherWikis(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	plain := testStore(t, map[string]string{"index": "# Home\n"})
	plain.Cfg.Caps.History = true
	if err := plain.GitSetup(); err != nil {
		t.Fatal(err)
	}
	head := gitIn(t, plain, "rev-parse", "HEAD")
	plain.UntrackState()
	if got := gitIn(t, plain, "rev-parse", "HEAD"); got != head {
		t.Errorf("a commit where nothing was tracked")
	}

	nogit := testStore(t, map[string]string{"index": "# Home\n"})
	nogit.Cfg.Caps.History = true
	nogit.UntrackState()
	if pagefiles.Exists(filepath.Join(nogit.Cfg.Data, ".git")) {
		t.Errorf("a repository made")
	}

	unborn := testStore(t, map[string]string{"index": "# Home\n"})
	unborn.Cfg.Caps.History = true
	gitIn(t, unborn, "init", "-q")
	gitIn(t, unborn, "add", "-f", ".zone/config")
	unborn.UntrackState()
	if got := gitIn(t, unborn, "ls-files"); got != "" {
		t.Errorf("still staged: %q", got)
	}
	if unborn.RunGit("rev-parse", "-q", "--verify", "HEAD").Code == 0 || !pagefiles.Exists(unborn.ConfigPath()) {
		t.Errorf("a commit made, or the file gone")
	}
}

// A commit git refuses (a hook) leaves it all as it was, the files still
// tracked, and the next start takes them out.
func TestUntrackStateTriesAgainAfterARefusal(t *testing.T) {
	t.Parallel()
	st := trackedStateStore(t)
	hook := filepath.Join(st.Cfg.Data, ".git", "hooks", "pre-commit")
	if err := os.MkdirAll(filepath.Dir(hook), 0o777); err != nil || os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755) != nil {
		t.Fatal("no hook")
	}
	head, status := gitIn(t, st, "rev-parse", "HEAD"), gitIn(t, st, "status", "--porcelain")
	st.UntrackState()
	if gitIn(t, st, "rev-parse", "HEAD") != head || gitIn(t, st, "status", "--porcelain") != status ||
		gitIn(t, st, "ls-files", "--", ".zone/") != ".zone/config\n.zone/secret_key" {
		t.Fatalf("a refused commit changed something: %s", gitIn(t, st, "status", "--porcelain"))
	}
	if err := os.Remove(hook); err != nil {
		t.Fatal(err)
	}
	st.UntrackState()
	if gitIn(t, st, "ls-files", "--", ".zone/") != "" || gitIn(t, st, "log", "-1", "--format=%s") != history.UntrackMessage {
		t.Errorf("not taken out at the next start")
	}
}

// A start killed while git wrote the commit's own index (a long hook)
// leaves it and its lock behind: the next start takes .zone/ out all the
// same, and leaves neither.
func TestUntrackStateAfterAKillLeftItsIndex(t *testing.T) {
	t.Parallel()
	st := trackedStateStore(t)
	index := filepath.Join(st.Cfg.Data, ".git", "zonewiki-untrack-index")
	for _, p := range []string{index, index + ".lock"} {
		if err := os.WriteFile(p, []byte("half written"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	st.UntrackState()
	if got := gitIn(t, st, "ls-files", "--", ".zone/"); got != "" || gitIn(t, st, "log", "-1", "--format=%s") != history.UntrackMessage {
		t.Errorf("still tracked after a kill left the index: %q", got)
	}
	if pagefiles.Exists(index) || pagefiles.Exists(index+".lock") {
		t.Errorf("the index or its lock is left")
	}
}
