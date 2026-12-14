//go:build sqlitestore

package sqlitestore

import (
	"context"
	"errors"
	"syscall"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// A database of an earlier Zonewiki may hold a file and a page under its
// name ("notes/raw", "notes/raw/x.md"), which no tree can: both read as
// they are, a missing page past the file is ENOTDIR, a change of the page
// is refused whole (it leads through a file), and its removal is the way
// out, after which the file is written as any.
func TestSqlitestoreReadsAFileAndAPageUnderItFromAnEarlierDatabase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := sqliteWith(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"index.md": "# Home\n", "notes/raw": "a file", "notes/raw/x.md": "# X\n"})
	if text, _, err := s.Read(ctx, "notes/raw/x"); err != nil || text != "# X\n" {
		t.Errorf("the page under the file: %q, %v", text, err)
	}
	if f, err := s.Files().Open(ctx, "notes/raw"); err != nil {
		t.Errorf("the file: %v", err)
	} else {
		f.Close()
	}
	if _, err := s.Stat(ctx, "notes/raw/y"); !errors.Is(err, storage.ErrNotExist) || !errors.Is(err, syscall.ENOTDIR) {
		t.Errorf("a page missing past the file: %v; want ErrNotExist with ENOTDIR", err)
	}
	d, err := s.Land(ctx, storage.Landing{Writes: []storage.Write{{Rel: "index.md", Text: storagetest.Text("# New\n")}, {Rel: "notes/raw/x.md", Text: storagetest.Text("# Y\n")}}})
	if !errors.Is(err, storage.ErrBadName) || len(d.Written) != 0 {
		t.Errorf("a change of the page under the file: %+v, %v; want refused, ErrBadName", d, err)
	}
	if text, _, _ := s.Read(ctx, "index"); text != "# Home\n" {
		t.Errorf("index after the refused landing: %q", text)
	}
	if _, err := s.Land(ctx, storage.Landing{Writes: []storage.Write{{Rel: "notes/raw/x.md"}}}); err != nil {
		t.Fatalf("the page's removal: %v", err)
	}
	if _, err := s.Land(ctx, storage.Landing{Writes: []storage.Write{{Rel: "notes/raw", Text: storagetest.Text("b")}}}); err != nil {
		t.Errorf("the file written after: %v", err)
	}
}

// A lookup of the folders on a page's way that fails is the error, never
// "not there" (nothing in the way).
func TestSqlitestoreTakesNoFailedLookupOnAPagesWayForNothingThere(t *testing.T) {
	t.Parallel()
	s := sqliteWith(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"index.md": "# Home\n"})
	s.Close()
	if err := s.throughAFile(context.Background(), "notes/raw/x"); err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("a failed lookup: %v; want its error, not ErrNotExist", err)
	}
}
