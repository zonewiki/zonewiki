package store

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// pinnedFindGit runs git in dir as git runs by default, looking for the
// repository from dir up (gitrepo.Repo.Find), where the store's git names
// its own: for a test's clone, or a git in a repository's .git.
func pinnedFindGit(dir string, args ...string) gitrepo.Result {
	return gitrepo.Repo{Dir: dir, Find: true}.Run(context.Background(), gitrepo.Call{Timeout: history.GitTimeout}, args...)
}

// pinnedStoreOuter: a store whose wiki is the folder "wiki" of a git
// repository (outer) that holds a commit of its own (secret.md, "outer
// secret"); the wiki has a repository and a commit of its own, and then
// damage makes its .git one git doesn't take for a repository. Returns the
// store and outer.
func pinnedStoreOuter(t *testing.T, damage func(git string) error) (*Store, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	outer := filepath.Join(t.TempDir(), "outer")
	wiki := filepath.Join(outer, "wiki")
	if err := os.MkdirAll(wiki, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outer, "secret.md"), []byte("outer secret\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "secret.md"},
		{"-c", "user.name=o", "-c", "user.email=o@o", "commit", "-q", "-m", "outer"}} {
		if out, err := exec.Command("git", append([]string{"-C", outer}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("outer git %v: %v %s", args, err, out)
		}
	}
	// A raw store: a wiki's folder before its start, with a repository of its own inside another.
	st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	st.Cfg.Data, st.Cfg.Caps.History = wiki, true
	if r := st.RunGit("init", "-q"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	pageHistoryWrite(t, st, "a.md", "# A\n", "Create a")
	if err := damage(filepath.Join(wiki, ".git")); err != nil {
		t.Fatal(err)
	}
	return st, outer
}

// pinnedStoreCheck: with the wiki's .git damaged, a read, a commit and
// the start fail, and the repository around the wiki is neither read nor
// written.
func pinnedStoreCheck(t *testing.T, st *Store, outer string) {
	t.Helper()
	outerGit := func(args ...string) string {
		out, _ := exec.Command("git", append([]string{"-C", outer}, args...)...).CombinedOutput()
		return string(out)
	}
	head, config := outerGit("rev-parse", "HEAD"), outerGit("config", "--list", "--local")
	if r := st.RunGit("log", "--format=%s"); r.Code == 0 {
		t.Errorf("a read answered: %q", r.Stdout)
	}
	if r := st.RunGit("show", "HEAD:secret.md"); r.Code == 0 || strings.Contains(r.Stdout, "outer secret") {
		t.Errorf("the outer repository's file was read: %+v", r)
	}
	if log, err := portChanges(st, storage.LogAsk{Rel: "a.md"}); err == nil {
		t.Errorf("a page's log answered: %+v", log)
	}
	b := filepath.Join(outer, "wiki", "b.md")
	if err := os.WriteFile(b, []byte("# B\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := st.GitCommit("", "Create b", b); err == nil {
		t.Errorf("a commit went through")
	}
	var err error
	for _, step := range []func() error{st.WikiFolderError, st.GitSetup} { // the start's order
		if err = step(); err != nil {
			break
		}
	}
	if err == nil {
		t.Errorf("the start went on")
	}
	st.SetCommitter() // as GitSetup would, past the start's check
	if got := outerGit("rev-parse", "HEAD"); got != head {
		t.Errorf("the outer repository's HEAD moved: %s, was %s", got, head)
	}
	if got := outerGit("diff", "--cached", "--name-only"); got != "" {
		t.Errorf("the outer repository's index changed: %q", got)
	}
	if got := outerGit("config", "--list", "--local"); got != config {
		t.Errorf("the outer repository's config changed:\n%s\nwas\n%s", got, config)
	}
}

// A wiki's .git that git doesn't take for a repository (a garbage HEAD,
// an empty folder: an unmounted mount point, a .git file naming a
// repository that isn't there) is git's error for every git the store
// runs: none finds the repository around the wiki's folder and reads from
// it or commits to it, and the start stops. (By a relative folder and
// under a ':': gitrepo's TestARepoNamesItsOwnRepository.)
func TestADamagedRepositoryKeepsTheStoreFromAnOuterOne(t *testing.T) {
	for name, damage := range map[string]func(git string) error{
		"garbage HEAD": func(git string) error {
			return os.WriteFile(filepath.Join(git, "HEAD"), []byte("garbage\n"), 0o666)
		},
		"empty .git": func(git string) error {
			if err := os.RemoveAll(git); err != nil {
				return err
			}
			return os.Mkdir(git, 0o777)
		},
		".git file naming nothing": func(git string) error {
			if err := os.RemoveAll(git); err != nil {
				return err
			}
			return os.WriteFile(git, []byte("gitdir: ../gone.git\n"), 0o666)
		},
	} {
		t.Run(name, func(t *testing.T) {
			st, outer := pinnedStoreOuter(t, damage)
			pinnedStoreCheck(t, st, outer)
		})
	}
}
