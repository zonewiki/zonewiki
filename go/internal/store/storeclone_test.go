package store

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/storage"
)

// cloneStore: perRepoStore's store and main, their history set up, main's
// with a second commit on its branch.
func cloneStore(t *testing.T) (st *Store, main *repo) {
	t.Helper()
	st, main, _ = perRepoStore(t, true)
	cloneGit(t, main.dir(), "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "second")
	return st, main
}

// cloneGit: git run in dir with the test's own config left out, its
// output trimmed; the test fails where git does.
func cloneGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = dir, cloneClientEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

// cloneClientEnv: the environment of a git the test runs, without the
// user's config, a namespace or asking for a password, and without git's
// automatic maintenance: git 2.56 starts it detached after a commit, and
// its repack in the store's repository (joinBesideCommit's commits)
// raced the tests' own upkeep.
func cloneClientEnv() []string {
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "GIT_NAMESPACE=") || strings.HasPrefix(kv, "GIT_CONFIG_")
	})
	return append(env, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=maintenance.auto", "GIT_CONFIG_VALUE_0=false",
		"GIT_CONFIG_KEY_1=gc.auto", "GIT_CONFIG_VALUE_1=0")
}

// cloneRefusedBoth: both operations of key refused with want, nothing
// written by either.
func cloneRefusedBoth(t *testing.T, st *Store, key storage.StoreKey, want error) {
	t.Helper()
	var out bytes.Buffer
	if n, err := st.CloneRefs(t.Context(), key, &out); !errors.Is(err, want) || n != 0 || out.Len() != 0 {
		t.Errorf("CloneRefs(%q): %d, %v, wrote %q; want %v and nothing", key, n, err, out.String(), want)
	}
	if n, err := st.ClonePack(t.Context(), key, "0000", &out); !errors.Is(err, want) || n != 0 || out.Len() != 0 {
		t.Errorf("ClonePack(%q): %d, %v, wrote %q; want %v and nothing", key, n, err, out.String(), want)
	}
}

// A key not in the wiki's table is not there, in any spelling of one
// that is, the wiki's own folder too; and so is a listed folder that
// has no .git yet. A pack's request is read before its key is looked up:
// a bad one is ErrCloneNotServed for any key, and tells nothing of it.
func TestCloneRefusesUnlistedKey(t *testing.T) {
	t.Parallel()
	st, _ := cloneStore(t)
	for _, key := range []storage.StoreKey{"", "nope", "Main", "main.git", "main/", "/main", "main/.git", "~/alice/home"} {
		cloneRefusedBoth(t, st, key, ErrCloneNotThere)
		var out bytes.Buffer
		if n, err := st.ClonePack(t.Context(), key, "no request", &out); !errors.Is(err, ErrCloneNotServed) || errors.Is(err, ErrCloneNotThere) || n != 0 || out.Len() != 0 {
			t.Errorf("a bad request of %q: %d, %v, wrote %q; want ErrCloneNotServed and nothing", key, n, err, out.String())
		}
	}
	bare, _, _ := perRepoStore(t, false)
	cloneRefusedBoth(t, bare, "main", ErrCloneNotThere)
}

// A store table refused (a start's TakeFolder before its scan) refuses a
// clone of a listed key, with the table's cause; never not there, which
// would say the store is gone, nor a clone of a table it can't read.
func TestCloneRefusesUnreadTable(t *testing.T) {
	t.Parallel()
	st, _ := cloneStore(t)
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, FormatFileName), []byte("4\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := st.TakeFolder(st.Cfg); err != nil {
		t.Fatal(err)
	}
	cloneRefusedBoth(t, st, "main", ErrCloneRefused)
}
