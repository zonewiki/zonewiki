package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// In a repository no start can mend (its .git a file, refs in a reftable,
// shallow, with alternates, a detached HEAD) git syncs a commit's objects
// and the ref itself, where Zonewiki syncs at all; in a plain one it doesn't.
func TestGitSyncsACommitWhereTheLayoutIsntPlain(t *testing.T) {
	call := Call{Timeout: time.Minute}
	for name, make := range map[string]func(t *testing.T, r Repo, from string){
		"plain": func(t *testing.T, r Repo, _ string) { must(t, r, call, "init", "-q") },
		"a .git file": func(t *testing.T, r Repo, _ string) {
			must(t, r, call, "init", "-q", "--separate-git-dir", filepath.Join(t.TempDir(), "elsewhere"))
		},
		"reftable": func(t *testing.T, r Repo, _ string) { must(t, r, call, "init", "-q", "--ref-format=reftable") },
		"shallow": func(t *testing.T, r Repo, from string) {
			must(t, Repo{Dir: from, Find: true}, call, "clone", "-q", "--depth=1", "file://"+from, r.Dir)
		},
		"alternates": func(t *testing.T, r Repo, from string) {
			must(t, Repo{Dir: from, Find: true}, call, "clone", "-q", "--shared", from, r.Dir)
		},
		"detached": func(t *testing.T, r Repo, from string) {
			must(t, r, call, "init", "-q")
			commitFiles(t, r, call, 0, 1)
			must(t, r, call, "checkout", "-q", "--detach")
		},
	} {
		t.Run(name, func(t *testing.T) {
			from := repo(t)
			for i := range 2 {
				commitFiles(t, from, call, i, 1)
			}
			r := Repo{Dir: t.TempDir()}
			make(t, r, from.Dir)
			for first, sync := range map[int]bool{100: true, 200: false} {
				r.Sync = sync
				got := gitSyncs(t, r, func(r Repo) { commitFiles(t, r, call, first, 2) })
				if want := sync && name != "plain"; (got > 0) != want {
					t.Errorf("Sync %v: git synced %d times, want any %v", sync, got, want)
				}
			}
		})
	}
}

// Every way Zonewiki makes a repository (the maker's, a staged one's, an
// import's, a clone) gives one with its refs in files, whatever ref format
// the host's git config or environment asks for.
func TestARepositoryIsMadeWithItsRefsInFiles(t *testing.T) {
	config := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(config, []byte("[init]\n\tdefaultRefFormat = reftable\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	from := repo(t)
	commitFiles(t, from, Call{Timeout: time.Minute}, 0, 1)
	for name, env := range map[string][]string{"config": {"GIT_CONFIG_GLOBAL=" + config}, "environment": {"GIT_DEFAULT_REF_FORMAT=reftable"}} {
		for _, args := range [][]string{{"init", "-q"}, {"init", "-q", "--template=", "--object-format=sha1"}, {"init", "--quiet"}, {"clone", "-q", from.Dir, "."}} {
			r := Repo{Dir: t.TempDir(), Env: env, Find: slices.Contains(args, "clone")}
			if res := r.Run(context.Background(), Call{Timeout: time.Minute}, args...); res.Code != 0 {
				t.Fatalf("%q: %s", args, res.Stderr)
			}
			if _, err := os.Lstat(filepath.Join(r.Dir, ".git", "reftable")); !os.IsNotExist(err) {
				t.Errorf("%s, git %s: a reftable repository", name, strings.Join(args, " "))
			}
		}
	}
}
