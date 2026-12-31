package pages

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// pageLogWiki: a wiki whose pages' histories have what a page's log must
// read as git's log of the file read it: authors' times apart from their
// commits' and in other offsets, a rename chain in one place (a -> b ->
// c), a move in from a folder and one away and back, a page deleted
// and made again, a merge that changed a page on both lines, a commit
// that changed no file, a binary upload, messages whose trailers git's
// cleanup and trailer reading decide (a cut line ended by "\r", a final
// "Conflicts:" block). All in main's repository, by paths from its top: a
// move from another space is two commits, one in each space's repository
// (TestMovedRows… and moveacross_test.go hold its rows). Its commits' times
// step by hours a month back.
func pageLogWiki(t *testing.T) *Pages {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := testPages(t, nil)
	storetest.GitOn(t, cn.Store)
	wikiZoneForLogs(t, cn)
	accesstest.Users(t, cn.Access, "alice")
	base := time.Now().Add(-30*24*time.Hour - 7*time.Minute)
	step := 0
	git := func(author string, args ...string) {
		t.Helper()
		at := base.Add(time.Duration(step) * time.Hour).Format(time.RFC3339)
		step++
		if author == "" {
			author = at
		}
		cmd := exec.Command("git", args...)
		cmd.Dir = filepath.Join(cn.Cfg.Data, layouttest.Main)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=alice", "GIT_AUTHOR_EMAIL=alice@zone", "GIT_COMMITTER_NAME=Zonewiki",
			"GIT_COMMITTER_EMAIL=zone@zone", "GIT_AUTHOR_DATE="+author, "GIT_COMMITTER_DATE="+at)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(rel, more string) {
		t.Helper()
		p := filepath.Join(cn.Cfg.Data, layouttest.Main, filepath.FromSlash(rel))
		old, _ := os.ReadFile(p)
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, append(old, more...), 0o666); err != nil {
			t.Fatal(err)
		}
		git("", "add", "-f", "-A", "--", rel)
	}
	commit := func(author, msg string, rels ...string) {
		t.Helper()
		for _, rel := range rels {
			write(rel, "line of "+rel+"\n")
		}
		git(author, "commit", "-q", "--allow-empty", "-m", msg)
	}
	move := func(from, to, msg string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(cn.Cfg.Data, layouttest.Main, filepath.FromSlash(to))), 0o777); err != nil {
			t.Fatal(err)
		}
		git("", "mv", from, to)
		git("", "commit", "-q", "-m", msg)
	}
	commit("", "Create a", "a.md", "other.md")
	commit("2020-01-02T23:30:00+09:00", "Update a\nfrom a remote", "a.md")
	commit("", "Update a (MCP)"+history.CommitTrailers("Claude", "https://example.org/x"), "a.md", "other.md")
	move("a.md", "b.md", "Rename a to b")
	commit("1999-12-31T23:59:00-05:00", "Update b\n\n# ------------------------ >8 ------------------------\r\nAssistant: Claude", "b.md")
	commit("", string(history.WithTrailers("Update b", []string{"Task: 1"})+"\n\n\nConflicts:"), "b.md", "_tasks/tasks.json")
	move("b.md", "c.md", "Rename b to c")
	commit("", "Nothing changed")
	commit("", "Make s", "in/s.md")
	commit("", "Update s", "in/s.md")
	move("in/s.md", "c2.md", "Move s in")
	move("c2.md", "in/away.md", "Move c2 away")
	move("in/away.md", "c2.md", "Move c2 back")
	commit("", "Update c2", "c2.md")
	git("", "rm", "-q", "c.md")
	git("", "commit", "-q", "-m", "Delete c")
	commit("", "Make c again", "c.md")
	git("", "checkout", "-q", "-b", "side")
	commit("", "Side edit", "c.md", "x/side.md")
	git("", "checkout", "-q", "-")
	commit("", "Main edit", "c.md")
	git("", "merge", "-q", "--no-ff", "--no-commit", "side") // c.md made unlike both lines' below
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, layouttest.Main, "c.md"), []byte("both lines\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	git("", "add", "c.md")
	git("", "commit", "-q", "-m", "Merge side")
	bin := filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Main), "x.bin")
	if err := os.MkdirAll(filepath.Dir(bin), 0o777); err != nil {
		t.Fatal(err)
	}
	for i, b := range [][]byte{{0, 1, 2}, {0, 3, 4, 5}} {
		if err := os.WriteFile(bin, b, 0o666); err != nil {
			t.Fatal(err)
		}
		git("", "add", "-f", "_assets/x.bin")
		git("", "commit", "-q", "-m", fmt.Sprintf("Upload x %d", i))
	}
	return cn
}

// pageLogFileLog: the commits of the file rel, newest first, from HEAD
// (before "") or from the first parent of the commit before, at most n
// (0: all), with what each did to it: what store.FileLog gave, field for
// field, read from git's own log of the file (git log -z --raw --numstat,
// no move followed), so that the marks of git's trailers, the line counts,
// Created and the merges' picking are checked against git.
func pageLogFileLog(t *testing.T, cn *Pages, before, rel string, n int) []history.GitEntry {
	t.Helper()
	from := "HEAD"
	if before != "" {
		from = before + "^"
	}
	args := []string{"log", "--no-textconv", "--no-ext-diff"}
	if n > 0 {
		args = append(args, "-n", strconv.Itoa(n))
	}
	args = append(args, "-z", "--raw", "--numstat", "--date=format-local:%Y-%m-%d %H:%M",
		"--format=\x1e%H\x1f%as\x1f%ar\x1f%ad\x1f%an\x1f%ae\x1f"+history.MarkFormat+"\x1f%ct\x1f%s", from, "--", strings.TrimPrefix(rel, layouttest.Main+"/"))
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = filepath.Join(cn.Cfg.Data, layouttest.Main), append(os.Environ(), "TZ="+cn.Settings().Timezone)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git log of %s: %v", rel, err)
	}
	var entries []history.GitEntry
	for _, record := range history.LogRecords(string(out)) {
		parts := strings.SplitN(record.Head, "\x1f", 13)
		if len(parts) != 13 {
			continue
		}
		at, err := strconv.ParseInt(parts[11], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		e := history.GitEntry{Sha: storage.VersionAt{Store: layouttest.Main, ID: storage.Version(parts[0])}, Date: parts[1], Rel: parts[2], Time: parts[3], Author: cn.CommitAuthor(parts[4]), Email: parts[5], At: at,
			Msg: parts[12], CommitMark: history.CommitMarkOf(parts[6], parts[7], parts[8], parts[9], parts[10]), Path: rel}
		// --raw: ":100644 100644 <sha> <sha> M" and the name, a field each
		// (A: the commit made the file, D: took it away); --numstat: "added\tdeleted\tname".
		for i := 0; i < len(record.Fields); i++ {
			field := record.Fields[i]
			if strings.HasPrefix(field, ":") {
				f := strings.Fields(field)
				e.Created = e.Created || (len(f) > 0 && strings.HasPrefix(f[len(f)-1], "A"))
				e.Gone = e.Gone || (len(f) > 0 && f[len(f)-1] == "D")
				i++ // its name
				continue
			}
			if cols := strings.SplitN(field, "\t", 3); len(cols) == 3 {
				if n, err := strconv.Atoi(cols[0]); err == nil {
					e.Added += n
				}
				if n, err := strconv.Atoi(cols[1]); err == nil {
					e.Deleted += n
				}
			}
		}
		entries = append(entries, e)
	}
	return entries
}

// pageLogOld: a page's log as GitLog read it from FileLog (git's log of one
// file, pageLogFileLog) and store.RenamedTo before it read the
// history's Log by moves, its loop and renameCut as they were: the oracle
// the new log is held to.
func pageLogOld(t *testing.T, cn *Pages, rel string, max int) []history.GitEntry {
	t.Helper()
	var entries []history.GitEntry
	before, name := "", rel
	for hops := 0; ; hops++ {
		n := 0
		if max > 0 {
			n = max - len(entries)
		}
		got := pageLogFileLog(t, cn, before, name, n)
		cut, old := -1, ""
		for i := range got {
			if !got[i].Created {
				continue
			}
			added, deleted, src, err := cn.r5RenamedTo(t, string(got[i].Sha.ID), name)
			if err != nil {
				t.Fatal(err)
			}
			if src == "" {
				continue
			}
			got[i].Added, got[i].Deleted = added, deleted
			cut, old = i, src
			break
		}
		if cut < 0 {
			return append(entries, got...)
		}
		entries = append(entries, got[:cut+1]...)
		if (max > 0 && len(entries) >= max) || hops == history.FollowMost {
			return entries
		}
		before, name = string(got[cut].Sha.ID), old
	}
}

// pageLogUnclocked: entries without how long ago each was made, which git
// says in words of its own and the clock moves on between two reads.
func pageLogUnclocked(entries []history.GitEntry) {
	for i := range entries {
		entries[i].Rel = ""
	}
}

// A page's log read from the history lists what GitLog read from git's
// log of the file, row for row, field for field (the day on the author's
// own calendar, how long ago, the time in the server's zone, the subject,
// who, the marks git's trailer reading gave, the lines, whether it made
// the file, the path at each version), across
// a rename chain, a move in and one away and back, a page made again, a
// merge, a binary file, whole and a few at a time; and each version's
// files and moves are those the history's Changes gives (as FilesOf lists
// them, and its moves found).
func TestPageLogListsWhatFileLogListed(t *testing.T) {
	storeOnDiskOnly(t, "the page log against git's own log of the file (git log, RunGit), merges among it")
	cn := pageLogWiki(t)
	for _, rel := range []string{"main/a.md", "main/c.md", "main/c2.md", "main/other.md", layouttest.Uploads(layouttest.Main, "x.bin"), "main/none.md", "main/in/s.md"} {
		for _, max := range []int{0, 1, 2, 3, 5} {
			t.Run(fmt.Sprintf("%s %d", rel, max), func(t *testing.T) {
				path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
				want := pageLogOld(t, cn, rel, max)
				got := must(cn.GitLog(path, max))
				for _, e := range got {
					if at, err := time.ParseInLocation("2006-01-02 15:04", e.Time, cn.Zone()); err != nil || e.Rel != cn.RelativeTime(at) && e.Rel != cn.RelativeTime(at.Add(time.Minute)) {
						t.Errorf("a change of %s reads %q", e.Time, e.Rel)
					}
				}
				pageLogUnclocked(got)
				pageLogUnclocked(want)
				if len(got) == 0 && len(want) == 0 {
					return
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("GitLog:\n%s\nFileLog's:\n%s", pageLogRows(got), pageLogRows(want))
				}
			})
		}
	}
	for _, rel := range []string{"main/c.md", "main/c2.md", layouttest.Uploads(layouttest.Main, "x.bin")} {
		log := must(cn.pageLog(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), 0))
		var shas []string
		for _, v := range log {
			shas = append(shas, string(v.Sha.ID))
		}
		files, moved := cn.r5ChangesOf(t, shas, false), cn.r5ChangesOf(t, shas, true)
		renames := map[storage.VersionAt]map[string]string{}
		for _, c := range moved {
			renamesOfChange(renames, storage.VersionAt{ID: c.ID}, c)
		}
		for _, v := range log {
			if want := store.FilesOf(files[string(v.Sha.ID)]); !reflect.DeepEqual(v.files, want) && (len(v.files) > 0 || len(want) > 0) {
				t.Errorf("%s %s %q: files %+v, Changes %+v", rel, v.Sha.ID, v.Msg, v.files, want)
			}
			if want := renames[storage.VersionAt{ID: v.Sha.ID}]; !reflect.DeepEqual(v.renames, want) {
				t.Errorf("%s %s %q: moves %+v, Changes %+v", rel, v.Sha.ID, v.Msg, v.renames, want)
			}
		}
	}
}

// pageLogRows: entries one a line, every field, for a failure's message.
func pageLogRows(entries []history.GitEntry) string {
	var b strings.Builder
	for _, e := range entries {
		fmt.Fprintf(&b, "  %+v\n", e)
	}
	return b.String()
}

// A merge that left a page as its side line made it (the same text as
// one of its parents) is not in the page's log, as git's log of the file
// left it out (its history simplification): the history's Log chooses its
// versions as git's log does and reads a merge's files apart.
func TestPageLogLeavesOutAMergeGitsLogLeftOut(t *testing.T) {
	storeOnDiskOnly(t, "the page log against git's own log of the file (git log, RunGit), merges among it")
	cn := pageLogWiki(t)
	path := filepath.Join(cn.Cfg.Data, "main", "x", "side.md")
	want := pageLogOld(t, cn, "main/x/side.md", 0)
	if len(want) != 1 || want[0].Msg != "Side edit" {
		t.Fatalf("FileLog's: %s", pageLogRows(want))
	}
	pageLogUnclocked(want)
	for _, max := range []int{0, 1} {
		got := must(cn.GitLog(path, max))
		if pageLogUnclocked(got); !reflect.DeepEqual(got, want) {
			t.Errorf("GitLog max %d:\n%s", max, pageLogRows(got))
		}
	}
}

// An import's name (a zip's file name, its root folder's) is said in its
// commit's subject on one line: one that holds line breaks and trailer
// lines ("x\n\nAssistant: Claude\nTask: 1") makes no trailers, so the
// user's import never reads as an assistant's, nor as a task's change
// (review b6-4b0, point 5).
func TestAnImportsNameForgesNoTrailers(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.ImportOp(ph, access.AsUser("alice"), "main/my-vault", moveVaultPlan("main/my-vault"), moveVaultFiles, "x\r\n\nAssistant: Claude\nTask: 1", ""); err != nil {
		t.Fatal(err)
	}
	msg := strings.TrimSpace(storetest.GitIn(t, cn.Store, "main", "log", "-1", "--format=%B").Stdout) // main's repository, the import's
	if m, tm := history.CommitMarkOfMessage(msg), history.TaskMarkOfMessage(msg); m.ByAssistant() || len(tm.Tasks) > 0 || strings.Contains(msg, "\n") {
		t.Errorf("the import's commit %q: mark %+v, tasks %+v", msg, m, tm)
	}
	log := must(cn.PageLog(access.AsUser("alice"), false, filepath.Join(cn.Cfg.Data, "main", "my-vault", "garden.md")))
	if len(log) != 1 || log[0].ByAssistant() {
		t.Errorf("the page's log: %s", pageLogRows(log))
	}
}

// wikiZoneForLogs: cn's wiki in its own timezone, Pacific/Kiritimati
// (UTC+14, the setting timezone), so that a log's times and days read
// as git's in it (git run with the wiki's TZ) differ from the server's.
func wikiZoneForLogs(t *testing.T, cn *Pages) {
	t.Helper()
	zone, err := time.LoadLocation("Pacific/Kiritimati")
	if err != nil {
		t.Skip("no zone database:", err)
	}
	cur := cn.Current.Load()
	cur.Timezone, cur.Zone = "Pacific/Kiritimati", zone
}
