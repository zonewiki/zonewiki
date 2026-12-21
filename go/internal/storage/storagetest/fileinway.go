// A file where a folder on a page's way would be (a file "main/notes/raw", a
// page "main/notes/raw/x"): every store answers as the disk does, so a writer
// can tell "a file is in the way" from "nothing there".

package storagetest

import (
	"context"
	"errors"
	"syscall"
	"testing"
	"zonewiki/internal/storage"
)

// pagesPastAFile: a page whose way leads through a file is not there
// (ErrNotExist) and says why (syscall.ENOTDIR), to Read and Stat; Exists
// says not there, no error; a page that is merely missing beside the file
// says no ENOTDIR.
func pagesPastAFile(t *testing.T, ctx context.Context, make Maker) {
	st := make(t, Rules(), map[string]string{"main/index.md": "# Home\n", "main/notes/raw": "a file", "main/notes/a.md": "# A\n"})
	for _, slug := range []string{"main/notes/raw/x", "main/notes/raw/x/y"} {
		if text, at, err := st.Read(ctx, slug); !errors.Is(err, storage.ErrNotExist) || !errors.Is(err, syscall.ENOTDIR) || text != "" || !at.IsZero() {
			t.Errorf("Read %q: %q, %v, %v; want ErrNotExist with ENOTDIR", slug, text, at, err)
		}
		if pi, err := st.Stat(ctx, slug); !errors.Is(err, storage.ErrNotExist) || !errors.Is(err, syscall.ENOTDIR) || pi != (storage.PageInfo{}) {
			t.Errorf("Stat %q: %+v, %v; want ErrNotExist with ENOTDIR", slug, pi, err)
		}
		if there, err := storage.Exists(ctx, st, slug); there || err != nil {
			t.Errorf("Exists %q: %v, %v", slug, there, err)
		}
	}
	pagesBesideAFile(t, ctx, st)
}

// pagesBesideAFile: in pagesPastAFile's store, a page missing beside the
// file (or at its name) is not there without ENOTDIR, and one beside it
// reads.
func pagesBesideAFile(t *testing.T, ctx context.Context, st storage.Pages) {
	for _, slug := range []string{"main/notes/raw", "main/notes/missing", "main/missing/x"} {
		if _, err := st.Stat(ctx, slug); !errors.Is(err, storage.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			t.Errorf("Stat %q: %v; want ErrNotExist without ENOTDIR", slug, err)
		}
	}
	if text, _, err := st.Read(ctx, "main/notes/a"); err != nil || text != "# A\n" {
		t.Errorf("main/notes/a beside the file: %q, %v", text, err)
	}
}

// landFolderEmptied: a folder its last file left (removed, moved away)
// is no folder any more: a file may take its name, and a page under that
// file's name is past a file (ENOTDIR). So are the folders above it that
// it emptied, up to one with something else in it; the wiki itself stays
// when its last page goes.
func landFolderEmptied(t *testing.T, ctx context.Context, st landPages, _ *hooked) {
	steps := []storage.Landing{
		{Writes: []storage.Write{{Rel: "main/notes/sub/p.md", Text: Text("# P\n")}, {Rel: "main/notes/sub2/q.md", Text: Text("# Q\n")}}},
		{Writes: []storage.Write{{Rel: "main/notes/sub/p.md"}}},
		{Writes: []storage.Write{{Rel: "main/notes/q.md", From: "main/notes/sub2/q.md"}}},
		{Writes: []storage.Write{{Rel: "main/notes/sub", Text: Text("a file")}, {Rel: "main/notes/sub2", Text: Text("a file")}}},
	}
	for i, l := range steps {
		if _, err := st.Land(ctx, l); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
	}
	for _, slug := range []string{"main/notes/sub/p", "main/notes/sub2/q"} {
		if _, err := st.Stat(ctx, slug); !errors.Is(err, syscall.ENOTDIR) {
			t.Errorf("Stat %q: %v; want ENOTDIR", slug, err)
		}
	}
	if got, _ := bodyRead(t, ctx, st, "main/notes/sub2"); got != "a file" {
		t.Errorf("main/notes/sub2 holds %q", got)
	}
	landFoldersEmptiedUp(t, ctx, st)
}

// landFoldersEmptiedUp: removals and moves that empty folders several
// levels deep take each emptied one away (a file takes its name), one
// at the top too, never one a write of the Landing or another file still
// holds something in;
// a Landing removing every page leaves a wiki that lists none and lands.
func landFoldersEmptiedUp(t *testing.T, ctx context.Context, st landPages) {
	steps := []storage.Landing{
		{Writes: []storage.Write{{Rel: "main/a/b/c/x.md", Text: Text("x")}, {Rel: "main/a/y/z.png", Text: Text("z")},
			{Rel: "main/k/l/m/y.png", Text: Text("y")}, {Rel: "main/k/z.md", Text: Text("z")}, {Rel: "main/q/r/w.png", Text: Text("w")}}},
		{Writes: []storage.Write{{Rel: "main/a/b/c/x.md"}, {Rel: "main/a/y/z.png"}, {Rel: "main/a/n.md", Text: Text("n")}, {Rel: "main/n/y.png", From: "main/k/l/m/y.png"}, {Rel: "main/n/w.png", From: "main/q/r/w.png"}}},
		{Writes: []storage.Write{{Rel: "main/a/b", Text: Text("a file")}, {Rel: "main/a/y", Text: Text("a file")}, {Rel: "main/k/l", Text: Text("a file")}, {Rel: "main/q", Text: Text("a file")}}},
	}
	for i, l := range steps {
		if _, err := st.Land(ctx, l); err != nil {
			t.Fatalf("emptied up, step %d: %v", i, err)
		}
	}
	for rel, want := range map[string]string{"main/a/n.md": "n", "main/k/z.md": "z", "main/n/y.png": "y", "main/a/b": "a file", "main/a/y": "a file", "main/k/l": "a file", "main/n/w.png": "w", "main/q": "a file"} {
		if got, _ := bodyRead(t, ctx, st, rel); got != want {
			t.Errorf("%s holds %q, want %q", rel, got, want)
		}
	}
	var all []storage.Write
	for _, rel := range []string{"main/index.md", "main/notes/a.md", "main/notes/b.md", "main/notes/q.md", "main/notes/sub", "main/notes/sub2", "main/a/b", "main/a/y", "main/a/n.md", "main/k/l", "main/k/z.md", "main/n/y.png", "main/n/w.png", "main/q"} {
		all = append(all, storage.Write{Rel: rel})
	}
	if _, err := st.Land(ctx, storage.Landing{Writes: all}); err != nil {
		t.Fatalf("every file removed: %v", err)
	}
	if n, err := landCount(ctx, st); err != nil || n != 0 {
		t.Errorf("after every page went: %d pages, %v", n, err)
	}
	if _, err := st.Land(ctx, storage.Landing{Writes: []storage.Write{{Rel: "main/index.md", Text: Text("# Home\n")}}}); err != nil {
		t.Errorf("a page into the emptied wiki: %v", err)
	}
}

// landCount: the pages st lists in the whole wiki.
func landCount(ctx context.Context, st landPages) (int, error) {
	n := 0
	err := st.Names(ctx, storage.Whole(), func(string) bool { n++; return true })
	return n, err
}
