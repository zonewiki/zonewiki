package gitstore

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// historyBenchEnv: the bench's repository, its commits and its imported
// files (ZONE_BENCH_HISTORY_REPO, _COMMITS, _FILES): made there where it
// isn't yet, and kept for internal/store's BenchmarkStoreHistoryToday to
// measure today's code on the same one.
func historyBenchEnv(b *testing.B) (dir string, commits, files int) {
	commits, files = 2000, 2000
	if n, err := strconv.Atoi(os.Getenv("ZONE_BENCH_HISTORY_COMMITS")); err == nil {
		commits = n
	}
	if n, err := strconv.Atoi(os.Getenv("ZONE_BENCH_HISTORY_FILES")); err == nil {
		files = n
	}
	if dir = os.Getenv("ZONE_BENCH_HISTORY_REPO"); dir == "" {
		dir = b.TempDir()
	}
	return dir, commits, files
}

// historyBenchRepo: in dir (where it has no .git yet), a wiki whose first
// commit imports files pages (main/pages/p<i>.md) and whose next commits each
// change one of them, by git fast-import, then a commit-graph as the
// wiki's packing writes.
func historyBenchRepo(b *testing.B, dir string, commits, files int) {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return
	}
	var in strings.Builder
	at := int64(1_700_000_000)
	commit := func(n int, body func()) {
		fmt.Fprintf(&in, "commit refs/heads/main\nauthor u%d <u%d@zone> %d +0000\ncommitter u <u@zone> %d +0000\ndata <<END\nchange %d\nEND\n", n%7, n%7, at+int64(n), at+int64(n), n)
		body()
		in.WriteString("\n")
	}
	commit(0, func() {
		for i := range files {
			fmt.Fprintf(&in, "M 100644 inline main/pages/p%d.md\ndata <<END\n# P%d\nline\nEND\n", i, i)
		}
	})
	for n := 1; n < commits; n++ {
		commit(n, func() {
			fmt.Fprintf(&in, "M 100644 inline main/pages/p%d.md\ndata <<END\n# P\nchange %d\nEND\n", n%files, n)
		})
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main", dir}, {"-C", dir, "fast-import", "--quiet"}, {"-C", dir, "reset", "-q", "--hard", "main"},
		{"-C", dir, "commit-graph", "write", "--reachable", "--changed-paths"}} {
		cmd := exec.Command("git", args...)
		if args[2] == "fast-import" {
			cmd.Stdin = strings.NewReader(in.String())
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			b.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
}

// The history as the new Log reads it (B6.4a1's measurements; today's
// code on the same repository is internal/store's
// BenchmarkStoreHistoryToday): the Changes view's first page (the whole
// wiki's newest 50 with their files) and a page's history (its versions
// with their files, moves and lines). Run one at a time on a quiet
// machine, with ZONE_BENCH_HISTORY_COMMITS=200000.
func BenchmarkGitstoreHistory(b *testing.B) {
	dir, commits, files := historyBenchEnv(b)
	historyBenchRepo(b, dir, commits, files)
	st, err := Open(dir, storagetest.Rules(), Options{})
	if err != nil {
		b.Fatal(err)
	}
	for name, ask := range map[string]storage.LogAsk{
		"ChangesFirstPage": {In: storage.Whole(), Files: true, Max: 50},
		"PageHistory":      {Rel: "main/pages/p1.md", Files: true, Moves: true, Lines: true, Max: 50},
	} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				n := 0
				if err := st.Log(b.Context(), ask, func(storage.Change) bool { n++; return true }); err != nil || n == 0 {
					b.Fatalf("Log: %d, %v", n, err)
				}
			}
		})
	}
}
