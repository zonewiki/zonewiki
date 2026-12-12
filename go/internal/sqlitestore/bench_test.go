//go:build sqlitestore

package sqlitestore

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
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
func storeBenchSizes(b *testing.B) []int {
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
// top) and Size, for the git store (git) and the SQLite store (sqlite) at
// 5,000 and 20,000 pages of storeBenchTree's tree (ZONE_STOREBENCH_PAGES
// other numbers), each with the process's resident memory after it
// (rss-MB). The SQLite store's database is the tree loaded
// (sqliteLoadTree), beside it; its open is Open and Close of it. The git
// store has no Size yet (onlyYet: B6.2b). Run each store in a process of
// its own, alternating, so that one's memory isn't the other's:
// scripts/storebench.sh.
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

// storeBenchOps: BenchmarkStores' operations on the store kind over a
// tree of n pages.
func storeBenchOps(b *testing.B, kind string, n int) {
	ctx, rules := context.Background(), storagetest.Rules()
	dir, db := filepath.Join(b.TempDir(), "wiki"), filepath.Join(b.TempDir(), "wiki.db")
	storeBenchTree(b, dir, n)
	open := func() (storage.Pages, func()) {
		if kind == "git" {
			g, err := gitstore.Open(dir, rules)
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
	if kind == "sqlite" {
		st, done := open()
		if loaded, err := sqliteLoadTree(ctx, st.(*Store), dir); err != nil || loaded < n {
			b.Fatalf("loaded %d files of %d pages: %v", loaded, n, err)
		}
		done()
	}
	st, done := open()
	defer done()
	page := fmt.Sprintf("f%03d/p%03d", n/2/storeBenchPerFolder, n/2%storeBenchPerFolder)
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
			for b.Loop() {
				op.run()
			}
			b.ReportMetric(storeBenchRSS(b), "rss-MB")
		})
	}
}
