//go:build sqlitestore

package sqlitestore

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// storeBenchPerFolder: how many pages a folder of storeBenchTree holds.
const storeBenchPerFolder = 100

// storeBenchTree: a wiki's folder at dir with pages pages, the one tree
// both stores are measured on: folders of storeBenchPerFolder pages at the
// top (f000/p000.md …), each page about 2 KB of markdown with a title,
// paragraphs and links to two other pages, each folder with an upload in
// its _assets (4 KB), task files at the top, a file put there by hand,
// and a .git folder, which is no content. The same pages give the same
// bytes.
func storeBenchTree(t testing.TB, dir string, pages int) {
	t.Helper()
	para := strings.Repeat("Some words of a page, as a wiki holds them, and a few more. ", 8) + "\n\n"
	files := map[string]string{
		"_tasks/tasks.json":  `[{"id":"1","title":"a task"}]`,
		"_tasks/closed.json": "[]",
		"handput/scan.pdf":   strings.Repeat("%PDF", 1024),
		".git/HEAD":          "ref: refs/heads/main\n",
	}
	for i := range pages {
		folder := fmt.Sprintf("f%03d", i/storeBenchPerFolder)
		files[fmt.Sprintf("%s/p%03d.md", folder, i%storeBenchPerFolder)] = fmt.Sprintf("# Page %d\n\n%s%s%sSee [[f%03d/p%03d]] and [[f%03d/p%03d]].\n",
			i, para, para, para, (i+7)%pages/storeBenchPerFolder, (i+7)%pages%storeBenchPerFolder, (i+31)%pages/storeBenchPerFolder, (i+31)%pages%storeBenchPerFolder)
		if i%storeBenchPerFolder == 0 {
			files[folder+"/_assets/image.png"] = strings.Repeat("\x89PNG", 1024)
		}
	}
	sqliteLoadWrite(t, dir, files)
}

// storeBenchSizes: the numbers of pages measured: ZONE_STOREBENCH_PAGES
// (comma separated, for a run that only shows the benchmark works) or
// section 5's 5,000 and 20,000.
func storeBenchSizes(b testing.TB) []int {
	b.Helper()
	text := os.Getenv("ZONE_STOREBENCH_PAGES")
	if text == "" {
		return []int{5000, 20000}
	}
	var sizes []int
	for _, part := range strings.Split(text, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n < 1 {
			b.Fatalf("ZONE_STOREBENCH_PAGES %q: no number of pages", text)
		}
		sizes = append(sizes, n)
	}
	return sizes
}

// storeBenchRSS: the process's resident memory now, in MB (VmRSS).
func storeBenchRSS(b *testing.B) float64 {
	b.Helper()
	f, err := os.Open("/proc/self/status")
	if err != nil {
		b.Fatal(err)
	}
	defer f.Close()
	for sc := bufio.NewScanner(f); sc.Scan(); {
		if kb, ok := strings.CutPrefix(sc.Text(), "VmRSS:"); ok {
			n, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(kb), "kB")), 64)
			if err != nil {
				b.Fatal(err)
			}
			return n / 1024
		}
	}
	b.Fatal("no VmRSS in /proc/self/status")
	return 0
}

// BenchmarkStores: the storage design's section 5, at the store: open, a
// Read of one page, Names, List, Texts (the whole wiki), Folders (the
// top), a Grep of the whole wiki for one page's title ignoring case, with
// the text it read (text-MB: 20,000 pages are about the 40 MB section 2
// gives a second), and Size, for the git store (git) and the SQLite store
// (sqlite) at 5,000 and 20,000 pages of storeBenchTree's tree
// (ZONE_STOREBENCH_PAGES other numbers), each with the process's resident
// memory after it (rss-MB), and before the first (baseline) after a GC
// that gives memory back. The SQLite store's database is the tree loaded
// (sqliteLoadTree); its open is Open and Close of it. The git store has
// no Size yet (onlyYet: B6.2b), nor a Grep (B6.5b2). Run each store and
// size in a process of its own, alternating, the trees and databases made
// in another before (TestStoreBenchPrepare), so that no process's memory
// holds what another did: scripts/storebench.sh.
func BenchmarkStores(b *testing.B) {
	sizes := storeBenchSizes(b)
	for _, kind := range []string{"git", "sqlite"} {
		b.Run(kind, func(b *testing.B) {
			for _, n := range sizes {
				b.Run(strconv.Itoa(n), func(b *testing.B) { storeBenchOps(b, kind, n) })
			}
		})
	}
}

// storeBenchTextMB: the bytes of every page's text in st, in MB.
func storeBenchTextMB(b *testing.B, st storage.Pages) float64 {
	b.Helper()
	size := 0
	if err := st.Texts(context.Background(), storage.Whole(), func(_ storage.PageInfo, text string) bool { size += len(text); return true }); err != nil {
		b.Fatal(err)
	}
	return float64(size) / 1e6
}

// storeBenchPrepare: the tree of n pages and its database (the tree
// loaded) made in the folder dir, as wiki and wiki.db.
func storeBenchPrepare(t testing.TB, dir string, n int) {
	t.Helper()
	ctx := context.Background()
	storeBenchTree(t, filepath.Join(dir, "wiki"), n)
	s, err := Open(ctx, filepath.Join(dir, "wiki.db"), storagetest.Rules(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if loaded, err := sqliteLoadTree(ctx, s, filepath.Join(dir, "wiki")); err != nil || loaded < n {
		t.Fatalf("loaded %d files of %d pages: %v", loaded, n, err)
	}
}

// storeBenchPrepared: the tree of n pages and its database for
// BenchmarkStores: those TestStoreBenchPrepare made in
// ZONE_STOREBENCH_DIR, in another process, so that neither the tree's
// making nor the load is in the measured process's memory; where that
// isn't set, made here (to see that the benchmark works: its memory then
// holds them).
func storeBenchPrepared(b *testing.B, n int) (dir, db string) {
	b.Helper()
	at := filepath.Join(os.Getenv("ZONE_STOREBENCH_DIR"), strconv.Itoa(n))
	if os.Getenv("ZONE_STOREBENCH_DIR") == "" {
		at = b.TempDir()
		storeBenchPrepare(b, at, n)
		b.Log("the tree and its database made in this process: its rss-MB holds them")
	} else if _, err := os.Stat(filepath.Join(at, "wiki.db")); err != nil {
		b.Fatalf("no database prepared for %d pages (TestStoreBenchPrepare): %v", n, err)
	}
	return filepath.Join(at, "wiki"), filepath.Join(at, "wiki.db")
}

// TestStoreBenchPrepare: BenchmarkStores' trees and databases made in
// ZONE_STOREBENCH_DIR (a folder of each size's, which must not be there
// yet), for each size of storeBenchSizes; skipped without it.
// scripts/storebench.sh runs it in a process before the measured ones.
func TestStoreBenchPrepare(t *testing.T) {
	root := os.Getenv("ZONE_STOREBENCH_DIR")
	if root == "" {
		t.Skip("ZONE_STOREBENCH_DIR not set: nothing to prepare")
	}
	for _, n := range storeBenchSizes(t) {
		dir := filepath.Join(root, strconv.Itoa(n))
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		storeBenchPrepare(t, dir, n)
	}
}

// TestSQLiteLoadPrepare: B7's whole-server measurement's database: the
// wiki's data folder ZONE_SQLITE_LOAD_FROM loaded into a new database at
// ZONE_SQLITE_LOAD_TO (sqliteLoadFolder: one there already is refused,
// never overwritten); skipped without both. The script that measures
// copies .zone and .zone-format beside it and starts the server on ZONE_STORE=sqlite.
func TestSQLiteLoadPrepare(t *testing.T) {
	from, to := os.Getenv("ZONE_SQLITE_LOAD_FROM"), os.Getenv("ZONE_SQLITE_LOAD_TO")
	if from == "" || to == "" {
		t.Skip("ZONE_SQLITE_LOAD_FROM or ZONE_SQLITE_LOAD_TO not set: nothing to load")
	}
	n, err := sqliteLoadFolder(context.Background(), from, to)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("loaded %d files of %s into %s", n, from, to)
}

// sqliteLoadFolder: the wiki's data folder from loaded (sqliteLoadTree)
// into a database made at to, which must not be there yet: one that is,
// or that can't be looked at, is an error and left as it is. A failed load
// leaves what it made at to for the caller to look at.
func sqliteLoadFolder(ctx context.Context, from, to string) (int, error) {
	if _, err := os.Lstat(to); !errors.Is(err, fs.ErrNotExist) {
		return 0, fmt.Errorf("%s: the database to load into must not be there yet (%v)", to, err)
	}
	if st, err := os.Stat(from); err != nil || !st.IsDir() {
		return 0, fmt.Errorf("%s: no wiki's data folder to load (%v)", from, err)
	}
	s, err := Open(ctx, to, storagetest.Rules(), Options{})
	if err != nil {
		return 0, err
	}
	n, err := sqliteLoadTree(ctx, s, from)
	if cerr := s.Close(); err == nil {
		err = cerr
	}
	return n, err
}

// The load hook on a small wiki: the database it makes opens and reads a
// page back; a database there already, or no folder to load, is refused
// and the database left as it was.
func TestSQLiteLoadPrepareLoadsAWiki(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	from, to := filepath.Join(dir, "wiki"), filepath.Join(dir, "wiki.db")
	sqliteLoadWrite(t, from, map[string]string{"notes/a.md": "# A\n\nloaded\n", ".zone/config.json": "{}", ".git/HEAD": "ref\n"})
	t.Setenv("ZONE_SQLITE_LOAD_FROM", from)
	t.Setenv("ZONE_SQLITE_LOAD_TO", to)
	TestSQLiteLoadPrepare(t)
	s, err := Open(ctx, to, storagetest.Rules(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	text, _, err := s.Read(ctx, "notes/a")
	if err != nil || text != "# A\n\nloaded\n" {
		t.Errorf("notes/a read back %q, %v", text, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(to)
	if err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, "empty.db") // a file SQLite would take as a new database
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, at := range [][2]string{{from, to}, {from, empty}, {filepath.Join(dir, "none"), filepath.Join(dir, "other.db")}} {
		if n, err := sqliteLoadFolder(ctx, at[0], at[1]); err == nil || n != 0 {
			t.Errorf("load of %s into %s: %d files, %v; want refused", at[0], at[1], n, err)
		}
	}
	if after, err := os.ReadFile(to); err != nil || string(after) != string(before) {
		t.Errorf("the database there already changed by a refused load (%v)", err)
	}
	if st, err := os.Stat(empty); err != nil || st.Size() != 0 {
		t.Errorf("the empty file there already written by a refused load (%v)", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "other.db")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a refused load made its database: %v", err)
	}
}

// storeBenchOps: BenchmarkStores' operations on the store kind over a
// tree of n pages.
func storeBenchOps(b *testing.B, kind string, n int) {
	ctx, rules := context.Background(), storagetest.Rules()
	dir, db := storeBenchPrepared(b, n)
	open := func() (storage.Pages, func()) {
		if kind == "git" {
			g, err := gitstore.Open(dir, rules, gitstore.Options{})
			if err != nil {
				b.Fatal(err)
			}
			return g, func() {}
		}
		s, err := Open(ctx, db, rules, Options{})
		if err != nil {
			b.Fatal(err)
		}
		return s, func() { s.Close() }
	}
	runtime.GC()
	debug.FreeOSMemory()
	b.Run("baseline", func(b *testing.B) {
		for b.Loop() {
		}
		b.ReportMetric(storeBenchRSS(b), "rss-MB")
	})
	st, done := open()
	defer done()
	page := fmt.Sprintf("f%03d/p%03d", n/2/storeBenchPerFolder, n/2%storeBenchPerFolder)
	title := fmt.Sprintf("page %d$", n/2)
	count := func(err error, seen, want int) {
		if err != nil || seen != want {
			b.Fatalf("%d pages, %v; want %d", seen, err, want)
		}
	}
	ops := []struct {
		name string
		run  func()
	}{
		{"open", func() { _, done := open(); done() }},
		{"read", func() {
			if _, _, err := st.Read(ctx, page); err != nil {
				b.Fatal(err)
			}
		}},
		{"names", func() {
			seen := 0
			count(st.Names(ctx, storage.Whole(), func(string) bool { seen++; return true }), seen, n)
		}},
		{"list", func() {
			seen := 0
			count(st.List(ctx, storage.Whole(), func(storage.PageInfo) bool { seen++; return true }), seen, n)
		}},
		{"texts", func() {
			seen := 0
			count(st.Texts(ctx, storage.Whole(), func(storage.PageInfo, string) bool { seen++; return true }), seen, n)
		}},
		{"folders", func() {
			if _, err := st.Folders(ctx, ""); err != nil {
				b.Fatal(err)
			}
		}},
		{"grep", func() {
			hits, err := st.(storage.Grepper).Grep(ctx, storage.GrepAsk{Pattern: title, IgnoreCase: true, In: storage.Whole()})
			if err != nil || len(hits) != 1 {
				b.Fatalf("%q: %v, %v", title, hits, err)
			}
		}},
		{"size", func() {
			if size, err := st.(storage.Store).Size(ctx); err != nil || size == 0 {
				b.Fatal(size, err)
			}
		}},
	}
	for _, op := range ops {
		b.Run(op.name, func(b *testing.B) {
			if kind == "git" && op.name == "size" {
				b.Skip("the git store has no Size yet (onlyYet: B6.2b)")
			}
			if kind == "git" && op.name == "grep" {
				b.Skip("the git store greps with B6.5b2")
			}
			for b.Loop() {
				op.run()
			}
			b.ReportMetric(storeBenchRSS(b), "rss-MB")
			if op.name == "grep" {
				b.ReportMetric(storeBenchTextMB(b, st), "text-MB")
			}
		})
	}
}
