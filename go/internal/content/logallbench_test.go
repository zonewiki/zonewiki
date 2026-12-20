package content

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// logAllBenchContent: content on n stores (main and n-1 others, each its
// own repository with its first commit and 64 more, dated 2020), then 60
// edits in main, newer than every other store's versions. Skipped
// without git, or on another store.
func logAllBenchContent(b *testing.B, n int) *Content {
	b.Helper()
	if _, err := exec.LookPath("git"); err != nil || store.OpenerInUse() != nil {
		b.Skip("no git, or the wiki kept in another store")
	}
	pages := map[string]string{"main/a": "# A\n"}
	keys := []storage.StoreKey{"main"}
	for i := 1; i < n; i++ {
		k := fmt.Sprintf("s%03d", i)
		pages[k+"/p"] = "# P\n"
		keys = append(keys, storage.StoreKey(k))
	}
	cn := testContent(b, pages)
	cn.SplitStores(place.SpaceStores, keys)
	cn.Cfg.Caps.History = true
	if err := cn.GitSetup(); err != nil {
		b.Fatal(err)
	}
	if keys := cn.HistoryKeys(); len(keys) != n { // the pages opened: a landing asks them
		b.Fatalf("HistoryKeys: %q", keys)
	}
	for _, k := range keys[1:] {
		logAllBenchOld(b, filepath.Join(cn.Cfg.Data, string(k)))
	}
	for i := range 60 {
		text := fmt.Sprintf("# A\n\n%d\n", i)
		if _, err := cn.LandWrites(context.Background(), store.Landing{User: "alice", Message: "Edit a",
			Writes: []storage.Write{{Rel: "main/a.md", Text: &text}}}); err != nil {
			b.Fatal(err)
		}
	}
	return cn
}

// logAllBenchOld: 64 commits dated 2020 on top of the repository dir's
// head, each changing old.md (git fast-import, one process), the work
// tree then reset to them.
func logAllBenchOld(b *testing.B, dir string) {
	b.Helper()
	git := func(stdin string, args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir, cmd.Stdin = dir, strings.NewReader(stdin)
		out, err := cmd.CombinedOutput()
		if err != nil {
			b.Fatalf("git %s in %s: %v, %s", args[0], dir, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	branch := git("", "symbolic-ref", "HEAD")
	var in strings.Builder
	for i := range 64 {
		text := fmt.Sprintf("old %d\n", i)
		fmt.Fprintf(&in, "commit %s\ncommitter Old <old@zone> %d +0000\ndata 4\nOld\n", branch, 1577836800+60*i)
		if i == 0 {
			fmt.Fprintf(&in, "from %s^0\n", branch)
		}
		fmt.Fprintf(&in, "M 100644 inline old.md\ndata %d\n%s\n", len(text), text)
	}
	git(in.String(), "fast-import", "--quiet")
	git("", "reset", "--hard", "-q")
	if n := git("", "rev-list", "--count", "HEAD"); n != "65" {
		b.Fatalf("%s holds %s commits; want 65", dir, n)
	}
}

// Changes' first page (50 rows) over 1, 50 and 200 stores, the rows all
// main's: the time it takes as the stores grow.
func BenchmarkLogAllChanges(b *testing.B) {
	for _, n := range []int{1, 50, 200} {
		cn := logAllBenchContent(b, n)
		alice := access.AsUser("alice")
		if got, err := cn.WikiChanges(alice, history.ChangesOf{}, 50); err != nil || len(got) != 50 {
			b.Fatalf("%d stores: %d rows, %v", n, len(got), err)
		}
		b.Run(fmt.Sprintf("stores=%d", n), func(b *testing.B) {
			for b.Loop() {
				if _, err := cn.WikiChanges(alice, history.ChangesOf{}, 50); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
