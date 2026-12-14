//go:build sqlitestore

package sqlitestore

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// sqliteDiffLand: l landed in s, its version.
func sqliteDiffLand(t *testing.T, s *Store, l storage.Landing) storage.Version {
	t.Helper()
	if l.User == "" {
		l.User, l.Message = "alice", "m"
	}
	d, err := s.Land(context.Background(), l)
	if err != nil {
		t.Fatal(err)
	}
	return d.Version
}

// sqliteDiffRels: c's files as "How rel<from".
func sqliteDiffRels(c storage.Change) []string {
	var out []string
	for _, f := range c.Files {
		s := string(f.How) + " " + f.Rel
		if f.From != "" {
			s += "<" + f.From
		}
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

// A move chain in one Landing (a to b, a barrier, b to c) is stored as
// the one move from a to c, its lines a rename's; a swap (a to t, b to a,
// t to b) as two changes, as git finds one (both names stay).
func TestSqlitestoreHistoryMovesInOneLanding(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := sqliteWith(t, storagetest.Rules(), storage.Hooks{}, nil)
	sqliteDiffLand(t, s, storage.Landing{Writes: []storage.Write{
		{Rel: "a.md", Text: storagetest.Text("1\n2\n3\n")}, {Rel: "x.md", Text: storagetest.Text("x\n")}, {Rel: "y.md", Text: storagetest.Text("y\n")}}})
	chain := sqliteDiffLand(t, s, storage.Landing{Writes: []storage.Write{
		{Rel: "b.md", From: "a.md", Durable: true}, {Rel: "c.md", From: "b.md", Text: storagetest.Text("1\n2\nthree\n")}}})
	c, err := s.Change(ctx, chain)
	if got := sqliteDiffRels(c); err != nil || !slices.Equal(got, []string{"R c.md<a.md"}) {
		t.Errorf("the chain's change: %q %v, want the move from a.md to c.md", got, err)
	}
	var lines []storage.FileChange
	err = s.Log(ctx, storage.LogAsk{Rel: "c.md", Moves: true, Lines: true}, func(c storage.Change) bool { lines = append(lines, c.Files...); return true })
	if err != nil || len(lines) != 1 || lines[0].Added != 1 || lines[0].Deleted != 1 {
		t.Errorf("the chain's lines: %+v %v, want +1 -1", lines, err)
	}
	for rel, want := range map[string]storage.FileChange{"c.md": {Rel: "c.md", How: storage.Added, Added: 3}, "a.md": {Rel: "a.md", How: storage.Removed, Deleted: 3}} {
		var got []storage.FileChange
		err := s.Log(ctx, storage.LogAsk{Rel: rel, Lines: true}, func(c storage.Change) bool { got = append(got, c.Files...); return true })
		if err != nil || !slices.Contains(got, want) {
			t.Errorf("the chain's lines of %s without Moves: %+v %v, want %+v", rel, got, err, want)
		}
	}
	swap := sqliteDiffLand(t, s, storage.Landing{Writes: []storage.Write{
		{Rel: "t.md", From: "x.md", Durable: true}, {Rel: "x.md", From: "y.md", Durable: true}, {Rel: "y.md", From: "t.md"}}})
	if c, err := s.Change(ctx, swap); err != nil || !slices.Equal(sqliteDiffRels(c), []string{"M x.md", "M y.md"}) {
		t.Errorf("the swap's change: %q %v, want both changed", sqliteDiffRels(c), err)
	}
}

// A move from a name that a new file takes again in the same Landing (a
// to n, then a new a) is stored as git shows it: n added, a changed (no
// rename while its source stays), so a's log has one entry of a, with
// its own counts, never a removal or a move from it too.
func TestSqlitestoreHistoryMoveFromANameTakenAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := sqliteWith(t, storagetest.Rules(), storage.Hooks{}, nil)
	sqliteDiffLand(t, s, storage.Landing{Writes: []storage.Write{{Rel: "a.md", Text: storagetest.Text("1\n2\n3\n")}}})
	v := sqliteDiffLand(t, s, storage.Landing{Writes: []storage.Write{
		{Rel: "n.md", From: "a.md", Durable: true}, {Rel: "a.md", Text: storagetest.Text("new\n")}}})
	c, err := s.Change(ctx, v)
	if got := sqliteDiffRels(c); err != nil || !slices.Equal(got, []string{"A n.md", "M a.md"}) {
		t.Errorf("the change: %q %v, want n.md added and a.md changed", got, err)
	}
	for _, moves := range []bool{false, true} {
		var got []storage.FileChange
		err := s.Log(ctx, storage.LogAsk{Rel: "a.md", Moves: moves, Lines: true, Max: 1}, func(c storage.Change) bool {
			for _, f := range c.Files {
				if f.Rel == "a.md" || f.From == "a.md" {
					got = append(got, f)
				}
			}
			return true
		})
		want := storage.FileChange{Rel: "a.md", How: storage.Changed, Added: 1, Deleted: 3}
		if err != nil || len(got) != 1 || got[0] != want {
			t.Errorf("a.md's newest change (Moves %v): %+v %v, want %+v alone", moves, got, err, want)
		}
	}
}

// A diff whose side is lost (a version's text, the file's text now, a
// version row) or whose store is closed is an error, never "" or a side
// read as empty; so are a file's line counts of a lost text. A binary
// file's lines are -1, its diff git's "Binary files … differ".
func TestSqlitestoreHistoryDiffFailsClosed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := sqliteWith(t, storagetest.Rules(), storage.Hooks{}, nil)
	v1 := sqliteDiffLand(t, s, storage.Landing{Writes: []storage.Write{
		{Rel: "a.md", Text: storagetest.Text("# A\nold\n")}, {Rel: "b.md", Text: storagetest.Text("# B\n")}, {Rel: "_assets/p.png", Text: storagetest.Text("\x00one")}}})
	v2 := sqliteDiffLand(t, s, storage.Landing{Writes: []storage.Write{
		{Rel: "a.md", Text: storagetest.Text("# A\nnew\n")}, {Rel: "_assets/p.png", Text: storagetest.Text("\x00two")}}})
	if d, err := s.Diff(ctx, storage.DiffAsk{To: v2, FromRel: "_assets/p.png"}); err != nil || !strings.Contains(d, "Binary files a/_assets/p.png and b/_assets/p.png differ") {
		t.Errorf("a binary file's diff: %q %v", d, err)
	}
	var lines []storage.FileChange
	if err := s.Log(ctx, storage.LogAsk{Rel: "_assets/p.png", Lines: true}, func(c storage.Change) bool { lines = append(lines, c.Files...); return true }); err != nil || len(lines) != 5 {
		t.Errorf("a binary file's log: %+v %v, want its two versions' five files", lines, err)
	}
	for _, f := range lines {
		if f.Rel == "_assets/p.png" && (f.Added != -1 || f.Deleted != -1) {
			t.Errorf("a binary file's lines: %+v, want -1 -1", f)
		}
	}
	if _, err := s.Diff(ctx, storage.DiffAsk{From: v1, FromRel: "../x.md"}); !errors.Is(err, storage.ErrBadScope) {
		t.Errorf("Diff of a name outside: %v, want ErrBadScope", err)
	}
	old, _, _, err := blobAt(ctx, s.read, v1, "a.md")
	if err != nil {
		t.Fatal(err)
	}
	now, _, _, err := blobAt(ctx, s.read, v1, "b.md")
	if err != nil {
		t.Fatal(err)
	}
	sqliteDiffLand(t, s, storage.Landing{Draft: true, Writes: []storage.Write{{Rel: "a.md", Text: storagetest.Text("# A\ndraft\n")}}})
	var draft int64
	if err := s.read.QueryRowContext(ctx, "SELECT blob FROM entries WHERE rel = 'a.md'").Scan(&draft); err != nil {
		t.Fatal(err)
	}
	sqliteLoseRow(t, s, "blobs", old)
	sqliteLoseRow(t, s, "blobs", now)
	sqliteLoseRow(t, s, "blobs", draft)
	for _, ask := range []storage.DiffAsk{
		{From: v1, To: v2, FromRel: "a.md"}, {To: v2, FromRel: "a.md"}, // v1's text lost
		{From: v1, FromRel: "b.md"}, {FromRel: "b.md"}, // b.md's text lost, then and now
		{From: v2, FromRel: "a.md"}, {FromRel: "a.md"}, // the draft's text lost, now only
	} {
		if d, err := s.Diff(ctx, ask); err == nil || errors.Is(err, storage.ErrNotExist) || errors.Is(err, storage.ErrNoVersion) {
			t.Errorf("Diff(%+v) of a lost text: %q %v, want an error", ask, d, err)
		}
	}
	err = s.Log(ctx, storage.LogAsk{Rel: "a.md", Lines: true}, func(storage.Change) bool { return true })
	if err == nil || !strings.Contains(err.Error(), "lost") {
		t.Errorf("the lines of a lost text: %v, want an error", err)
	}
	sqliteLoseRow(t, s, "versions", 1)
	if d, err := s.Diff(ctx, storage.DiffAsk{To: v2, FromRel: "a.md"}); err == nil || errors.Is(err, storage.ErrNoVersion) {
		t.Errorf("Diff from a lost version: %q %v, want an error", d, err)
	}
	s.Close()
	if d, err := s.Diff(ctx, storage.DiffAsk{From: v2, FromRel: "a.md"}); err == nil {
		t.Errorf("Diff of a closed store: %q, no error", d)
	}
}

// A blob over git's big-file threshold (bigBlob, lowered here) is diffed
// and counted as binary, unread, as git does; the same blob still diffs
// as no difference. Not parallel: it sets bigBlob.
func TestSqlitestoreHistoryDiffTakesABigBlobForBinary(t *testing.T) {
	was := bigBlob
	bigBlob = 6
	t.Cleanup(func() { bigBlob = was })
	ctx := context.Background()
	s := sqliteWith(t, storagetest.Rules(), storage.Hooks{}, nil)
	v1 := sqliteDiffLand(t, s, storage.Landing{Writes: []storage.Write{
		{Rel: "a.md", Text: storagetest.Text("1\n2\n3\n4\n")}, {Rel: "s.md", Text: storagetest.Text("s\n")}}})
	v2 := sqliteDiffLand(t, s, storage.Landing{Writes: []storage.Write{{Rel: "a.md", Text: storagetest.Text("1\n2\n3\n4\n5\n")}}})
	d, err := s.Diff(ctx, storage.DiffAsk{From: v1, To: v2, FromRel: "a.md"})
	if err != nil || !strings.Contains(d, "Binary files a/a.md and b/a.md differ") {
		t.Errorf("the big blob's diff: %q %v, want git's binary line", d, err)
	}
	if d, err := s.Diff(ctx, storage.DiffAsk{From: v2, FromRel: "a.md"}); err != nil || d != "" {
		t.Errorf("the big blob against itself: %q %v, want no difference", d, err)
	}
	if d, err := s.Diff(ctx, storage.DiffAsk{From: v1, To: v2, FromRel: "s.md"}); err != nil || d != "" {
		t.Errorf("a small file kept: %q %v", d, err)
	}
	var got []storage.FileChange
	err = s.Log(ctx, storage.LogAsk{Rel: "a.md", Lines: true, Max: 1}, func(c storage.Change) bool { got = append(got, c.Files...); return true })
	if err != nil || len(got) != 1 || got[0].Added != -1 || got[0].Deleted != -1 {
		t.Errorf("the big blob's lines: %+v %v, want -1 -1 (binary)", got, err)
	}
}

// A move chain with a new file at its middle name in the same Landing (a
// to b, b to c, then a new b) is stored as git shows it: c moved from a,
// b added; never two moves from a. So is a name a chain passes through
// filled again by a move from elsewhere (a to d, d to e, x to d): e from
// a, d from x.
func TestSqlitestoreHistoryChainWithItsMiddleTakenAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := sqliteWith(t, storagetest.Rules(), storage.Hooks{}, nil)
	sqliteDiffLand(t, s, storage.Landing{Writes: []storage.Write{
		{Rel: "a.md", Text: storagetest.Text("1\n2\n3\n")}, {Rel: "p.md", Text: storagetest.Text("p\n")}, {Rel: "x.md", Text: storagetest.Text("x\n")}}})
	v := sqliteDiffLand(t, s, storage.Landing{Writes: []storage.Write{
		{Rel: "b.md", From: "a.md", Durable: true}, {Rel: "c.md", From: "b.md", Durable: true}, {Rel: "b.md", Text: storagetest.Text("new\n")}}})
	if c, err := s.Change(ctx, v); err != nil || !slices.Equal(sqliteDiffRels(c), []string{"A b.md", "R c.md<a.md"}) {
		t.Errorf("the change: %q %v, want c.md moved from a.md and b.md added", sqliteDiffRels(c), err)
	}
	v = sqliteDiffLand(t, s, storage.Landing{Writes: []storage.Write{
		{Rel: "d.md", From: "p.md", Durable: true}, {Rel: "e.md", From: "d.md", Durable: true}, {Rel: "d.md", From: "x.md"}}})
	if c, err := s.Change(ctx, v); err != nil || !slices.Equal(sqliteDiffRels(c), []string{"R d.md<x.md", "R e.md<p.md"}) {
		t.Errorf("the change: %q %v, want e.md moved from p.md and d.md from x.md", sqliteDiffRels(c), err)
	}
}

// A move whose file is written again later in the same Landing (across
// a barrier) stays a move, as git shows a similar text: only a removal
// or a move away from the name ends it.
func TestSqlitestoreHistoryMoveThenWrittenAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := sqliteWith(t, storagetest.Rules(), storage.Hooks{}, nil)
	sqliteDiffLand(t, s, storage.Landing{Writes: []storage.Write{{Rel: "a.md", Text: storagetest.Text("1\n2\n3\n4\n5\n")}}})
	v := sqliteDiffLand(t, s, storage.Landing{Writes: []storage.Write{
		{Rel: "b.md", From: "a.md", Durable: true}, {Rel: "b.md", Text: storagetest.Text("1\n2\n3\n4\n5\n6\n")}}})
	if c, err := s.Change(ctx, v); err != nil || !slices.Equal(sqliteDiffRels(c), []string{"R b.md<a.md"}) {
		t.Errorf("the change: %q %v, want b.md moved from a.md", sqliteDiffRels(c), err)
	}
	v = sqliteDiffLand(t, s, storage.Landing{Writes: []storage.Write{
		{Rel: "c.md", From: "b.md", Durable: true}, {Rel: "c.md"}}})
	if c, err := s.Change(ctx, v); err != nil || !slices.Equal(sqliteDiffRels(c), []string{"D b.md"}) {
		t.Errorf("the change: %q %v, want b.md removed", sqliteDiffRels(c), err)
	}
}

// A small file whose text is a big blob's stand-in (diffText's) still
// differs from that blob: the sides are told apart by blob, never by the
// stand-in's words. Not parallel: it sets bigBlob.
func TestSqlitestoreHistoryDiffTellsABigBlobFromItsStandIn(t *testing.T) {
	was := bigBlob
	bigBlob = 40
	t.Cleanup(func() { bigBlob = was })
	ctx := context.Background()
	s := sqliteWith(t, storagetest.Rules(), storage.Hooks{}, nil)
	big := strings.Repeat("line\n", 10)
	v1 := sqliteDiffLand(t, s, storage.Landing{Writes: []storage.Write{{Rel: "a.md", Text: &big}}})
	var id int64
	if err := s.read.QueryRowContext(ctx, "SELECT id FROM blobs WHERE size = ?", len(big)).Scan(&id); err != nil {
		t.Fatal(err)
	}
	standIn, err := diffText(ctx, s.read, id, "a.md")
	if err != nil || int64(len(standIn)) > bigBlob {
		t.Fatalf("the stand-in %q, %v: not one a small file can hold", standIn, err)
	}
	v2 := sqliteDiffLand(t, s, storage.Landing{Writes: []storage.Write{{Rel: "a.md", Text: &standIn}}})
	for _, ask := range []storage.DiffAsk{{From: v1, To: v2, FromRel: "a.md"}, {From: v1, FromRel: "a.md"}} {
		if d, err := s.Diff(ctx, ask); err != nil || !strings.Contains(d, "Binary files a/a.md and b/a.md differ") {
			t.Errorf("the big blob against its stand-in's text (%+v): %q %v, want git's binary line", ask, d, err)
		}
	}
}
