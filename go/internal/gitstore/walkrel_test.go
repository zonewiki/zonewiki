package gitstore

import (
	"io/fs"
	"path/filepath"
	"testing"
	"testing/fstest"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// The walk cuts a page's rel off its path by prefix where the path is the
// root and a separator, and asks filepath.Rel where it isn't (root "/", a
// root with a trailing separator, a path outside it): the same rel, and so
// the same slugs, either way.
func TestTheWalksRelIsRelsEitherWay(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ root, p string }{
		{"/w", "/w/a.md"}, {"/w", "/w/notes/a.md"}, {"/w", "/wx/a.md"}, {"/w", "/x/a.md"}, {"/w", "/w"},
		{"/", "/a.md"}, {"/", "/notes/a.md"}, {"/w/", "/w/a.md"}, {"/w/", "/w/notes/a.md"},
	} {
		want, wantErr := filepath.Rel(c.root, c.p)
		got, err := relUnder(c.root, c.p)
		if got != filepath.ToSlash(want) || (err == nil) != (wantErr == nil) {
			t.Errorf("relUnder(%q, %q) = %q, %v; Rel gives %q, %v", c.root, c.p, got, err, want, wantErr)
		}
	}
	s := &Store{rules: storagetest.Rules()}
	entry, _ := fs.Stat(fstest.MapFS{"a.md": {}}, "a.md")
	d := fs.FileInfoToDirEntry(entry)
	for _, c := range []struct{ root, p, slug string }{
		{"/w", "/w/notes/a.md", "notes/a"}, {"/", "/notes/a.md", "notes/a"}, {"/w/", "/w/notes/a.md", "notes/a"},
		{"/w", "/w/_x/a.md", ""}, {"/", "/_x/a.md", ""},
	} {
		if slug, err := s.pageAt(storage.Whole(), c.root, c.p, d); slug != c.slug || err != nil {
			t.Errorf("pageAt(%q, %q) = %q, %v; want %q", c.root, c.p, slug, err, c.slug)
		}
	}
}
