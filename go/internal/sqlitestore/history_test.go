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

// What isn't versioned is read of the part or the file asked alone: a
// damaged time in a draft of dev is an error to who asks of dev or of the
// whole, and nothing to who asks of another folder or file.
func TestSqlitestoreUnversionedReadsThePartAsked(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := sqliteWith(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/index.md": "# Home\n"})
	for _, rel := range []string{"dev/a.md", "dev-x/a.md", "main/b.md", "zeta/a.md"} {
		text := "# Draft\n"
		if _, err := s.Land(ctx, storage.Landing{User: "bob", Draft: true, Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.write.Exec("UPDATE entries SET modified = 'x' WHERE rel = 'dev/a.md'"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		ask  storage.UnversionedAsk
		want string // the rels; "" for an error
	}{
		{storage.UnversionedAsk{In: storage.Whole()}, ""},
		{storage.UnversionedAsk{In: storage.Under("main", "dev")}, ""},
		{storage.UnversionedAsk{Rel: "dev/a.md"}, ""},
		{storage.UnversionedAsk{In: storage.Under("zeta", "main")}, "main/b.md zeta/a.md"},
		{storage.UnversionedAsk{In: storage.Under("dev-x")}, "dev-x/a.md"},
		{storage.UnversionedAsk{Rel: "zeta/a.md"}, "zeta/a.md"},
	} {
		us, err := s.Unversioned(ctx, c.ask)
		var rels []string
		for _, u := range us {
			rels = append(rels, u.Rel)
		}
		if got := strings.Join(rels, " "); (err != nil) != (c.want == "") || got != c.want {
			t.Errorf("Unversioned(%+v): %q, %v; want %q", c.ask, got, err, c.want)
		}
	}
}

// The removals are read of the part asked alone, a page moved away by the
// name it left: the damaged row of dev's is an error to who asks of dev or
// of the whole, though the page lies in zeta now, and nothing to who asks
// of zeta or main.
func TestSqlitestoreDeletedReadsThePartAsked(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := sqliteWith(t, storagetest.Rules(), storage.Hooks{}, nil)
	text := "# P\n"
	for _, writes := range [][]storage.Write{
		{{Rel: "main/gone.md", Text: &text}, {Rel: "zeta/gone.md", Text: &text}, {Rel: "dev/out.md", Text: &text}},
		{{Rel: "main/gone.md"}, {Rel: "zeta/gone.md"}},
		{{Rel: "zeta/in.md", Text: &text, From: "dev/out.md"}},
	} {
		if _, err := s.Land(ctx, storage.Landing{User: "bob", Message: "Change", Writes: writes}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.write.Exec("PRAGMA foreign_keys = 0"); err != nil {
		t.Fatal(err)
	}
	res, err := s.write.Exec("UPDATE changes SET before = 'x' WHERE rel = 'zeta/in.md' AND how = 4")
	if err != nil {
		t.Fatal(err)
	}
	if n, err := res.RowsAffected(); n != 1 || err != nil {
		t.Fatalf("%d rows of the move damaged, %v", n, err)
	}
	for _, c := range []struct {
		in   storage.Scope
		want string // the rels; "" for an error
	}{
		{storage.Whole(), ""},
		{storage.Under("dev"), ""},
		{storage.Under("main", "zeta"), "main/gone.md zeta/gone.md"},
		{storage.Under("zeta"), "zeta/gone.md"},
	} {
		var rels []string
		err := s.Deleted(ctx, storage.DeletedAsk{In: c.in}, func(rm storage.Removal) bool {
			rels = append(rels, rm.Rel)
			return true
		})
		if got := strings.Join(rels, " "); (err != nil) != (c.want == "") || got != c.want {
			t.Errorf("Deleted(%+v): %q, %v; want %q", c.in, got, err, c.want)
		}
	}
}
