package history

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/place"
)

// Each space's repository gets the uploads' globs as they lie inside it
// (NoDeltaForUploadsIn), the same for a made space, a user's home and a
// private space, written once; a repository at the wiki's top (an older
// archive's, imported) the globs as they are; a folder without .git gets
// none.
func TestNoDeltaForUploadsPerSpaceRepo(t *testing.T) {
	t.Parallel()
	inside := "_assets/** -delta\n_tasks/files/*/_assets/** -delta\n"
	spaces := place.SpaceStores.UploadFolderGlobs()
	top := []string{"_assets", "spaces/*/_assets", "spaces/~/*/*/_assets"}
	for _, c := range []struct {
		globs []string
		store string
		want  string
	}{
		{spaces, "main", inside},
		{spaces, "dev", inside},
		{spaces, "~/alice/home", inside},
		{spaces, "~/alice/journal", inside},
		{top, "", "_assets/** -delta\nspaces/*/_assets/** -delta\nspaces/~/*/*/_assets/** -delta\n"},
	} {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, ".git"), 0o777); err != nil {
			t.Fatal(err)
		}
		NoDeltaForUploadsIn(dir, c.globs, c.store, false)
		NoDeltaForUploadsIn(dir, c.globs, c.store, false)
		if b, err := os.ReadFile(filepath.Join(dir, ".git", "info", "attributes")); err != nil || string(b) != c.want {
			t.Errorf("%v %q: %q, %v; want %q", c.globs, c.store, b, err, c.want)
		}
	}
	bare := t.TempDir()
	NoDeltaForUploadsIn(bare, spaces, "main", false)
	if _, err := os.Lstat(filepath.Join(bare, ".git")); !os.IsNotExist(err) {
		t.Errorf("a folder without .git got one: %v", err)
	}
}

// The repository's own attributes, in no commit, are written once and
// beside what is there, and git reads an upload by them and no page.
func TestNoDeltaForUploadsIsReadByGit(t *testing.T) {
	t.Parallel()
	repo := historyP7Repo(t)
	path := filepath.Join(repo.Dir, ".git", "info", "attributes")
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("*.psd binary"), 0o666); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		NoDeltaForUploadsIn(repo.Dir, place.SpaceStores.UploadFolderGlobs(), "main", false)
	}
	b, err := os.ReadFile(path)
	if want := "*.psd binary\n_assets/** -delta\n_tasks/files/*/_assets/** -delta\n"; err != nil || string(b) != want {
		t.Errorf("attributes: %q, %v, want %q", b, err, want)
	}
	call := gitrepo.Call{Timeout: time.Minute}
	out := repo.Run(t.Context(), call, "check-attr", "delta", "--", "_assets/photo.png", "_tasks/files/t1/_assets/a.pdf", "a.md").Stdout
	for _, want := range []string{"_assets/photo.png: delta: unset", "_tasks/files/t1/_assets/a.pdf: delta: unset", "a.md: delta: unspecified"} {
		if !strings.Contains(out, want) {
			t.Errorf("git reads them as %q, want %q", out, want)
		}
	}
	if r := repo.Run(t.Context(), call, "status", "--porcelain"); r.Code != 0 || r.Stdout != "" {
		t.Errorf("the attributes are in the work tree: %q %s", r.Stdout, r.Stderr)
	}
}
