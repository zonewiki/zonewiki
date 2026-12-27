package store

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// A .git git doesn't take for a repository (an empty folder: an unmounted
// mount point; one with only HEAD, half written) stops the start at the
// folder's check (Upkeep's Check: WikiFolderError, OpenFolder's first), with or without a
// settings file, before GitSetup's git calls (Upkeep's AtStart), which would discover the
// repository above the data folder and write the committer into its config.
func TestAGitThatIsNoRepositoryStopsTheStart(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for _, name := range []string{"empty", "only HEAD"} {
		for _, settings := range []bool{true, false} {
			st := mainByHand(t)
			outer := st.Cfg.Data
			if r := st.repoOf("").RunGit("init", "-q"); r.Code != 0 {
				t.Fatal(r.Stderr)
			}
			st.Cfg.Data = filepath.Join(outer, "wiki")
			git := filepath.Join(st.Cfg.Data, "main", ".git")
			if err := os.MkdirAll(git, 0o777); err != nil {
				t.Fatal(err)
			}
			if settings {
				if err := os.MkdirAll(filepath.Dir(st.ConfigPath()), 0o777); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(st.ConfigPath(), nil, 0o666); err != nil {
					t.Fatal(err)
				}
			}
			if name == "only HEAD" {
				if err := os.WriteFile(filepath.Join(git, "HEAD"), []byte("ref: refs/heads/main\n"), 0o666); err != nil {
					t.Fatal(err)
				}
			}
			// Asked as the start asks it: the git store's Upkeep, Check
			// then AtStart. A git store without one would pass both over.
			up, ok := storage.UpkeepOf(st.Side())
			if !ok {
				t.Fatal("the git store has no Upkeep: the start would skip its folder's check")
			}
			ctx := context.Background()
			var err error
			atStart := func() error { _, err := up.AtStart(ctx); return err }
			for _, step := range []func() error{func() error { return up.Check(ctx) }, atStart} { // the start's order
				if err = step(); err != nil {
					break
				}
			}
			if err == nil || !strings.Contains(err.Error(), "no repository") {
				t.Errorf("%s .git, settings file %v: the start goes on: %v", name, settings, err)
			}
			if b, _ := os.ReadFile(filepath.Join(outer, ".git", "config")); strings.Contains(string(b), "Zonewiki") {
				t.Errorf("%s .git, settings file %v: the outer repository's config was written:\n%s", name, settings, b)
			}
		}
	}
}

// The folder's check takes for the wiki's repository what git does: a
// repository with no commit yet, a .git file naming one (--separate-git-dir,
// a linked worktree), a .git symlink to one, and one another user owns (git
// asked with --git-dir skips its ownership check). Without git installed
// a .git isn't looked into (GitSetup does nothing then).
func TestAGitThatIsARepositoryPassesTheFolderCheck(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	check := func(what string, st *Store) {
		t.Helper()
		if err := st.repoOf("").folderError(); err != nil { // as of each repository's folder (WikiFolderError)
			t.Errorf("%s: %v", what, err)
		}
	}
	// A raw store: the folder's check, on a folder before its start.
	st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	st.Cfg.Caps.History = true
	if r := st.repoOf("").RunGit("init", "-q"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	check("no commit yet", st)
	main := st.Cfg.Data

	st.Cfg.Data = t.TempDir()
	if r := st.repoOf("").RunGit("init", "-q", "--separate-git-dir="+filepath.Join(t.TempDir(), "repo.git")); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	check("a .git file", st)

	st.Cfg.Data = main
	Repo{st.repoOf("").gitRepo()}.GiveCommitter()
	if r := st.repoOf("").RunGit("commit", "-q", "--allow-empty", "-m", "First"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	linked := filepath.Join(t.TempDir(), "linked")
	if r := st.repoOf("").RunGit("worktree", "add", "-q", "-b", "side", linked); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	st.Cfg.Data = linked
	check("a linked worktree", st)

	st.Cfg.Data = t.TempDir()
	if err := os.Symlink(filepath.Join(main, ".git"), filepath.Join(st.Cfg.Data, ".git")); err != nil {
		t.Fatal(err)
	}
	check("a .git symlink", st)

	bin := t.TempDir()
	script := "#!/bin/sh\nGIT_TEST_ASSUME_DIFFERENT_OWNER=1 exec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	st.Cfg.Data = main
	if r := pinnedFindGit(main, "status"); !strings.Contains(r.Stderr, "dubious ownership") {
		t.Fatalf("git doesn't take the folder for another user's: %d %s", r.Code, r.Stderr)
	}
	// The store's git names the repository, which skips git's ownership
	// check (the start makes its own of the files' owners: OwnerError,
	// which git's pretence here doesn't reach).
	if r := st.repoOf("").RunGit("status"); r.Code != 0 {
		t.Errorf("the store's git in another user's folder: %+v", r)
	}
	check("another owner's", st)

	st.Cfg.Data = t.TempDir()
	if err := os.Mkdir(filepath.Join(st.Cfg.Data, ".git"), 0o777); err != nil {
		t.Fatal(err)
	}
	st.Cfg.Caps.History = false
	check("no git installed", st)
}

// A bare repository as the wiki's .git (git clone --mirror into it) has no
// working tree for the wiki's files, so every add and commit failed: the
// folder's check stops the start. A worktree of a bare repository, which
// has one, passes.
func TestABareRepositoryAsGitStopsTheStart(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	// A raw store: the folder's check, on a folder before its start.
	st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	st.Cfg.Caps.History = true
	src := st.Cfg.Data
	if r := st.repoOf("").RunGit("init", "-q"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	Repo{st.repoOf("").gitRepo()}.GiveCommitter()
	if r := st.repoOf("").RunGit("commit", "-q", "--allow-empty", "-m", "First"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	mirror := t.TempDir()
	if r := pinnedFindGit(src, "clone", "-q", "--mirror", src, filepath.Join(mirror, ".git")); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	linked := filepath.Join(t.TempDir(), "linked")
	if r := pinnedFindGit(filepath.Join(mirror, ".git"), "worktree", "add", "-q", "-b", "side", linked); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	st.Cfg.Data = mirror
	// Its advice is a clone without --mirror, not core.bare set to false,
	// which leaves the folder empty and the next commit deleting the pages.
	if err := st.repoOf("").folderError(); err == nil || !strings.Contains(err.Error(), "without --mirror") || strings.Contains(err.Error(), "core.bare to false") {
		t.Errorf("a bare repository as .git: %v", err)
	}
	st.Cfg.Data = linked
	if err := st.repoOf("").folderError(); err != nil {
		t.Errorf("a worktree of a bare repository: %v", err)
	}
}
