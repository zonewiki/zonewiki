package gitstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// A folder holding only folders with no file in them, an _assets/ among
// them, holds nothing, as SQLite (which keeps no folder) answers: settled
// point 4 of the B6.2 design. A file deep in a "_" or "." folder holds
// something, and so does git's own .git or .zone, never read; a "_"
// folder that can't be listed is the error, never "nothing".
func TestGitstoreFoldersLookIntoUnderscoreFolders(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{"spaces/up/_assets/sub/a.png": "png", "spaces/hand/.x/y": "y",
		"spaces/repo/.git/HEAD": "ref", "spaces/~/carol/_assets/scan.png": "png"})
	for _, dir := range []string{"spaces/empty/_assets/sub", "spaces/~/dave/_assets"} {
		if err := os.MkdirAll(filepath.Join(st.root, filepath.FromSlash(dir)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := st.Folders(ctx, "spaces"); err != nil || !slices.Equal(got, []string{"spaces/hand", "spaces/repo", "spaces/up", "spaces/~"}) {
		t.Errorf("Folders(spaces): %q, %v", got, err)
	}
	if got, err := st.Folders(ctx, "spaces/~"); err != nil || !slices.Equal(got, []string{"spaces/~/carol"}) {
		t.Errorf("Folders(spaces/~): %q, %v", got, err)
	}
	gitstoreLocked(t, st, "spaces/empty/_assets/sub")
	if got, err := st.Folders(ctx, "spaces"); err == nil {
		t.Errorf("Folders(spaces) over an _assets it can't list: %q", got)
	}
}

// Entries over a scope with a link on the way to its folder, or at the
// folder itself, is an error, never "nothing there" (settled point 2 of
// the B6.2 design): what the link reaches isn't read, and isn't nothing.
func TestGitstoreEntriesRefuseALinkOnTheWay(t *testing.T) {
	t.Parallel()
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{"away/x/a.md": "# A\n", "notes/b.md": "# B\n"})
	for link, to := range map[string]string{"spaces": "away", "notes/here": "away/x"} {
		if err := os.Symlink(filepath.Join(st.root, to), filepath.Join(st.root, filepath.FromSlash(link))); err != nil {
			t.Fatal(err)
		}
	}
	for _, in := range []storage.Scope{storage.Under("spaces/x"), storage.Under("notes/here"), storage.In("spaces/x")} {
		n := 0
		err := st.Files().Entries(context.Background(), in, func(storage.Entry) bool { n++; return true })
		if err == nil || n != 0 {
			t.Errorf("%+v: %d handed out, %v; want an error and none", in, n, err)
		}
	}
}

// An inner repository's .git, or a .zone, below the top in the scope is
// not all seen: Entries names it in a Skipped among its Folders, so no
// caller takes the folder for empty (a task's folder claimed, a place's
// folder removed but for it).
func TestGitstoreEntriesNameAnInnerRepository(t *testing.T) {
	t.Parallel()
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{"notes/inner/.git/HEAD": "ref", "notes/.zone/x": "x", "notes/a.md": "# A\n"})
	err := st.Files().Entries(context.Background(), storage.Under("notes"), func(storage.Entry) bool { return true })
	var sk *storage.Skipped
	if !errors.As(err, &sk) || !slices.Equal(slices.Sorted(slices.Values(sk.Folders)), []string{"notes/.zone", "notes/inner/.git"}) {
		t.Errorf("err %v; want a Skipped naming both", err)
	}
}
