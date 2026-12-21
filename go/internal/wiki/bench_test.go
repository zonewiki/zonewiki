package wiki_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// BenchmarkWhoChanged: what saying who changed a page last costs a search
// (lastchange.go): the scan of the history that the first search starts
// (a history whose pages weren't all changed since its first commit, so
// read to its start), the commits since that a search after a commit asks
// git for, and a search when nothing moved; and git's log alone, which is
// most of the scan. Also the memory the pages' last commits take.
func BenchmarkWhoChanged(b *testing.B) {
	for _, size := range [][2]int{{1000, 5000}, {20000, 100000}} {
		pages, commits := size[0], size[1]
		b.Run(fmt.Sprintf("pages=%d,commits=%d", pages, commits), func(b *testing.B) {
			wk := benchHistory(b, pages, commits)
			rq := func() *shared.Req { return &shared.Req{User: access.AsUser("alice")} }
			old := history.LastCommitWait
			history.LastCommitWait = time.Hour
			b.Cleanup(func() { history.LastCommitWait = old })
			b.Run("scan", func(b *testing.B) {
				var before, after runtime.MemStats
				for range b.N {
					wk.Pages.LastCommits.Lock()
					wk.Pages.LastCommits.Wiki, wk.Pages.LastCommits.Pages = "", nil
					wk.Pages.LastCommits.Unlock()
					runtime.GC()
					runtime.ReadMemStats(&before)
					if wk.Pages.WhoChanged(rq()) == nil {
						b.Fatal("not known")
					}
					runtime.GC()
					runtime.ReadMemStats(&after)
				}
				b.ReportMetric(float64(after.HeapAlloc-min(before.HeapAlloc, after.HeapAlloc))/float64(pages), "heap-bytes/page")
			})
			b.Run("git-log-alone", func(b *testing.B) { // what of the scan is git's
				for range b.N {
					storetest.GitIn(b, wk.Store, "main", "log", "-z", "--name-status", "--no-renames", history.LastCommitFormat, "HEAD", "--")
				}
			})
			b.Run("after-a-commit", func(b *testing.B) {
				for i := range b.N {
					b.StopTimer()
					path := filepath.Join(wk.Store.Cfg.Data, "main", fmt.Sprintf("f%d/page-%d.md", i%50, i))
					_ = os.WriteFile(path, []byte(fmt.Sprintf("# Page\n\nChange %d\n", i)), 0o666)
					if err := wk.Store.GitCommit("alice", "Update", path); err != nil {
						b.Fatal(err)
					}
					b.StartTimer()
					if wk.Pages.WhoChanged(rq()) == nil {
						b.Fatal("not known")
					}
				}
			})
			b.Run("nothing-moved", func(b *testing.B) {
				for range b.N {
					if wk.Pages.WhoChanged(rq()) == nil {
						b.Fatal("not known")
					}
				}
			})
		})
	}
}

// benchHistory: a wiki in git of n pages in main, all made by one commit, and then
// commits more of a page each (by alice, bob or carol, every fifth by an
// assistant), most of them to a fifth of the pages; its files as old as
// that, and the users.
func benchHistory(b *testing.B, pages, commits int) *wiki.Wiki {
	b.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		b.Skip("no git")
	}
	wk := wikitest.New(b, nil)
	if err := settingsfile.Write(wk.Store.ConfigPath(), "[user alice]\n[user bob]\n[user carol]\n"); err != nil {
		b.Fatal(err)
	}
	if f, err := people.ReadConfigFile(wk.Store.ConfigPath()); err == nil {
		if s, err := people.LoadSettings(f); err == nil {
			wk.Store.Current.Store(s)
		}
	}
	main := filepath.Join(wk.Store.Cfg.Data, "main")
	benchGit(b, main, "", "init", "-q", "-b", "main")
	name := func(i int) string { return fmt.Sprintf("f%d/page-%d.md", i%50, i) }
	var stream strings.Builder
	at := time.Now().Add(-time.Duration(commits+1) * time.Minute).Unix()
	data := func(s string) { fmt.Fprintf(&stream, "data %d\n%s\n", len(s), s) }
	fmt.Fprintf(&stream, "commit refs/heads/main\nauthor Zonewiki <zonewiki@localhost> %d +0000\ncommitter Zonewiki <zonewiki@localhost> %d +0000\n", at, at)
	data("Initial import")
	for i := range pages {
		fmt.Fprintf(&stream, "M 100644 inline %s\n", name(i))
		data(fmt.Sprintf("# Page %d\n\nSome text.\n", i))
	}
	users := []string{"alice", "bob", "carol"}
	for c := range commits {
		at += 60
		page := (c * 7919) % (pages / 5)
		if c%5 == 4 {
			page = (c * 104729) % pages
		}
		msg := "Update " + name(page)
		if c%5 == 0 {
			msg += " (MCP)" + history.CommitTrailers("Claude", "")
		}
		u := users[c%3]
		fmt.Fprintf(&stream, "commit refs/heads/main\nauthor %s <%s@zone> %d +0000\ncommitter Zonewiki <zonewiki@localhost> %d +0000\n", u, u, at, at)
		data(msg)
		fmt.Fprintf(&stream, "M 100644 inline %s\n", name(page))
		data(fmt.Sprintf("# Page %d\n\nChange %d.\n", page, c))
	}
	benchGit(b, main, stream.String(), "fast-import", "--quiet")
	benchGit(b, main, "", "checkout", "-q", "-f", "main")
	wk.Store.Cfg.Caps.History = true
	wk.Store.SetCommitter()
	past := time.Unix(at-3600*24*365, 0)
	for i := range pages {
		_ = os.Chtimes(filepath.Join(main, name(i)), past, past)
	}
	return wk
}

// benchGit: git's args run in dir with stdin, failing the benchmark where
// git does.
func benchGit(b *testing.B, dir, stdin string, args ...string) {
	b.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Stdin = strings.NewReader(stdin)
	if out, err := cmd.CombinedOutput(); err != nil {
		b.Fatalf("git %v: %v: %s", args, err, out)
	}
}
