package gitstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// judge takes a plain way from the root as it is, and judges anything
// else as the whole look does: a link on the way under a plain prefix
// (notes/link to another folder, which holds the pages) is no page
// there; a folder on the way it can't look into and a link that leads to
// itself are errors to Stat, PagePath, Read and Exists, never "not
// there"; a file on the way is ErrNotExist with the
// ENOTDIR kept (no page's file can be there); a page under a part not
// there is there to be made, at its own path.
func TestGitstoreJudgeWayRefusesAnUnreadablePart(t *testing.T) {
	t.Parallel()
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{"main/index.md": "# Home\n", "main/notes/a.md": "# A\n", "main/notes/deep/b.md": "# B\n", "main/notes/file": "x"})
	ctx := context.Background()
	for _, slug := range []string{"main/notes/file/x", "main/notes/file/x/y"} {
		if _, err := st.PagePath(ctx, slug); !errors.Is(err, storage.ErrNotExist) || !errors.Is(err, syscall.ENOTDIR) {
			t.Errorf("PagePath(%q) through a file: %v", slug, err)
		}
	}
	elsewhere := t.TempDir()
	if err := os.MkdirAll(filepath.Join(elsewhere, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"x.md", "x/y.md"} {
		if err := os.WriteFile(filepath.Join(elsewhere, f), []byte("# Elsewhere\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(elsewhere, filepath.Join(st.root, "main", "notes", "link")); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"main/notes/link/x", "main/notes/link/x/y"} {
		if p, err := st.PagePath(ctx, slug); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("PagePath(%q) through a link under a plain way: %q, %v", slug, p, err)
		}
		if _, err := st.Stat(ctx, slug); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Stat(%q) through a link under a plain way: %v", slug, err)
		}
	}
	if p, err := st.PagePath(ctx, "main/new/deeper/c"); err != nil || p != filepath.Join(st.root, "main", "new", "deeper", "c.md") {
		t.Errorf("PagePath of a page to be made: %q, %v", p, err)
	}
	if err := os.Symlink("loop", filepath.Join(st.root, "main", "loop")); err != nil {
		t.Fatal(err)
	}
	if p, err := st.PagePath(ctx, "main/loop/c"); err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("PagePath through a link loop: %q, %v", p, err)
	}
	if err := os.Symlink("self.md", filepath.Join(st.root, "main", "self.md")); err != nil {
		t.Fatal(err)
	}
	if p, err := st.PagePath(ctx, "main/self"); errors.Is(err, storage.ErrNotExist) || !errors.Is(err, syscall.ELOOP) {
		t.Errorf("PagePath of a file that links to itself: %q, %v; want ELOOP, never not there", p, err)
	}
	notes := filepath.Join(st.root, "main", "notes")
	if err := os.Chmod(notes, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(notes, 0o755) })
	if _, err := os.Lstat(filepath.Join(notes, "main/a.md")); err == nil {
		t.Skip("the folder made unreadable can still be looked into (a user who reads every folder): the test asks nothing")
	}
	for _, slug := range []string{"main/notes/a", "main/notes/deep/b", "main/notes/none"} {
		if _, err := st.Stat(ctx, slug); err == nil || errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Stat(%q): %v", slug, err)
		}
		if p, err := st.PagePath(ctx, slug); err == nil || errors.Is(err, storage.ErrNotExist) {
			t.Errorf("PagePath(%q): %q, %v", slug, p, err)
		}
		if _, _, err := st.Read(ctx, slug); err == nil || errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Read(%q): %v", slug, err)
		}
		if there, err := storage.Exists(ctx, st, slug); there || err == nil {
			t.Errorf("Exists(%q): %v, %v", slug, there, err)
		}
	}
}
