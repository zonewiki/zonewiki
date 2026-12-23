package store

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/storage"
)

// LogAtRoot reads the history of the one repository at a wiki's top (the
// format's pass over the old history, D6), whatever a Store would say of
// the folder: newest first, until see says no more; an error from a folder
// with no repository or that isn't there, never no versions.
func TestLogAtRootReadsTheRepositoryAtTheTop(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	makeRepoGit(t, dir, "init", "-q")
	commit := func(name string) string {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("# "+name+"\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		makeRepoGit(t, dir, "add", name)
		makeRepoGit(t, dir, "-c", "user.name=t", "-c", "user.email=t@zone", "commit", "-q", "-m", "Create "+name)
		return makeRepoGit(t, dir, "rev-parse", "HEAD")
	}
	a, b := commit("a.md"), commit("b.md")
	for most, want := range map[int][]string{1: {b}, 9: {b, a}} {
		var ids []string
		err := LogAtRoot(dir, storage.LogAsk{In: storage.Whole(), Files: true}, func(c storage.Change) bool {
			ids = append(ids, string(c.ID))
			return len(ids) < most
		})
		if err != nil || !slices.Equal(ids, want) {
			t.Errorf("the log until %d: %v (%v), want %v", most, ids, err, want)
		}
	}
	for _, none := range []string{t.TempDir(), filepath.Join(dir, "missing")} {
		if err := LogAtRoot(none, storage.LogAsk{In: storage.Whole()}, func(storage.Change) bool { return true }); err == nil {
			t.Errorf("%s, with no repository, gave a log", none)
		}
	}
}
