//go:build sqlitestore

package sqlitestore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// clearMarks: how often mark is in the database at path, its log and its
// index.
func clearMarks(t *testing.T, path, mark string) (n [3]int) {
	t.Helper()
	for i, of := range []string{"", "-wal", "-shm"} {
		b, err := os.ReadFile(path + of)
		if err != nil {
			t.Fatal(err)
		}
		n[i] = bytes.Count(b, []byte(mark))
	}
	return n
}

// clearExec: q run on the store's writing connection.
func clearExec(t *testing.T, s *Store, q string) {
	t.Helper()
	if _, err := s.write.Exec(q); err != nil {
		t.Fatal(q, err)
	}
}

// clearFill: dev and main filled in turns that split many pages (r's),
// what is dev's marked MARKMARK in names, texts, messages, drafts and
// uploads, texts short, on pages of their own and in chunks; part of it
// removed again.
func clearFill(t *testing.T, s *Store, r *rand.Rand) {
	t.Helper()
	for _, i := range r.Perm(900) {
		key, mark := "main", "KEPTKEPT"
		if i%3 == 0 {
			key, mark = "dev", "MARKMARK"
		}
		rel := fmt.Sprintf("%s/%s-%d-%04d.md", key, mark, r.Intn(1000), i)
		text := fmt.Sprint(i, strings.Repeat(mark, 1+r.Intn(4)))
		if i%5 == 0 {
			text = strings.Repeat(text, 100+r.Intn(300))
		}
		eraseLand(t, s, storage.Landing{Message: fmt.Sprint(mark, i), Writes: []storage.Write{eraseText(rel, text)}})
		if i%4 == 0 {
			eraseLand(t, s, storage.Landing{Message: fmt.Sprint(mark, i), Writes: []storage.Write{{Rel: rel}}})
		} else if i%7 == 0 {
			if _, err := s.Land(context.Background(), storage.Landing{User: "bob", Draft: true, Writes: []storage.Write{eraseText(rel, "draft "+text)}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	for key, mark := range map[string]string{"dev": "MARKMARK", "main": "KEPTKEPT"} {
		eraseLand(t, s, storage.Landing{Message: mark, Writes: []storage.Write{eraseText(key+"/"+mark+".bin", strings.Repeat(mark, (2*chunkSize+5000)/8))}})
	}
}

// After an erase and ClearErased nothing the space held is in any file of
// the database, whose other rows are as they were and which is whole: also
// where rows were moved between pages, or pages were freed before the
// erase, and in a second run.
func TestClearErasedLeavesNothingInTheFiles(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, before := range map[string]bool{"": false, "pages freed before": true} {
		for seed := range int64(3) {
			t.Run(fmt.Sprint(name, seed), func(t *testing.T) {
				t.Parallel()
				s, path := sqliteOpenFresh(t, Options{NoSync: true})
				clearFill(t, s, rand.New(rand.NewSource(seed)))
				if before {
					clearExec(t, s, "CREATE TABLE freed AS SELECT rel || rel AS rel FROM changes")
					clearExec(t, s, "DROP TABLE freed")
				}
				if err := s.EraseSpace(ctx, eraseUnmoved(t, s, "dev")); err != nil {
					t.Fatal(err)
				}
				if n := clearMarks(t, path, "MARKMARK"); n[1] == 0 {
					t.Errorf("erased, the marks are %v: the log should have some, or this shows nothing", n)
				}
				rows := eraseDump(t, s)
				kept := eraseReads(t, s, eraseUnmoved(t, s, "dev").Head, "main/KEPTKEPT.bin")
				for range 2 {
					if err := s.ClearErased(ctx); err != nil {
						t.Fatal(err)
					}
					if n := clearMarks(t, path, "MARKMARK"); n != [3]int{} {
						t.Errorf("the marks left in the database, its log and index: %v", n)
					}
				}
				if now := eraseDump(t, s); !slices.Equal(now, rows) {
					t.Error("the rows aren't as they were")
				}
				if now := eraseReads(t, s, eraseUnmoved(t, s, "dev").Head, "main/KEPTKEPT.bin"); now != kept || len(now) < 2*chunkSize {
					t.Error("another space's upload isn't as it was")
				}
				if whole := sqliteAsk[string](t, s.write, "PRAGMA integrity_check"); whole != "ok" {
					t.Errorf("the database: %s", whole)
				}
				if n := clearMarks(t, path, "KEPTKEPT"); n[0] == 0 || n[1] != 0 {
					t.Errorf("the other space's marks: %v", n)
				}
			})
		}
	}
}

// A reader that holds the log makes ClearErased wait, and answer ErrBusy
// where it doesn't let go, never that it is done; what it reads stays as
// it was, and another reads meanwhile.
func TestClearErasedWaitsForAReader(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, c := range map[string]struct {
		busy, held time.Duration
		want       error
	}{
		"held too long": {busy: 20 * time.Millisecond, held: time.Hour, want: storage.ErrBusy},
		"let go":        {busy: time.Minute, held: 50 * time.Millisecond},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, path := sqliteOpenFresh(t, Options{NoSync: true, busy: c.busy})
			eraseLand(t, s, storage.Landing{Message: "MARKMARK", Writes: []storage.Write{eraseText("dev/a.md", "MARKMARK")}})
			tx, err := s.read.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			var n int
			if err := tx.QueryRow("SELECT count(*) FROM versions").Scan(&n); err != nil {
				t.Fatal(err)
			}
			if err := s.EraseSpace(ctx, eraseUnmoved(t, s, "dev")); err != nil {
				t.Fatal(err)
			}
			timer := time.AfterFunc(c.held, func() { tx.Rollback() })
			defer timer.Stop()
			if err := s.ClearErased(ctx); !errors.Is(err, c.want) {
				t.Errorf("answered %v, want %v", err, c.want)
			}
			if c.want != nil {
				if n := clearMarks(t, path, "MARKMARK"); n[1] == 0 {
					t.Error("the log was free: no reader held it")
				}
				if err := tx.QueryRow("SELECT count(*) FROM entries").Scan(&n); err != nil || n != 1 {
					t.Errorf("the reader's entries %d, %v; want the one it had", n, err)
				}
				if n := sqliteAsk[int](t, s.read, "SELECT count(*) FROM entries"); n != 0 {
					t.Errorf("another reader's entries %d, want none", n)
				}
				tx.Rollback()
				if err := s.ClearErased(ctx); err != nil {
					t.Errorf("the reader gone: %v", err)
				}
			}
			if n := clearMarks(t, path, "MARKMARK"); n != [3]int{} {
				t.Errorf("the marks left: %v", n)
			}
		})
	}
}

// ClearErased while another process writes, with a log that can't be
// opened to be synced, or where the database can't be written anew, is an
// error with the rows as they were.
func TestClearErasedSaysWhatItCantClear(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, path := sqliteOpenFresh(t, Options{NoSync: true, busy: 20 * time.Millisecond})
	eraseLand(t, s, storage.Landing{Writes: []storage.Write{eraseText("main/a.md", "A")}})
	rows := eraseDump(t, s)
	other, err := sqliteRaw(t, path).Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	for _, q := range []string{"BEGIN IMMEDIATE", "ROLLBACK"} {
		if _, err := other.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
		if err := s.ClearErased(ctx); errors.Is(err, storage.ErrBusy) != (q == "BEGIN IMMEDIATE") {
			t.Errorf("another's %s: %v", q, err)
		}
	}
	s.path = path + "-none"
	if err := s.ClearErased(ctx); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the log not there: %v", err)
	}
	s.path = path
	clearExec(t, s, "PRAGMA writable_schema = ON")
	clearExec(t, s, "UPDATE sqlite_schema SET sql = 'CREATE INDEX broken' WHERE name = 'entries_fold'") // which only the VACUUM reads now
	if err := s.ClearErased(ctx); err == nil {
		t.Error("done, though the database can't be written anew")
	}
	if now := eraseDump(t, s); !slices.Equal(now, rows) {
		t.Errorf("the rows:\n%s\nwere\n%s", strings.Join(now, "\n"), strings.Join(rows, "\n"))
	}
}

// The log is asked for again where it is busy, up to emptyLogTries, and is
// cleared only once its cut is synced: at each try, the file empty then,
// and no other error asked again.
func TestClearErasedAsksAgainAndSyncsTheCut(t *testing.T) {
	t.Parallel()
	broken := errors.New("broken")
	for name, c := range map[string]struct {
		answers []error // the syncs', the last for good
		tries   int
		want    error
	}{
		"at once":         {answers: []error{nil}, tries: 1},
		"free at last":    {answers: []error{storage.ErrBusy, storage.ErrBusy, nil}, tries: 3},
		"busy throughout": {answers: []error{storage.ErrBusy}, tries: 3, want: storage.ErrBusy},
		"broken":          {answers: []error{broken}, tries: 1, want: broken},
	} {
		s, path := sqliteOpenFresh(t, Options{NoSync: true})
		tries := 0
		s.syncLog = func(f *os.File) error {
			if at, err := f.Stat(); err != nil || at.Size() != 0 || f.Name() != path+"-wal" {
				t.Errorf("%s: %s synced at %+v, %v; want the log, cut", name, f.Name(), at, err)
			}
			tries++
			return c.answers[min(tries, len(c.answers))-1]
		}
		eraseLand(t, s, storage.Landing{Writes: []storage.Write{eraseText("main/a.md", "A")}})
		if err := s.ClearErased(context.Background()); !errors.Is(err, c.want) || tries != c.tries {
			t.Errorf("%s: %v after %d tries, want %v after %d", name, err, tries, c.want, c.tries)
		}
	}
}

// The database written anew is a store as before: its settings, its ids'
// counter, its tables with none whose rows SQLite alone numbers (it would
// number them anew), and it opens again.
func TestClearErasedKeepsTheStore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, path := sqliteOpenFresh(t, Options{})
	clearFill(t, s, rand.New(rand.NewSource(1)))
	settings := func() (got []string) {
		for _, q := range []string{"PRAGMA user_version", "PRAGMA page_size", "PRAGMA journal_mode", "PRAGMA synchronous", "PRAGMA foreign_keys", "PRAGMA cache_size",
			"PRAGMA mmap_size", "PRAGMA auto_vacuum", "PRAGMA encoding", "SELECT seq FROM sqlite_sequence", "SELECT group_concat(sql) FROM (SELECT sql FROM sqlite_schema ORDER BY name)"} {
			got = append(got, q+": "+sqliteAsk[string](t, s.write, q))
		}
		return got
	}
	was, rows := settings(), eraseDump(t, s)
	if err := s.ClearErased(ctx); err != nil {
		t.Fatal(err)
	}
	if now := settings(); !slices.Equal(now, was) {
		t.Errorf("now %q\nwas %q", now, was)
	}
	if numbered := sqliteAsk[string](t, s.write, `SELECT coalesce(group_concat(l.name), '') FROM pragma_table_list l WHERE l.type IN ('table', 'virtual') AND NOT l.wr
		AND l.name NOT LIKE 'sqlite_%' AND NOT EXISTS (SELECT 1 FROM pragma_table_info(l.name) WHERE pk = 1 AND type = 'INTEGER')`); numbered != "" {
		t.Errorf("tables without an INTEGER PRIMARY KEY: %s", numbered)
	}
	s.Close()
	again, err := Open(ctx, path, storagetest.Rules(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if now := eraseDump(t, again); !slices.Equal(now, rows) {
		t.Error("opened again, the rows aren't as they were")
	}
}
