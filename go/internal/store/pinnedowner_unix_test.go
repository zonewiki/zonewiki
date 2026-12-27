//go:build unix

package store

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// pinnedOwnerOther: an uid that isn't the one the test runs as.
const pinnedOwnerOther = 54321

// pinnedOwnerChown gives path to pinnedOwnerOther, and back at the end
// (else the test's folder can't be removed); skips where it can't (not root).
func pinnedOwnerChown(t *testing.T, path string) {
	t.Helper()
	if err := os.Lchown(path, pinnedOwnerOther, -1); err != nil {
		t.Skipf("can't give a file to another user: %v", err)
	}
	t.Cleanup(func() { _ = os.Lchown(path, os.Geteuid(), -1) })
}

// Every git names the wiki's repository, which skips git's own check of
// who owns it (safe.directory), so the start makes it: a wiki's folder, or
// its .git, that another user owns stops the start at the folder's check
// (WikiFolderError), with or without a repository there yet, and the
// folder is left as it was.
func TestAFolderAnotherUserOwnsStopsTheStart(t *testing.T) {
	t.Parallel()
	for _, owned := range []string{"folder", "folder without .git", ".git", "repository a .git file names"} {
		t.Run(owned, func(t *testing.T) {
			// A raw store: the folder's check, on a folder before its start.
			st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {}, func() {})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { settleStore(st) })
			st.Cfg.Caps.History = true
			st.Cfg.Data = filepath.Join(t.TempDir(), "wiki")
			git := filepath.Join(st.Cfg.Data, ".git")
			if err := os.MkdirAll(st.Cfg.Data, 0o777); err != nil {
				t.Fatal(err)
			}
			switch owned {
			case "repository a .git file names": // gitdir: as git init --separate-git-dir writes it
				sep := filepath.Join(filepath.Dir(st.Cfg.Data), "wiki.git")
				if r := pinnedFindGit(st.Cfg.Data, "init", "-q", "--separate-git-dir", sep); r.Code != 0 {
					t.Fatal(r.Stderr)
				}
				pinnedOwnerChown(t, sep)
			case "folder without .git":
				pinnedOwnerChown(t, st.Cfg.Data)
			default:
				if r := st.repoOf("").RunGit("init", "-q"); r.Code != 0 {
					t.Fatal(r.Stderr)
				}
				if owned == ".git" {
					pinnedOwnerChown(t, git)
				} else {
					pinnedOwnerChown(t, st.Cfg.Data)
				}
			}
			err = st.repoOf("").folderError() // a new folder's (newFolderError) and each repository's
			if err == nil || !strings.Contains(err.Error(), "another user") {
				t.Errorf("the start goes on: %v", err)
			}
			if _, statErr := os.Stat(git); owned == "folder without .git" && statErr == nil {
				t.Errorf("a repository was made")
			}
		})
	}
}

// The start asks it of each space's repository, not of the wiki's folder
// alone: in a started wiki, main/, its .git, or the repository its .git
// file names given to another user stops the next start's check, which
// names what is another's, and an export's (ReposOwnerError) alike.
func TestASpacesFolderAnotherUserOwnsStopsTheStart(t *testing.T) {
	t.Parallel()
	for _, owned := range []string{"main", "main/.git", "main.git"} {
		t.Run(owned, func(t *testing.T) {
			st := gitStoreRepo(t)
			path := filepath.Join(st.Cfg.Data, filepath.FromSlash(owned))
			if owned == "main.git" { // main/.git a file naming it
				path = filepath.Join(t.TempDir(), owned)
				git := filepath.Join(gitStoreMain(st).dir(), ".git")
				if err := os.Rename(git, path); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(git, []byte("gitdir: "+path+"\n"), 0o666); err != nil {
					t.Fatal(err)
				}
			}
			if err := st.WikiFolderError(); err != nil {
				t.Fatalf("refused while it is one's own: %v", err)
			}
			pinnedOwnerChown(t, path)
			if err := st.WikiFolderError(); err == nil || !strings.Contains(err.Error(), path+" belongs to another user") {
				t.Errorf("the start goes on: %v", err)
			}
			if err := st.ReposOwnerError(); err == nil || !strings.Contains(err.Error(), path+" belongs to another user") {
				t.Errorf("an export goes on: %v", err)
			}
		})
	}
}

// Neither the start nor an export asks who owns the folder of a wiki
// that is one: its spaces' folders hold the repositories. One without a
// .git yet is the runner's all the same.
func TestAWikisTopAnotherUserOwnsStopsNothing(t *testing.T) {
	t.Parallel()
	st := gitStoreRepo(t)
	if err := os.Rename(filepath.Join(gitStoreMain(st).dir(), ".git"), filepath.Join(t.TempDir(), "away")); err != nil {
		t.Fatal(err)
	}
	pinnedOwnerChown(t, st.Cfg.Data)
	for name, ask := range map[string]func() error{"start": st.WikiFolderError, "export": st.ReposOwnerError} {
		if err := ask(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A repository whose owner can't be asked is refused, never taken for
// the runner's: a .git that can't be looked at (a link in a circle), and
// one naming a folder that can't be.
func TestARepositoryWhoseOwnerCantBeAskedIsRefused(t *testing.T) {
	t.Parallel()
	st := gitStoreRepo(t)
	git := filepath.Join(gitStoreMain(st).dir(), ".git")
	loop := filepath.Join(t.TempDir(), "loop")
	if err := os.Symlink(loop, loop); err != nil {
		t.Fatal(err)
	}
	for name, put := range map[string]func() error{
		"link": func() error { return os.Symlink(loop, git) },
		"file": func() error { return os.WriteFile(git, []byte("gitdir: "+loop+"\n"), 0o666) },
	} {
		if err := os.RemoveAll(git); err != nil {
			t.Fatal(err)
		}
		if err := put(); err != nil {
			t.Fatal(err)
		}
		if err := st.ReposOwnerError(); err == nil || !strings.Contains(err.Error(), "can't be told") || !strings.Contains(err.Error(), "restore the repository") {
			t.Errorf("%s: %v, want refused, saying what to do", name, err)
		}
	}
}

// A .git file another user owns that can't be read either is said to be
// that user's, which names the way out, not to be unreadable: the memory
// of a process of theirs, a file whose first byte even root can't read.
func TestAnUnreadableGitFileAnotherUserOwnsIsSaidTheirs(t *testing.T) {
	t.Parallel()
	st := gitStoreRepo(t)
	cmd := exec.Command("sleep", "60")
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: pinnedOwnerOther, Gid: pinnedOwnerOther}}
	if err := cmd.Start(); err != nil {
		t.Skipf("can't run a process as another user: %v", err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	mem := fmt.Sprintf("/proc/%d/mem", cmd.Process.Pid)
	if fi, err := os.Stat(mem); err != nil {
		t.Skipf("no /proc that says whose a process is: %v", err)
	} else if sys, ok := fi.Sys().(*syscall.Stat_t); !ok || sys.Uid != pinnedOwnerOther {
		t.Skip("no /proc that says whose a process is")
	}
	git := filepath.Join(gitStoreMain(st).dir(), ".git")
	if err := os.RemoveAll(git); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(mem, git); err != nil {
		t.Fatal(err)
	}
	if err := st.ReposOwnerError(); err == nil || !strings.Contains(err.Error(), git+" belongs to another user") {
		t.Errorf("%v, want it said to be another user's", err)
	}
}
