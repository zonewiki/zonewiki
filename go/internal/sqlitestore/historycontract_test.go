//go:build sqlitestore

package sqlitestore

import (
	"context"
	"crypto/sha256"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// sqliteHandEdit: text written at rel as no Land writes it (the SQLite
// store has no files to edit by hand: a row another program changed):
// its blob, no writer, the landed blob kept (none for a new rel).
func sqliteHandEdit(t *testing.T, s *Store, rel, text string) {
	t.Helper()
	sum := sha256.Sum256([]byte(text))
	if _, err := s.write.Exec("INSERT OR IGNORE INTO blobs (sha256, size, data) VALUES (?, ?, ?)", sum[:], len(text), []byte(text)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.write.Exec("UPDATE meta SET value = value + 1 WHERE key = 'stamp'"); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixNano()
	_, err := s.write.Exec(`INSERT INTO entries (rel, fold, kind, blob, stamp, modified, created, size)
		SELECT ?, ?, ?, id, (SELECT value FROM meta WHERE key = 'stamp'), ?, ?, size FROM blobs WHERE sha256 = ?
		ON CONFLICT (rel) DO UPDATE SET blob = excluded.blob, stamp = excluded.stamp, modified = excluded.modified, size = excluded.size, writer = NULL`,
		rel, fold(rel), s.kindOf(rel), now, now, sum[:])
	if err != nil {
		t.Fatal(err)
	}
}

// sqliteHistoryWrites: the writes of a contract's step: each move (with
// Put's text for its rel, where it has one; Durable where the step puts
// its source again or removes its place, as a segment names a path
// once), each other put, each removal.
func sqliteHistoryWrites(st storagetest.HistoryStep) []storage.Write {
	var ws []storage.Write
	for _, to := range slices.Sorted(maps.Keys(st.Move)) {
		_, retaken := st.Put[st.Move[to]]
		w := storage.Write{Rel: to, From: st.Move[to], Durable: retaken || slices.Contains(st.Remove, to)}
		if text, ok := st.Put[to]; ok {
			w.Text = &text
		}
		ws = append(ws, w)
	}
	for _, rel := range slices.Sorted(maps.Keys(st.Put)) {
		if _, moved := st.Move[rel]; !moved {
			ws = append(ws, storage.Write{Rel: rel, Text: storagetest.Text(st.Put[rel])})
		}
	}
	for _, rel := range st.Remove {
		ws = append(ws, storage.Write{Rel: rel})
	}
	return ws
}

// sqliteHistoryMake: storagetest's HistoryKit.Make for the SQLite store:
// each step a Land (one that writes nothing a versions row put by hand,
// as Land makes none), its times set after; unversioned's files edited
// by hand. Its rules take any file Land is handed (a task file, a file
// at a folder's name), as a tree of files holds what it holds.
func sqliteHistoryMake(t *testing.T, rules storage.NameRules, steps []storagetest.HistoryStep, unversioned map[string]string) (storage.History, []storage.Version) {
	rules.File = func(string) bool { return true }
	s := sqliteWith(t, rules, storage.Hooks{}, nil)
	var vs []storage.Version
	for _, st := range steps {
		var v storage.Version
		if ws := sqliteHistoryWrites(st); len(ws) > 0 {
			d, err := s.Land(context.Background(), storage.Landing{User: st.User, Message: st.Message, Writes: ws})
			if err != nil || d.Version == "" {
				t.Fatalf("step %q: %+v %v", st.Message, d, err)
			}
			v = d.Version
		} else {
			res, err := s.write.Exec("INSERT INTO versions (at, author, email, message) VALUES (0, ?, '', ?)", st.User, st.Message)
			if err != nil {
				t.Fatal(err)
			}
			id, _ := res.LastInsertId()
			v = versionID(id)
		}
		var authorAt any
		if !st.AuthorAt.IsZero() {
			authorAt = st.AuthorAt.Format(time.RFC3339Nano)
		}
		if _, err := s.write.Exec("UPDATE versions SET at = ?, author_at = ? WHERE id = ?", st.At.UnixNano(), authorAt, string(v)); err != nil {
			t.Fatal(err)
		}
		vs = append(vs, v)
	}
	for _, rel := range slices.Sorted(maps.Keys(unversioned)) {
		sqliteHandEdit(t, s, rel, unversioned[rel])
	}
	return s, vs
}

// sqliteLoseRow: the row of table whose id is id deleted, as a broken
// disk or another program loses one: the foreign keys that hold it
// turned off for it.
func sqliteLoseRow(t *testing.T, s *Store, table string, id any) {
	t.Helper()
	conn, err := s.write.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, q := range []string{"PRAGMA foreign_keys = OFF", "DELETE FROM " + table + " WHERE id = ?", "PRAGMA foreign_keys = ON"} {
		var args []any
		if q[0] == 'D' {
			args = []any{id}
		}
		if res, err := conn.ExecContext(context.Background(), q, args...); err != nil {
			t.Fatal(q, err)
		} else if n, _ := res.RowsAffected(); q[0] == 'D' && n != 1 {
			t.Fatalf("%s %v: %d rows", q, id, n)
		}
	}
}

// sqliteHistoryKit: the SQLite store's HistoryKit (no merges: Land makes
// none).
var sqliteHistoryKit = storagetest.HistoryKit{
	Make:  sqliteHistoryMake,
	Break: func(t *testing.T, h storage.History) { h.(*Store).Close() },
	LoseVersion: func(t *testing.T, h storage.History, v storage.Version) {
		sqliteLoseRow(t, h.(*Store), "versions", string(v))
	},
	LoseText: func(t *testing.T, h storage.History, v storage.Version, rel string) {
		s := h.(*Store)
		id, _, _, err := blobAt(context.Background(), s.read, s.rules, v, rel)
		if err != nil {
			t.Fatal(err)
		}
		sqliteLoseRow(t, s, "blobs", id)
	},
}

// The SQLite store holds the history's contract.
func TestSqlitestoreHoldsTheHistorysContract(t *testing.T) {
	t.Parallel()
	storagetest.RunHistory(t, sqliteHistoryKit)
}

// The SQLite store names each draft's writer in Unversioned.
func TestSqlitestoreHoldsTheHistoryWritersContract(t *testing.T) {
	t.Parallel()
	storagetest.RunHistoryWriters(t, "sqlite", func(t *testing.T, rules storage.NameRules, hooks storage.Hooks, files map[string]string) storage.Pages {
		return sqliteWith(t, rules, hooks, files)
	}, func(t *testing.T, st storage.Pages, rel, text string) { sqliteHandEdit(t, st.(*Store), rel, text) })
}

// The writer column holds a draft's writers newline-joined, the last
// last: a single name, as the store wrote before, reads as a set of one
// and is joined as one; a Land that fails after writing the rel rolls
// back and leaves the set.
func TestSqlitestoreWriterColumnHoldsTheWriters(t *testing.T) {
	t.Parallel()
	s := sqliteWith(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"a.md": "# A\n"})
	ctx := context.Background()
	draft := func(user, text string) {
		t.Helper()
		if _, err := s.Land(ctx, storage.Landing{User: user, Draft: true, Writes: []storage.Write{{Rel: "a.md", Text: storagetest.Text(text)}}}); err != nil {
			t.Fatalf("%s's draft: %v", user, err)
		}
	}
	writers := func() string {
		t.Helper()
		us, err := s.Unversioned(ctx, storage.UnversionedAsk{Rel: "a.md"})
		if err != nil || len(us) != 1 {
			t.Fatalf("Unversioned of a.md: %+v, %v", us, err)
		}
		return strings.Join(us[0].Writers, ",")
	}
	draft("bob", "# A\nbob's\n")
	if _, err := s.write.Exec("UPDATE entries SET writer = 'alice' WHERE rel = 'a.md'"); err != nil {
		t.Fatal(err)
	}
	if got := writers(); got != "alice" {
		t.Errorf("an old single name: %q, want alice", got)
	}
	draft("bob", "# A\nbob's again\n")
	var column string
	if err := s.write.QueryRow("SELECT writer FROM entries WHERE rel = 'a.md'").Scan(&column); err != nil || column != "alice\nbob" {
		t.Errorf("the column after bob joined: %q, %v; want alice and bob, a line each", column, err)
	}
	if _, err := s.Land(ctx, storage.Landing{User: "carol", Message: "fails", Writes: []storage.Write{{Rel: "a.md", Text: storagetest.Text("# A\ncarol's\n")}, {Rel: "gone.md"}}}); err == nil {
		t.Fatal("a Land removing what isn't there: no error")
	}
	if got := writers(); got != "alice,bob" {
		t.Errorf("after a Land that failed: %q, want alice,bob", got)
	}
}
