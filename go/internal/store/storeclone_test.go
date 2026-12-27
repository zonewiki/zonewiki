package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"zonewiki/internal/storage"
)

// cloneStore: perRepoStore's main and dev with their history set up,
// main's with a second commit on its branch, and main's branch.
func cloneStore(t *testing.T) (st *Store, main, dev *repo, branch string) {
	t.Helper()
	st, main, dev = perRepoStore(t, true)
	cloneGit(t, main.dir(), "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "second")
	return st, main, dev, cloneGit(t, main.dir(), "symbolic-ref", "HEAD")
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
	st, _, _, _ := cloneStore(t)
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
	st, _, _, _ := cloneStore(t)
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, FormatFileName), []byte("4\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := st.TakeFolder(st.Cfg); err != nil {
		t.Fatal(err)
	}
	cloneRefusedBoth(t, st, "main", ErrCloneRefused)
}
