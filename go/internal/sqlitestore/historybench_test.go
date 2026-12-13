//go:build sqlitestore

package sqlitestore

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// sqliteHistoryBenchStore: a store whose first version adds files pages
// (pages/p<i>.md) and whose next versions each change one of them, as
// gitstore's historyBenchRepo makes its repository (ZONE_BENCH_HISTORY_
// COMMITS, _FILES; 2000 each), its rows put by hand in one transaction.
func sqliteHistoryBenchStore(b *testing.B) *Store {
	commits, files := 2000, 2000
	if n, err := strconv.Atoi(os.Getenv("ZONE_BENCH_HISTORY_COMMITS")); err == nil {
		commits = n
	}
	if n, err := strconv.Atoi(os.Getenv("ZONE_BENCH_HISTORY_FILES")); err == nil {
		files = n
	}
	s, err := Open(context.Background(), filepath.Join(b.TempDir(), "wiki.db"), storagetest.Rules(), Options{NoSync: true})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { s.Close() })
	tx, err := s.write.Begin()
	if err != nil {
		b.Fatal(err)
	}
	defer tx.Rollback()
	exec := func(q string, args ...any) {
		if _, err := tx.Exec(q, args...); err != nil {
			b.Fatal(q, err)
		}
	}
	for n := range commits {
		text := fmt.Sprintf("# P\nchange %d\n", n)
		sum := sha256.Sum256([]byte(text))
		exec("INSERT INTO blobs (id, sha256, size, data) VALUES (?, ?, ?, ?)", n+1, sum[:], len(text), []byte(text))
		exec("INSERT INTO versions (id, at, author, email, message) VALUES (?, ?, ?, '', ?)", n+1, int64(1_700_000_000+n)*1e9, "u"+strconv.Itoa(n%7), fmt.Sprintf("change %d", n))
		if n == 0 {
			for i := range files {
				exec("INSERT INTO changes (version, rel, how, blob) VALUES (1, ?, ?, 1)", fmt.Sprintf("pages/p%d.md", i), howAdded)
			}
			continue
		}
		exec("INSERT INTO changes (version, rel, how, blob, before) VALUES (?, ?, ?, ?, 1)", n+1, fmt.Sprintf("pages/p%d.md", n%files), howChanged, n+1)
	}
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}
	return s
}

// The SQLite store's history beside gitstore's BenchmarkGitstoreHistory:
// the Changes view's first page, a page's history (no Lines: B6.4d2), the
// whole log without files, and Changes of 400 versions (a page's every
// version at once). ZONE_BENCH_HISTORY_COMMITS=200000 for the large one.
func BenchmarkSqlitestoreHistory(b *testing.B) {
	s := sqliteHistoryBenchStore(b)
	head, err := s.Head(b.Context())
	if err != nil {
		b.Fatal(err)
	}
	newest, _ := versionOf(head)
	for name, ask := range map[string]storage.LogAsk{
		"ChangesFirstPage": {In: storage.Whole(), Files: true, Max: 50},
		"PageHistory":      {Rel: "pages/p1.md", Files: true, Moves: true, Max: 50},
		"WholeLog":         {In: storage.Whole()},
		"FolderLog":        {In: storage.Under("pages"), Max: 50},
	} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				n := 0
				if err := s.Log(b.Context(), ask, func(storage.Change) bool { n++; return true }); err != nil || n == 0 {
					b.Fatalf("Log: %d, %v", n, err)
				}
			}
		})
	}
	b.Run("Changes400", func(b *testing.B) {
		var ids []storage.Version
		for i := range min(400, newest) {
			ids = append(ids, versionID(newest-i*max(1, newest/400)))
		}
		for b.Loop() {
			n := 0
			if err := s.Changes(b.Context(), ids, storage.ChangesAsk{Moves: true}, func(storage.Change) bool { n++; return true }); err != nil || n != len(ids) {
				b.Fatalf("Changes: %d of %d, %v", n, len(ids), err)
			}
		}
	})
}
