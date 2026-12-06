package wiki

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A .git git doesn't take for a repository (an empty folder: an unmounted
// mount point; one with only HEAD, half written) stops the start at the
// folder's check (wikiFolderError, OpenFolder's first), with or without a
// settings file, before GitSetup's git calls, which would discover the
// repository above the data folder and write the committer into its config.
func TestAGitThatIsNoRepositoryStopsTheStart(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for _, name := range []string{"empty", "only HEAD"} {
		for _, settings := range []bool{true, false} {
			wk := testWiki(t, nil)
			wk.Cfg.GitEnabled = true
			outer := wk.Cfg.Data
			if r := wk.RunGit("init", "-q"); r.Code != 0 {
				t.Fatal(r.Stderr)
			}
			wk.Cfg.Data = filepath.Join(outer, "wiki")
			git := filepath.Join(wk.Cfg.Data, ".git")
			if err := os.MkdirAll(git, 0o777); err != nil {
				t.Fatal(err)
			}
			if settings {
				if err := os.MkdirAll(filepath.Dir(wk.ConfigPath()), 0o777); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(wk.ConfigPath(), nil, 0o666); err != nil {
					t.Fatal(err)
				}
			}
			if name == "only HEAD" {
				if err := os.WriteFile(filepath.Join(git, "HEAD"), []byte("ref: refs/heads/main\n"), 0o666); err != nil {
					t.Fatal(err)
				}
			}
			var err error
			for _, step := range []func() error{wk.wikiFolderError, wk.GitSetup} { // the start's order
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
	check := func(what string, wk *Wiki) {
		t.Helper()
		if err := wk.wikiFolderError(); err != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
	wk := testWiki(t, nil)
	wk.Cfg.GitEnabled = true
	if r := wk.RunGit("init", "-q"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	check("no commit yet", wk)
	main := wk.Cfg.Data

	wk.Cfg.Data = t.TempDir()
	if r := wk.RunGit("init", "-q", "--separate-git-dir="+filepath.Join(t.TempDir(), "repo.git")); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	check("a .git file", wk)

	wk.Cfg.Data = main
	wk.SetCommitter()
	if r := wk.RunGit("commit", "-q", "--allow-empty", "-m", "First"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	linked := filepath.Join(t.TempDir(), "linked")
	if r := wk.RunGit("worktree", "add", "-q", "-b", "side", linked); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	wk.Cfg.Data = linked
	check("a linked worktree", wk)

	wk.Cfg.Data = t.TempDir()
	if err := os.Symlink(filepath.Join(main, ".git"), filepath.Join(wk.Cfg.Data, ".git")); err != nil {
		t.Fatal(err)
	}
	check("a .git symlink", wk)

	bin := t.TempDir()
	script := "#!/bin/sh\nGIT_TEST_ASSUME_DIFFERENT_OWNER=1 exec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	wk.Cfg.Data = main
	if r := wk.RunGit("status"); !strings.Contains(r.Stderr, "dubious ownership") {
		t.Fatalf("git doesn't take the folder for another user's: %d %s", r.Code, r.Stderr)
	}
	check("another owner's", wk)

	wk.Cfg.Data = t.TempDir()
	if err := os.Mkdir(filepath.Join(wk.Cfg.Data, ".git"), 0o777); err != nil {
		t.Fatal(err)
	}
	wk.Cfg.GitEnabled = false
	check("no git installed", wk)
}

// A bare repository as the wiki's .git (git clone --mirror into it) has no
// working tree for the wiki's files, so every add and commit failed: the
// folder's check stops the start. A worktree of a bare repository, which
// has one, passes.
func TestABareRepositoryAsGitStopsTheStart(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := testWiki(t, nil)
	wk.Cfg.GitEnabled = true
	src := wk.Cfg.Data
	if r := wk.RunGit("init", "-q"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	wk.SetCommitter()
	if r := wk.RunGit("commit", "-q", "--allow-empty", "-m", "First"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	mirror := t.TempDir()
	if r := wk.RunGit("clone", "-q", "--mirror", src, filepath.Join(mirror, ".git")); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	linked := filepath.Join(t.TempDir(), "linked")
	wk.Cfg.Data = filepath.Join(mirror, ".git")
	if r := wk.RunGit("worktree", "add", "-q", "-b", "side", linked); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	wk.Cfg.Data = mirror
	// Its advice is a clone without --mirror, not core.bare set to false,
	// which leaves the folder empty and the next commit deleting the pages.
	if err := wk.wikiFolderError(); err == nil || !strings.Contains(err.Error(), "without --mirror") || strings.Contains(err.Error(), "core.bare to false") {
		t.Errorf("a bare repository as .git: %v", err)
	}
	wk.Cfg.Data = linked
	if err := wk.wikiFolderError(); err != nil {
		t.Errorf("a worktree of a bare repository: %v", err)
	}
}
