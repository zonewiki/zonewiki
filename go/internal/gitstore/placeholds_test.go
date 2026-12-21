package gitstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// A folder holding only folders with no file in them, an _assets/ among
// them, holds nothing, as SQLite (which keeps no folder) answers: settled
// point 4 of the B6.2 design (a file deep in a "_" or "." folder holds
// something: the contract's contractFoldersHeld). A "_" folder that
// can't be listed is the error, never "nothing".
func TestGitstoreFoldersLookIntoUnderscoreFolders(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{layouttest.Uploads(layouttest.Space("up"), "sub/a.png"): "png", layouttest.Uploads(layouttest.Own("carol"), "scan.png"): "png"})
	for _, dir := range []string{layouttest.Uploads(layouttest.Space("empty"), "sub"), layouttest.Uploads(layouttest.Own("dave"))} {
		if err := os.MkdirAll(filepath.Join(st.root, filepath.FromSlash(dir)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := st.Folders(ctx, ""); err != nil || !slices.Equal(got, []string{layouttest.Space("up"), "~"}) {
		t.Errorf("Folders(top): %q, %v", got, err)
	}
	if got, err := st.Folders(ctx, "~"); err != nil || !slices.Equal(got, []string{"~/carol"}) {
		t.Errorf("Folders(~): %q, %v", got, err)
	}
	gitstoreLocked(t, st, layouttest.Uploads(layouttest.Space("empty"), "sub"))
	if got, err := st.Folders(ctx, ""); err == nil {
		t.Errorf("Folders(top) over an _assets it can't list: %q", got)
	}
}

// Entries over a scope with a link on the way to its folder, or at the
// folder itself, is an error, never "nothing there" (settled point 2 of
// the B6.2 design): what the link reaches isn't read, and isn't nothing.
func TestGitstoreEntriesRefuseALinkOnTheWay(t *testing.T) {
	t.Parallel()
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{"away/x/a.md": "# A\n", "main/notes/b.md": "# B\n"})
	for link, to := range map[string]string{layouttest.Space("x"): "away/x", "main/notes/here": "away/x"} {
		if err := os.Symlink(filepath.Join(st.root, to), filepath.Join(st.root, filepath.FromSlash(link))); err != nil {
			t.Fatal(err)
		}
	}
	for _, in := range []storage.Scope{storage.Under(layouttest.Space("x")), storage.Under("main/notes/here"), storage.In(layouttest.Space("x"))} {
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
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{"main/notes/inner/.git/HEAD": "ref", "main/notes/.zone/x": "x", "main/notes/a.md": "# A\n"})
	err := st.Files().Entries(context.Background(), storage.Under("main/notes"), func(storage.Entry) bool { return true })
	var sk *storage.Skipped
	if !errors.As(err, &sk) || !slices.Equal(slices.Sorted(slices.Values(sk.Folders)), []string{"main/notes/.zone", "main/notes/inner/.git"}) {
		t.Errorf("err %v; want a Skipped naming both", err)
	}
}
