//go:build sqlitestore

package sqlitestore

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// The history's stamp moves with every Landing, a version of removals
// alone too, a draft, and the removal of a draft never landed (no
// version's files change, Unversioned does); it holds where nothing
// landed; a store that fails answers an error.
func TestSqlitestoreHistoryStampMovesWithEveryLanding(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := sqliteWith(t, storagetest.Rules(), storage.Hooks{}, nil)
	if head, err := s.Head(ctx); head != "" || err != nil {
		t.Errorf("Head of a new store: %q %v, want none", head, err)
	}
	stamp := func() storage.Stamp {
		t.Helper()
		st, err := s.Stamp(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	before := stamp()
	if stamp() != before {
		t.Error("the stamp moved with nothing landed")
	}
	for _, l := range []storage.Landing{
		{User: "alice", Message: "a", Writes: []storage.Write{{Rel: "a.md", Text: storagetest.Text("# A\n")}}},
		{User: "alice", Draft: true, Writes: []storage.Write{{Rel: "a.md", Text: storagetest.Text("# A\ndraft\n")}}},
		{User: "alice", Message: "gone", Writes: []storage.Write{{Rel: "a.md"}}},
		// a draft never landed, dropped: no version's files change, Unversioned does
		{User: "bob", Draft: true, Writes: []storage.Write{{Rel: "d.md", Text: storagetest.Text("# D\n")}}},
		{User: "bob", Message: "drop", Writes: []storage.Write{{Rel: "d.md"}}},
	} {
		if _, err := s.Land(ctx, l); err != nil {
			t.Fatal(err)
		}
		if now := stamp(); now == before {
			t.Errorf("the stamp held after %+v", l)
		} else {
			before = now
		}
	}
	s.Close()
	if _, err := s.Stamp(ctx); err == nil {
		t.Error("Stamp of a closed store: no error")
	}
}

// A file kept in chunks is read by the history a chunk at a time, byte
// for byte; a chunk lost is an error, never "not there".
func TestSqlitestoreHistoryReadsAFileInChunks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rules := storagetest.Rules()
	rules.File = func(string) bool { return true }
	s := sqliteWith(t, rules, storage.Hooks{}, nil)
	big := strings.Repeat("0123456789abcdef", chunkSize/16*2+100)
	d, err := s.Land(ctx, storage.Landing{User: "alice", Message: "big", Writes: []storage.Write{{Rel: layouttest.Uploads(layouttest.Main, "big.bin"), Text: &big}}})
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := s.CopyAt(ctx, d.Version, layouttest.Uploads(layouttest.Main, "big.bin"), &b); err != nil || b.String() != big {
		t.Fatalf("CopyAt of a file in chunks: %d bytes, %v; want %d", b.Len(), err, len(big))
	}
	if n, err := s.SizeAt(ctx, d.Version, layouttest.Uploads(layouttest.Main, "big.bin")); err != nil || n != int64(len(big)) {
		t.Errorf("SizeAt: %d %v", n, err)
	}
	if same, err := s.SameAt(ctx, d.Version, layouttest.Uploads(layouttest.Main, "big.bin")); err != nil || !same {
		t.Errorf("SameAt of the file as landed: %v %v", same, err)
	}
	if _, err := s.write.Exec("DELETE FROM chunks WHERE n = 1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TextAt(ctx, d.Version, layouttest.Uploads(layouttest.Main, "big.bin")); err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("TextAt with a chunk lost: %v, want a failure", err)
	}
}

// Log of a part of the wiki reads its versions a batch at a time: past
// the first batch, the versions of the part are all handed, newest first,
// and a lost version beyond the first batch fails the walk after the
// newer ones were handed.
func TestSqlitestoreLogWalksPastItsFirstBatch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := sqliteWith(t, storagetest.Rules(), storage.Hooks{}, nil)
	for i := range logBatch + 10 {
		rel := "b.md"
		if i%2 == 0 {
			rel = "notes/a.md"
		}
		if _, err := s.Land(ctx, storage.Landing{User: "alice", Message: "m", Writes: []storage.Write{{Rel: rel, Text: storagetest.Text(strings.Repeat("x", i+1))}}}); err != nil {
			t.Fatal(err)
		}
	}
	var got []storage.Version
	if err := s.Log(ctx, storage.LogAsk{In: storage.Under("notes")}, func(c storage.Change) bool { got = append(got, c.ID); return true }); err != nil {
		t.Fatal(err)
	}
	if len(got) != (logBatch+10)/2 || got[0] != versionID(logBatch+9) || got[len(got)-1] != "1" {
		t.Errorf("Log of notes/: %d versions, %q … %q", len(got), got[0], got[len(got)-1])
	}
	sqliteLoseRow(t, s, "versions", 3)
	n := 0
	err := s.Log(ctx, storage.LogAsk{In: storage.Whole()}, func(storage.Change) bool { n++; return true })
	if err == nil || errors.Is(err, storage.ErrNoVersion) || n < logBatch {
		t.Errorf("Log past a lost version: %v after %d versions, want a failure after the first batch", err, n)
	}
}
