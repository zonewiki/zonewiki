package gitstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// A text committed to be kept from a write after it (Keep) is on disk before
// Land answers: its commit, with all before it, and the branch. Where that
// fails nothing is written over the text, also by a later landing, till a
// sync tells it is there. Nothing kept, and an ordinary save: no such sync.
func TestGitstoreLandKeepsATextOnDisk(t *testing.T) {
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
	due := false
	st.opts.Sync, st.opts.KeptUnsynced = true, &due
	st.opts.SyncWhole = gitrepo.Repo{Dir: st.root, Sync: true}.SyncWhole
	keep := func() (storage.Landed, error) {
		return st.Land(context.Background(), storage.Landing{Message: "Save a", Keep: true, Also: []string{"main/a.md"}})
	}
	byHand := func(text string) { savedNotePut(t, st, "main/a.md", text) }
	branch := syncNamesGit(t, st, "symbolic-ref", "HEAD")
	object := func(rev string) string {
		id := syncNamesGit(t, st, "rev-parse", rev)
		return "objects/" + id[:2] + "/" + id[2:]
	}
	broken := errors.New("the disk refuses")
	var fails error
	seen := syncNamesSeen(t, st, func(rel string) error {
		if rel == branch {
			return fails
		}
		return nil
	})

	byHand("# By hand\n")
	if d, err := keep(); err != nil || d.Version == "" {
		t.Fatalf("%+v, %v", d, err)
	}
	synced := seen()
	for _, want := range []string{object("HEAD"), object("HEAD^"), object("HEAD^{tree}"), object("HEAD:main/a.md"), branch, "refs/heads", "objects"} {
		if !slices.Contains(synced, want) {
			t.Errorf("%s isn't synced", want)
		}
	}
	if _, err := keep(); err != nil || slices.Contains(seen(), branch) {
		t.Errorf("nothing to keep: %v, the branch synced all the same", err)
	}

	byHand("# By hand again\n")
	fails = broken
	if _, err := keep(); !errors.Is(err, broken) {
		t.Errorf("a sync that fails: %v", err)
	}
	if _, err := syncNamesLand(st, "# Over it\n"); !errors.Is(err, broken) || errors.Is(err, storage.ErrNotCommitted) {
		t.Errorf("a write over it: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(st.root, "main", "a.md")); string(b) != "# By hand again\n" {
		t.Errorf("the page holds %q", b)
	}
	fails = nil
	if _, err := syncNamesLand(st, "# Over it\n"); err != nil || !slices.Contains(seen(), branch) {
		t.Errorf("once the disk takes it: %v, or not synced before", err)
	}
	if _, err := syncNamesLand(st, "# Once more\n"); err != nil || slices.Contains(seen(), branch) {
		t.Errorf("an ordinary save: %v, or it synced the branch", err)
	}
}
