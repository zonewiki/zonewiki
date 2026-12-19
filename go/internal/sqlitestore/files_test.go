//go:build sqlitestore

package sqlitestore

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// A file whose chunks aren't all there, or one of which is cut short, is
// an error to Open (told before anything is read), and a chunk lost after
// the open an error to the Read that comes to it: never fewer bytes, nor
// "not there".
func TestSqlitestoreFilesRefuseLostChunks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	text := strings.Repeat("0123456789abcdef", 3<<16) // 3 MiB: three chunks
	for name, broken := range map[string]string{
		"a chunk gone":     "DELETE FROM chunks WHERE n = 1",
		"a chunk cut":      "UPDATE chunks SET data = substr(data, 1, 10) WHERE n = 2",
		"a chunk too many": "INSERT INTO chunks (blob, n, data) SELECT blob, 3, data FROM chunks WHERE n = 0",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := sqliteWith(t, storagetest.Rules(), storage.Hooks{}, nil)
			if _, err := s.Land(ctx, storage.Landing{User: "alice", Writes: []storage.Write{{Rel: layouttest.Uploads(layouttest.Main, "big.bin"), Text: storagetest.Text(text)}}}); err != nil {
				t.Fatal(err)
			}
			if _, err := s.write.Exec(broken); err != nil {
				t.Fatal(err)
			}
			if f, err := s.Files().Open(ctx, layouttest.Uploads(layouttest.Main, "big.bin")); err == nil || errors.Is(err, storage.ErrNotExist) {
				t.Errorf("Open: %v; want an error that isn't ErrNotExist", err)
				if f != nil {
					f.Close()
				}
			}
		})
	}
	for name, broken := range map[string]string{
		"a chunk lost after the open": "DELETE FROM chunks WHERE n = 2",
		"a chunk cut after the open":  "UPDATE chunks SET data = substr(data, 1, 10) WHERE n = 1",
	} {
		t.Run(name, func(t *testing.T) { sqliteFilesBrokenAfterOpen(t, text, broken) })
	}
}

// sqliteFilesBrokenAfterOpen: a file of text landed and opened, then its
// chunks broken by the statement broken: reading it through fails.
func sqliteFilesBrokenAfterOpen(t *testing.T, text, broken string) {
	t.Parallel()
	ctx := context.Background()
	s := sqliteWith(t, storagetest.Rules(), storage.Hooks{}, nil)
	if _, err := s.Land(ctx, storage.Landing{User: "alice", Writes: []storage.Write{{Rel: layouttest.Uploads(layouttest.Main, "big.bin"), Text: storagetest.Text(text)}}}); err != nil {
		t.Fatal(err)
	}
	f, err := s.Files().Open(ctx, layouttest.Uploads(layouttest.Main, "big.bin"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := s.write.Exec(broken); err != nil {
		t.Fatal(err)
	}
	if b, err := io.ReadAll(f); err == nil {
		t.Errorf("read %d bytes and no error; want an error at the broken chunk", len(b))
	}
}

// An entry Entries can't read is named in its Skipped among Files, by its
// rel, so a caller can name the file and not the folder it lies in.
func TestEntriesNameAFileTheyCantRead(t *testing.T) {
	t.Parallel()
	s := sqliteWith(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"a/ok.bin": "ok"})
	sqliteFilesFailing(t, s, "a/f.bin")
	var seen []string
	err := s.Files().Entries(context.Background(), storage.Under("a"), func(e storage.Entry) bool {
		seen = append(seen, e.Rel)
		return true
	})
	var skipped *storage.Skipped
	if !errors.As(err, &skipped) || len(skipped.Files) != 1 || skipped.Files[0] != "a/f.bin" || len(seen) != 1 {
		t.Errorf("seen %q, %v", seen, err)
	}
}
