//go:build sqlitestore

package sqlitestore

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// sqliteWith: a store in a new database under t's folder, opened with
// rules and hooks, holding files (rel to text) as rows put there by hand,
// not by Land: whatever the rules say of them, as a tree of files holds
// what it holds. Closed when t ends.
func sqliteWith(t *testing.T, rules storage.NameRules, hooks storage.Hooks, files map[string]string) *Store {
	t.Helper()
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "wiki.db"), rules, Options{Hooks: hooks})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	rels := slices.Sorted(func(yield func(string) bool) {
		for rel := range files {
			if !yield(rel) {
				return
			}
		}
	})
	for i, rel := range rels {
		sqlitePut(t, s, rel, files[rel], i+1)
	}
	if _, err := s.write.Exec("UPDATE meta SET value = ? WHERE key = 'stamp'", len(rels)); err != nil {
		t.Fatal(err)
	}
	return s
}

// sqlitePut: an entry of text at rel, with stamp n, put by hand.
func sqlitePut(t *testing.T, s *Store, rel, text string, n int) {
	t.Helper()
	sum := sha256.Sum256([]byte(text))
	if _, err := s.write.Exec("INSERT OR IGNORE INTO blobs (sha256, size, data) VALUES (?, ?, ?)", sum[:], len(text), []byte(text)); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixNano()
	if _, err := s.write.Exec(`INSERT INTO entries (rel, fold, kind, blob, stamp, modified, created, size, landed)
		SELECT ?, ?, ?, id, ?, ?, ?, size, id FROM blobs WHERE sha256 = ?`, rel, fold(rel), s.kindOf(rel), n, now, now, sum[:]); err != nil {
		t.Fatal(err)
	}
}

// sqliteUnlistable: below rel, a page's entry the store can't read: its
// stamp and size are no numbers, as a row a broken disk or another
// program left.
func sqliteUnlistable(t *testing.T, st storage.Pages, rel string) {
	t.Helper()
	s := st.(*Store)
	sqlitePut(t, s, rel+"/x/p.md", "# P\n", 1<<30)
	if _, err := s.write.Exec("UPDATE entries SET stamp = 'broken', size = 'broken' WHERE rel = ?", rel+"/x/p.md"); err != nil {
		t.Fatal(err)
	}
}

// sqliteFilesFailing: the file rel, its entry's stamp and size no
// numbers (sqliteUnlistable's broken row).
func sqliteFilesFailing(t *testing.T, st storage.Pages, rel string) {
	t.Helper()
	s := st.(*Store)
	sqlitePut(t, s, rel, "locked", 1<<30)
	if _, err := s.write.Exec("UPDATE entries SET stamp = 'broken', size = 'broken' WHERE rel = ?", rel); err != nil {
		t.Fatal(err)
	}
}

// The SQLite store holds the pages' contract.
func TestSqlitestoreHoldsThePagesContract(t *testing.T) {
	t.Parallel()
	storagetest.RunPages(t, func(t *testing.T, rules storage.NameRules, files map[string]string) storage.Pages {
		return sqliteWith(t, rules, storage.Hooks{}, files)
	}, sqliteUnlistable)
}

// The SQLite store holds the store's contract: Land, Size, Taken.
func TestSqlitestoreHoldsTheStoresContract(t *testing.T) {
	t.Parallel()
	storagetest.RunStore(t, "sqlite", func(t *testing.T, rules storage.NameRules, hooks storage.Hooks, files map[string]string) storage.Pages {
		return sqliteWith(t, rules, hooks, files)
	}, sqliteUnlistable, sqliteFilesFailing)
}

// The SQLite store keeps no History yet (storagetest's historyYet: B6.4d).
func TestSqlitestoreHoldsTheHistorysContract(t *testing.T) {
	t.Parallel()
	storagetest.RunHistory(t, "sqlite", sqliteWith(t, storagetest.Rules(), storage.Hooks{}, nil), storagetest.HistoryKit{})
}

// A store whose database fails answers every method with an error, never
// "not there", an empty list, a size of 0 or a name free.
func TestSqlitestoreAnswersAFailedQueryWithAnError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := sqliteWith(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"index.md": "# Home\n", "notes/a.md": "# A\n"})
	s.Close()
	notThere := func(err error) bool { return err == nil || errors.Is(err, storage.ErrNotExist) }
	if _, _, err := s.Read(ctx, "index"); notThere(err) {
		t.Errorf("Read: %v", err)
	}
	if _, err := s.Stat(ctx, "index"); notThere(err) {
		t.Errorf("Stat: %v", err)
	}
	if there, err := storage.Exists(ctx, s, "index"); err == nil {
		t.Errorf("Exists: %v, no error", there)
	}
	if err := s.Names(ctx, storage.Whole(), func(string) bool { return true }); notThere(err) {
		t.Errorf("Names: %v", err)
	}
	if err := s.List(ctx, storage.In(""), func(storage.PageInfo) bool { return true }); notThere(err) {
		t.Errorf("List: %v", err)
	}
	if err := s.Texts(ctx, storage.Under("notes"), func(storage.PageInfo, string) bool { return true }); notThere(err) {
		t.Errorf("Texts: %v", err)
	}
	if got, err := s.Folders(ctx, ""); notThere(err) {
		t.Errorf("Folders: %q, %v", got, err)
	}
	if n, err := s.Size(ctx); err == nil {
		t.Errorf("Size: %d, no error", n)
	}
	if taken, err := s.Taken(ctx, "notes"); err == nil {
		t.Errorf("Taken: %v, no error", taken)
	}
	if d, err := s.Land(ctx, storage.Landing{Writes: []storage.Write{{Rel: "b.md", Text: storagetest.Text("x")}}}); err == nil || errors.Is(err, storage.ErrBusy) {
		t.Errorf("Land: %+v, %v", d, err)
	}
}

// A row the store can't read (a stamp or size that is no number, a blob
// whose bytes are missing or of another length) is an error to every
// read that meets it, and its size never 0.
func TestSqlitestoreReadsNoBrokenRowAsAPage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, q := range map[string]string{
		"a stamp that is no number": "UPDATE entries SET stamp = 'x' WHERE rel = 'notes/a.md'",
		"a stamp of 0":              "UPDATE entries SET stamp = 0 WHERE rel = 'notes/a.md'",
		"a size that is no number":  "UPDATE entries SET size = 'x' WHERE rel = 'notes/a.md'",
		"a size below 0":            "UPDATE entries SET size = -1 WHERE rel = 'notes/a.md'",
		"bytes of another length":   "UPDATE blobs SET data = 'longer than it was' WHERE id = (SELECT blob FROM entries WHERE rel = 'notes/a.md')",
		"bytes missing":             "UPDATE blobs SET data = NULL WHERE id = (SELECT blob FROM entries WHERE rel = 'notes/a.md')",
	} {
		s := sqliteWith(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"index.md": "# Home\n", "notes/a.md": "# A\n"})
		if _, err := s.write.Exec(q); err != nil {
			t.Fatal(name, err)
		}
		_, _, err := s.Read(ctx, "notes/a")
		terr := s.Texts(ctx, storage.Whole(), func(storage.PageInfo, string) bool { return true })
		if err == nil || terr == nil || errors.Is(err, storage.ErrNotExist) {
			t.Errorf("%s: Read %v, Texts %v", name, err, terr)
		}
		if strings.HasPrefix(name, "a s") {
			_, serr := s.Stat(ctx, "notes/a")
			nerr := s.Names(ctx, storage.Whole(), func(string) bool { return true })
			if serr == nil || nerr == nil {
				t.Errorf("%s: Stat %v, Names %v", name, serr, nerr)
			}
		}
		if strings.HasPrefix(name, "a size") {
			if n, err := s.Size(ctx); err == nil {
				t.Errorf("%s: Size %d, no error", name, n)
			}
		}
	}
}

// Another process's write lock held past the wait: ErrBusy, nothing
// written, Placing not called; the same Landing lands once the lock is
// gone, calling it once.
func TestSqlitestoreAnswersALockHeldByAnotherWithErrBusy(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "wiki.db")
	s, err := Open(ctx, path, storagetest.Rules(), Options{busy: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	other := sqliteRaw(t, path)
	conn, err := other.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	placed := 0
	l := storage.Landing{Writes: []storage.Write{{Rel: "a.md", Text: storagetest.Text("x")}}, Placing: func() func() { return func() { placed++ } }}
	if d, err := s.Land(ctx, l); !errors.Is(err, storage.ErrBusy) || len(d.Written) != 0 || placed != 0 {
		t.Errorf("%+v, %v, placed called %d times; want ErrBusy, Placing not called", d, err, placed)
	}
	if _, err := conn.ExecContext(ctx, "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if _, err := s.Land(ctx, l); err != nil || placed != 1 {
		t.Errorf("the same Landing after the lock: %v, placed called %d times", err, placed)
	}
	if text, _, err := s.Read(ctx, "a"); err != nil || text != "x" {
		t.Errorf("%q, %v", text, err)
	}
}

// A draft puts texts in place; a removal or a move it can't keep
// without a version, and refuses whole.
func TestSqlitestoreDraftsPutTextsOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := sqliteWith(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"a.md": "# A\n", "b.md": "# B\n"})
	for name, w := range map[string]storage.Write{"removal": {Rel: "b.md"}, "move": {Rel: "c.md", From: "b.md"}} {
		d, err := s.Land(ctx, storage.Landing{Draft: true, Writes: []storage.Write{{Rel: "a.md", Text: storagetest.Text("draft")}, w}})
		if err == nil || len(d.Written) != 0 {
			t.Errorf("a draft's %s: %+v, %v", name, d, err)
		}
		if text, _, _ := s.Read(ctx, "a"); text != "# A\n" {
			t.Errorf("a draft's %s: a.md is %q", name, text)
		}
	}
}

// What a version and a draft leave in the tables: the version's row and
// its changes (added, changed, removed, moved), the entries' landed blob
// and writer.
func TestSqlitestoreKeepsWhatAVersionChanged(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := sqliteWith(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"a.md": "# A\n", "b.md": "# B\n", "c.md": "# C\n"})
	if _, err := s.Land(ctx, storage.Landing{User: "bob", Draft: true, Writes: []storage.Write{{Rel: "d.md", Text: storagetest.Text("draft")}}}); err != nil {
		t.Fatal(err)
	}
	d, err := s.Land(ctx, storage.Landing{User: "alice", Message: "four", Writes: []storage.Write{
		{Rel: "a.md", Text: storagetest.Text("# A 2\n")}, {Rel: "b.md"}, {Rel: "e.md", From: "c.md"}, {Rel: "f.md", Text: storagetest.Text("new")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if author := sqliteAsk[string](t, s.read, "SELECT author || ':' || message FROM versions WHERE id = "+string(d.Version)); author != "alice:four" {
		t.Errorf("the version's row: %q", author)
	}
	rows, err := s.read.Query("SELECT rel, how, coalesce(from_rel, '') FROM changes WHERE version = ? ORDER BY rel", string(d.Version))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var rel, from string
		var how int
		rows.Scan(&rel, &how, &from)
		got = append(got, rel+" "+string(rune('0'+how))+" "+from)
	}
	if want := []string{"a.md 2 ", "b.md 3 ", "e.md 4 c.md", "f.md 1 "}; !slices.Equal(got, want) {
		t.Errorf("changes %q, want %q", got, want)
	}
	if n := sqliteAsk[int](t, s.read, "SELECT count(*) FROM entries WHERE writer IS NOT NULL OR landed IS NOT blob"); n != 1 {
		t.Errorf("%d entries unversioned, want d.md's alone", n)
	}
	if w := sqliteAsk[string](t, s.read, "SELECT writer FROM entries WHERE rel = 'd.md'"); w != "bob" {
		t.Errorf("the draft's writer %q", w)
	}
}

// sqliteDump: what the store's tables hold, in a line a row: what a Land
// that fails must leave byte for byte.
func sqliteDump(t *testing.T, s *Store) string {
	t.Helper()
	var b strings.Builder
	for _, q := range []string{
		"SELECT rel || ':' || blob || ':' || stamp || ':' || coalesce(landed, '-') || ':' || coalesce(writer, '-') FROM entries ORDER BY rel",
		"SELECT 'v' || id FROM versions ORDER BY id",
		"SELECT 'c' || version || rel FROM changes ORDER BY 1",
		"SELECT 'meta' || value FROM meta WHERE key = 'stamp'",
		"SELECT 'blobs' || count(*) FROM blobs",
	} {
		rows, err := s.write.Query(q)
		if err != nil {
			t.Fatal(q, err)
		}
		for rows.Next() {
			var x string
			rows.Scan(&x)
			b.WriteString(x + "\n")
		}
		if err := rows.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return b.String()
}

// A MayFail write whose failure ends the whole transaction (a disk full,
// as SQLITE_FULL, IOERR and NOMEM may; a trigger's RAISE(ROLLBACK)) fails
// the whole Land with its own error: nothing of it committed, no later
// write on its own, no version, no hook.
func TestSqlitestoreFailsWholeWhereAMayFailWriteEndsTheTransaction(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	big := strings.Repeat("z", 200000)
	for name, c := range map[string]struct {
		plant string
		write storage.Write
		says  string
	}{
		"a full disk": {"full", storage.Write{Rel: "notes/x.md", Text: &big, MayFail: true}, "full"},
		"a whole rollback": {"CREATE TRIGGER f BEFORE INSERT ON entries WHEN new.rel = 'notes/x.md' BEGIN SELECT RAISE(ROLLBACK, 'planted'); END",
			storage.Write{Rel: "notes/x.md", Text: storagetest.Text("x"), MayFail: true}, "planted"},
	} {
		hooked := 0
		s := sqliteWith(t, storagetest.Rules(), storage.Hooks{Landed: func(storage.Landing, storage.Landed) { hooked++ }},
			map[string]string{"index.md": "# Home\n", "notes/a.md": "# A\n", "notes/b.md": "# B\n"})
		plant := c.plant
		if plant == "full" {
			pages := sqliteAsk[int](t, s.write, "PRAGMA page_count")
			plant = fmt.Sprintf("PRAGMA max_page_count = %d", pages+3)
		}
		if _, err := s.write.Exec(plant); err != nil {
			t.Fatal(err)
		}
		was := sqliteDump(t, s)
		d, err := s.Land(ctx, storage.Landing{User: "u", Writes: []storage.Write{
			{Rel: "index.md", Text: storagetest.Text("before")}, c.write, {Rel: "notes/a.md", Text: storagetest.Text("after")}, {Rel: "notes/b.md"},
		}})
		if err == nil || !strings.Contains(err.Error(), c.says) || len(d.Written) != 0 || d.Version != "" || hooked != 0 {
			t.Errorf("%s: %+v, %v, the hook called %d times; want the write's own error, nothing written", name, d, err, hooked)
		}
		if now := sqliteDump(t, s); now != was {
			t.Errorf("%s: committed in part:\n%s\nwas\n%s", name, now, was)
		}
	}
}

// An entry whose blob row is gone (foreign keys off, another program) is
// an error to every read that meets it, never "not there" or a page fewer.
func TestSqlitestoreReadsAnEntryWithoutItsBlobAsAnError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := sqliteWith(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"index.md": "# Home\n", "notes/a.md": "# A\n"})
	conn, err := s.write.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"PRAGMA foreign_keys = OFF", "DELETE FROM blobs WHERE id = (SELECT blob FROM entries WHERE rel = 'notes/a.md')", "PRAGMA foreign_keys = ON"} {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	conn.Close()
	failed := func(err error) bool { return err != nil && !errors.Is(err, storage.ErrNotExist) }
	_, _, rerr := s.Read(ctx, "notes/a")
	_, serr := s.Stat(ctx, "notes/a")
	_, eerr := storage.Exists(ctx, s, "notes/a")
	nerr := s.Names(ctx, storage.Whole(), func(string) bool { return true })
	lerr := s.List(ctx, storage.Under("notes"), func(storage.PageInfo) bool { return true })
	terr := s.Texts(ctx, storage.Whole(), func(storage.PageInfo, string) bool { return true })
	if !failed(rerr) || !failed(serr) || !failed(eerr) || !failed(nerr) || !failed(lerr) || !failed(terr) {
		t.Errorf("Read %v, Stat %v, Exists %v, Names %v, List %v, Texts %v: want each an error", rerr, serr, eerr, nerr, lerr, terr)
	}
}

// A COMMIT that fails once Placing was called (the context ended inside
// it: database/sql rolls the transaction back, Commit fails) still calls
// the func Placing returned, once, and writes nothing.
func TestSqlitestoreCallsPlacedWhereItsCommitFails(t *testing.T) {
	t.Parallel()
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "wiki.db"), storagetest.Rules(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	placed := 0
	d, err := s.Land(ctx, storage.Landing{Writes: []storage.Write{{Rel: "a.md", Text: storagetest.Text("x")}},
		Placing: func() func() { cancel(); return func() { placed++ } }})
	if err == nil || placed != 1 {
		t.Errorf("%+v, %v; placed called %d times, want a failed COMMIT, once", d, err, placed)
	}
	if _, _, err := s.Read(context.Background(), "a"); !errors.Is(err, storage.ErrNotExist) {
		t.Errorf("a.md after a failed COMMIT: %v", err)
	}
}

// The SQLite store keeps no History yet, so no writers (historyYet: B6.4d).
func TestSqlitestoreHoldsTheHistoryWritersContract(t *testing.T) {
	t.Parallel()
	storagetest.RunHistoryWriters(t, "sqlite", func(t *testing.T, rules storage.NameRules, hooks storage.Hooks, files map[string]string) storage.Pages {
		return sqliteWith(t, rules, hooks, files)
	}, func(t *testing.T, _ storage.Pages, _, _ string) { t.Fatal("no hand edit without a History") })
}
