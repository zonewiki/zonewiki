package content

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
	"zonewiki/internal/history"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// changesLogWiki: a wiki whose history has what a list of changes must
// read as git's own log read it: authors' times apart from their commits'
// and in another offset, a subject over two lines, assistants' and tasks'
// trailers, pages at the top and in folders, a hidden folder, a merge of
// a side line, a commit that changed no file, Zonewiki's own that took
// .zone/ out of git. Its commits' times step by hours a month back, so
// no "N days ago" is near its edge while the test runs.
func changesLogWiki(t *testing.T) *Content {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := testContent(t, nil)
	storetest.GitOn(t, cn.Store)
	wikiZoneForLogs(t, cn)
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
		cmd.Dir = filepath.Join(cn.Cfg.Data, "main")
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=alice", "GIT_AUTHOR_EMAIL=alice@zone", "GIT_COMMITTER_NAME=Zonewiki",
			"GIT_COMMITTER_EMAIL=zone@zone", "GIT_AUTHOR_DATE="+author, "GIT_COMMITTER_DATE="+at)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(rel string) {
		t.Helper()
		p := filepath.Join(cn.Cfg.Data, "main", filepath.FromSlash(rel))
		old, _ := os.ReadFile(p)
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, append(old, "more\n"...), 0o666); err != nil {
			t.Fatal(err)
		}
		git("", "add", "-f", "-A", "--", rel)
	}
	commit := func(author, msg string, rels ...string) {
		t.Helper()
		for _, rel := range rels {
			write(rel)
		}
		git(author, "commit", "-q", "--allow-empty", "-m", msg)
	}
	commit("", "Create top", "top.md", "x/a.md")
	commit("2020-01-02T23:30:00+09:00", "Update a\nfrom a remote", "x/a.md", "secret/s.md")
	commit("", "Update b (MCP)"+history.CommitTrailers("Claude", "https://example.org/x"), "x/b.md")
	commit("", history.WithTrailers("Update task", []string{"Task: 1"}), strings.TrimPrefix(layouttest.TasksFile(layouttest.Main), "main/"), "top.md")
	commit("", "Save state", ".zone/state.json")
	git("", "rm", "-q", "--cached", ".zone/state.json")
	git("", "commit", "-q", "-m", history.UntrackMessage)
	git("", "checkout", "-q", "-b", "side")
	commit("", "Side edit", "x/sub/c.md", "secret/t.md")
	git("", "checkout", "-q", "-")
	commit("", "Main edit", "top.md")
	git("", "merge", "-q", "--no-ff", "-m", "Merge side", "side")
	commit("", "Nothing changed")
	commit("1999-12-31T23:59:00-05:00", "Delete b\n\nbody", "x/a.md")
	git("", "rm", "-q", "x/b.md")
	git("", "commit", "-q", "-m", "Delete b")
	return cn
}

// changesLog lists what store.GitLogAll, the git log it moved from,
// lists, row for row, field for field (when and how long ago, who, the
// subject, the marks, the files seen, hidden and outside), for every
// shape of ask Changes makes: all, a folder, the watched pages and
// folders, a page at the top, since a day, few at a time, with a reader
// who doesn't see a folder and a keep that refuses some.
func TestChangesLogListsWhatGitLogAllListed(t *testing.T) {
	storeOnDiskOnly(t, "compares with git log --all")
	cn := changesLogWiki(t)
	hide := func(sha, path string) bool {
		return !strings.HasPrefix(path, "main/secret/") && !strings.HasPrefix(path, "main/.zone/")
	}
	noAssistant := func(e history.LogEntry) bool { return !e.ByAssistant() }
	day := time.Now().Add(-30*24*time.Hour + 8*time.Hour).Format("2006-01-02")
	for _, c := range []struct {
		name  string
		since string
		paths []string
		limit int
		see   func(sha, path string) bool
		keep  func(history.LogEntry) bool
	}{
		{"all", "", nil, 50, nil, nil},
		{"all seen", "", nil, 50, hide, nil},
		{"a few", "", nil, 3, hide, nil},
		{"one", "", nil, 1, hide, nil},
		{"kept", "", nil, 50, hide, noAssistant},
		{"a folder", "", []string{"main/x/"}, 50, hide, nil},
		{"a hidden folder", "", []string{"main/secret/"}, 50, hide, nil},
		{"watched", "", []string{"main/top.md", "main/x/sub/", "main/x/b.md"}, 50, hide, nil},
		{"a page at the top", "", []string{"main/top.md"}, 50, hide, nil},
		{"a page and none", "", []string{"main/x/none.md"}, 50, hide, nil},
		{"since", day, nil, 50, hide, nil},
		{"since, a folder", day, []string{"main/x/"}, 2, hide, nil},
		{"since no such day", "2026-13-01", nil, 50, hide, nil},
		{"none", "", nil, 0, hide, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			want, err := changesLogOracle(cn, c.since, c.paths, c.limit, c.see, c.keep)
			if err != nil {
				t.Fatal(err)
			}
			if c.since == "2026-13-01" {
				want = nil // git's approxidate makes some time of it; no day lists nothing
			}
			got, err := cn.changesLog(c.since, c.paths, c.limit, c.see, c.keep)
			if err != nil {
				t.Fatal(err)
			}
			changesLogUnclocked(got)
			changesLogUnclocked(want)
			if len(got) == 0 && len(want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("changesLog:\n%s\nGitLogAll:\n%s", changesLogRows(got), changesLogRows(want))
			}
		})
	}
}

// changesLogOracle: the main space's log as git's own log of everything
// in its repository gave it, its files and versions named as the wiki's
// (store.GitLogAll's loop, git asked for more until limit are found, twice
// as many each time): what changesLog, which reads the history's Log, is
// held to. A history Log built to the same ask would only restate
// changesLog, so this oracle reads git, as it did.
func changesLogOracle(cn *Content, since string, paths []string, limit int, see func(sha, path string) bool, keep func(history.LogEntry) bool) ([]history.LogEntry, error) {
	if !cn.Cfg.Caps.History {
		return nil, nil
	}
	batch := limit
	if see != nil || keep != nil {
		batch = max(2*limit, 50)
	}
	asked := history.PathsOf(paths)
	var inMain []string
	for _, p := range paths {
		inMain = append(inMain, strings.TrimPrefix(p, "main/"))
	}
	git := func(args ...string) store.GitResult { // in the wiki's zone, as Zonewiki runs it (ZoneEnv)
		cmd := exec.Command("git", args...)
		cmd.Dir = filepath.Join(cn.Cfg.Data, "main")
		cmd.Env = append(os.Environ(), cn.ZoneEnv()...)
		var stdout, stderr strings.Builder
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		code := 0
		if err := cmd.Run(); err != nil {
			code = -1
			if exit, ok := err.(*exec.ExitError); ok {
				code = exit.ExitCode()
			}
		}
		return store.GitResult{Stdout: stdout.String(), Stderr: stderr.String(), Code: code}
	}
	var entries []history.LogEntry
	for skip := 0; len(entries) < limit; skip, batch = skip+batch, 2*batch {
		r := git(history.LogAllArgs(since, inMain, batch, skip)...)
		if r.Code != 0 {
			if any := git("rev-list", "-n1", "--all"); any.Code == 0 && strings.TrimSpace(any.Stdout) == "" {
				return nil, nil
			}
			return nil, fmt.Errorf("git couldn't give the wiki's log (exit %d): %s", r.Code, strings.TrimSpace(r.Stderr))
		}
		records := history.LogRecords(r.Stdout)
		for _, record := range records {
			parts := strings.SplitN(record.Head, "\x1f", 14)
			if len(parts) != 14 {
				continue
			}
			e := history.LogEntry{Sha: storage.VersionAt{Store: "main", ID: storage.Version(parts[0])}, Time: parts[1], Rel: parts[2], Author: cn.CommitAuthor(parts[3]), Email: parts[4], Msg: parts[13],
				CommitMark: history.CommitMarkOf(parts[6], parts[7], parts[8], parts[9], parts[10]), TaskMark: history.TaskMarkOf(parts[11], parts[12])}
			e.At, _ = strconv.ParseInt(parts[5], 10, 64)
			for i := 0; i+1 < len(record.Fields); i += 2 {
				kind, n := record.Fields[i], record.Fields[i+1]
				if n != "" {
					n = "main/" + n
				}
				switch {
				case n == "" || kind == "":
				case !asked.Takes(n):
					e.Outside = append(e.Outside, history.FileChange{Path: n, Kind: kind[0]})
				case see == nil || see(string(e.Sha.ID), n):
					e.Files = append(e.Files, n)
					e.Kinds += kind[:1]
				default:
					e.AddHidden(history.FileChange{Path: n, Kind: kind[0]})
				}
			}
			if see != nil && history.OwnStateCommit(e) {
				e.Author, e.CommitMark = "", history.CommitMark{} // Zonewiki's, in its words alone
			}
			if (see == nil || len(e.Files) > 0 || history.OwnStateCommit(e)) && (keep == nil || keep(e)) {
				entries = append(entries, e)
			}
		}
		if len(records) < batch {
			break
		}
	}
	return entries[:min(limit, len(entries))], nil
}

// changesLogRows: entries one a line, every field, for a failure's message.
func changesLogRows(entries []history.LogEntry) string {
	var b strings.Builder
	for _, e := range entries {
		fmt.Fprintf(&b, "  %+v hidden %v\n", e, e.HiddenChanges())
	}
	return b.String()
}

// changesLogUnclocked: entries without how long ago those of the last
// minutes were made, which the clock moves on between two reads (the
// wiki's first commit, made by the test): "0 seconds ago" and "1 second
// ago" alike.
func changesLogUnclocked(entries []history.LogEntry) {
	for i := range entries {
		if r := entries[i].Rel; strings.HasSuffix(r, " ago") && (strings.Contains(r, " second") || strings.Contains(r, " minute")) {
			entries[i].Rel = ""
		}
	}
}

// changesLogGit: git run in the main space's repository as alice (an author's name and
// address Zonewiki writes for her), its output trimmed.
func changesLogGit(t *testing.T, cn *Content, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = filepath.Join(cn.Cfg.Data, "main")
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=alice", "GIT_AUTHOR_EMAIL=alice@zone", "GIT_COMMITTER_NAME=alice", "GIT_COMMITTER_EMAIL=alice@zone")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// changesLogEntry: the row of sha in user's Changes as of asks it; false
// where it isn't listed.
func changesLogEntry(t *testing.T, cn *Content, user string, of history.ChangesOf, sha string) (history.LogEntry, bool) {
	t.Helper()
	for _, e := range must(cn.WikiChanges(access.AsUser(user), of, 50)) {
		if string(e.Sha.ID) == sha {
			return e, true
		}
	}
	return history.LogEntry{}, false
}

// Zonewiki's own untrack commit, made by hand as alice through an
// assistant, is told with no author and no assistant. Its subject is the
// wiki kept whole, whose .zone/ was once in git (rps-6e-m/onestore-tests.md):
// not converted.
func TestChangesLogTellsTheUntrackCommitAsZonewikis(t *testing.T) {
	storeOnDiskOnly(t, "git rm --cached of .zone/state.json")
	t.Parallel()
	cn := importOpContent(t)
	pastContentWriteRel(t, cn, ".zone/state.json", "{}")
	changesLogGit(t, cn, "add", "-f", ".zone/state.json")
	changesLogGit(t, cn, "commit", "-q", "-m", "Save state")
	changesLogGit(t, cn, "rm", "-q", "--cached", ".zone/state.json")
	changesLogGit(t, cn, "commit", "-q", "-m", history.UntrackMessage+history.CommitTrailers("Claude", "https://example.org/x"))
	untrack := headSHA(t, cn)
	if e, ok := changesLogEntry(t, cn, "alice", history.ChangesOf{}, untrack); !ok || e.Author != "" || e.ByAssistant() || e.Msg != history.UntrackMessage {
		t.Errorf("the untrack commit: listed %v as %+v", ok, e)
	}
}

// What the list of changes leaves out or hides of a commit, now that it
// reads the history itself, it leaves out and hides as before, each in
// its own way: in sharing mode a commit that changed a page for sharing and one not is
// not listed at all; a merge a remote brought is not listed (git's log
// gave it no files), though its side line's commits are; a folder's list
// names none of a commit's files outside the folder.
func TestChangesLogHidesWhatItHidBefore(t *testing.T) {
	storeOnDiskOnly(t, "commits and a merge by hand in git")
	t.Parallel()
	cn := importOpContent(t)
	cn.Settings().NoshareTags = map[string]bool{"noshare": true}

	pastContentWriteRel(t, cn, "main/pub.md", "# Pub\n")
	pastContentWriteRel(t, cn, "main/sec.md", "---\ntags: [noshare]\n---\n# Sec\n")
	changesLogGit(t, cn, "add", "pub.md", "sec.md")
	changesLogGit(t, cn, "commit", "-q", "-m", "Create pub and sec")
	both := headSHA(t, cn)
	if e, ok := changesLogEntry(t, cn, "alice", history.ChangesOf{Sharing: true}, both); ok {
		t.Errorf("sharing mode lists a commit of a page not for sharing: %+v", e)
	}
	if _, ok := changesLogEntry(t, cn, "alice", history.ChangesOf{}, both); !ok {
		t.Error("out of sharing mode the commit isn't listed")
	}

	changesLogGit(t, cn, "checkout", "-q", "-b", "side")
	pastContentWriteRel(t, cn, "main/x/side.md", "# Side\n")
	changesLogGit(t, cn, "add", "x/side.md")
	changesLogGit(t, cn, "commit", "-q", "-m", "Create x/side")
	side := headSHA(t, cn)
	changesLogGit(t, cn, "checkout", "-q", "-")
	pastContentWriteRel(t, cn, "main/x/main.md", "# Main\n\nand top\n")
	pastContentWriteRel(t, cn, "main/top.md", "# Top\n")
	changesLogGit(t, cn, "add", "x/main.md", "top.md")
	changesLogGit(t, cn, "commit", "-q", "-m", "Create x/main and top")
	mainSha := headSHA(t, cn)
	changesLogGit(t, cn, "merge", "-q", "--no-ff", "-m", "Merge side", "side")
	merge := headSHA(t, cn)
	if e, ok := changesLogEntry(t, cn, "alice", history.ChangesOf{}, merge); ok {
		t.Errorf("the merge is listed: %+v", e)
	}
	if _, ok := changesLogEntry(t, cn, "alice", history.ChangesOf{}, side); !ok {
		t.Error("the side line's commit isn't listed")
	}
	if e, ok := changesLogEntry(t, cn, "alice", history.ChangesOf{Under: "main/x"}, mainSha); !ok || !reflect.DeepEqual(e.Files, []string{"main/x/main.md"}) {
		t.Errorf("x's list: listed %v with the files %q", ok, e.Files)
	}
}

// Where the history can't be read, the list of changes is an error, never
// "no changes": git's log failing, and the wiki's .git gone under a
// running wiki (which git's own log read as no history: now an error);
// the undo offers and what Changes says of an undo are none then, as
// before.
func TestChangesLogFailIsAnError(t *testing.T) {
	storeOnDiskOnly(t, "git log and rev-parse failing")
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	pastContentCommitPage(t, cn, "main/p.md", "# P\n\nfirst\n", "Create p")
	edit := pastContentCommitPage(t, cn, "main/p.md", "# P\n\nsecond\n", "Save p")
	listed := must(cn.WikiChanges(alice, history.ChangesOf{}, 10))
	if _, offered := cn.UndoOffers(alice, listed, history.ChangedTasks{})[storage.VersionAt{Store: "main", ID: storage.Version(edit)}]; !offered {
		t.Fatalf("no undo offered of %s: %+v", edit, listed)
	}
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.UndoChangesOp(ph, alice, undoVersionsAt(t, edit+"@main"), "", nil); err != nil {
		t.Fatal(err)
	}
	head := headSHA(t, cn)
	undo := head + "@main"
	if cn.UndoneSaid(alice, "", undo) == "" {
		t.Fatal("nothing said of the undo")
	}
	listed = must(cn.WikiChanges(alice, history.ChangesOf{}, 10))
	t.Run("git fails", func(t *testing.T) {
		failingGit(t, "log")
		for _, of := range []history.ChangesOf{{}, {Under: "main/x"}, {Since: "2020-01-01"}} {
			if entries, err := cn.WikiChanges(alice, of, 10); err == nil {
				t.Errorf("%+v: no error: %+v", of, entries)
			}
		}
		if offers := cn.UndoOffers(alice, listed, history.ChangedTasks{}); len(offers) != 0 {
			t.Errorf("undo offered: %+v", offers)
		}
	})
	// A full id goes to git's log unresolved (one git), a short one is
	// resolved first: a failure of either is nothing said, never a change.
	t.Run("git can't read the undo", func(t *testing.T) {
		failingGit(t, "log")
		if said := cn.UndoneSaid(alice, "", undo); said != "" {
			t.Errorf("said of the undo: %q", said)
		}
	})
	t.Run("git can't resolve", func(t *testing.T) {
		failingGit(t, "rev-parse")
		if said := cn.UndoneSaid(alice, "", head[:7]+"@main"); said != "" {
			t.Errorf("said of the undo: %q", said)
		}
	})
	if err := os.Rename(filepath.Join(cn.Cfg.Data, "main", ".git"), filepath.Join(cn.Cfg.Data, "main", ".git-away")); err != nil {
		t.Fatal(err)
	}
	if entries, err := cn.WikiChanges(alice, history.ChangesOf{}, 10); err == nil {
		t.Errorf(".git gone: no error: %+v", entries)
	}
}

// A commit that changed no file is none of the latest commits an undo is
// offered from, and an undo of it is refused, as before.
func TestChangesLogOffersNoUndoOfACommitOfNoFile(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "an empty commit made by hand in main's git repository")
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	pastContentCommitPage(t, cn, "main/p.md", "# P\n", "Create p")
	changesLogGit(t, cn, "commit", "-q", "--allow-empty", "-m", "Nothing")
	empty := headSHA(t, cn)
	if latest := cn.RecentCommits(cn.HistoryKeys()); latest.Has(storage.VersionAt{Store: "main", ID: storage.Version(empty)}) || !latest.Has(must(cn.WikiChanges(alice, history.ChangesOf{}, 1))[0].Sha) {
		t.Errorf("the latest: %+v", latest)
	}
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.UndoChangesOp(ph, alice, undoVersionsAt(t, empty+"@main"), "", nil); err == nil {
		t.Error("the commit of no file undone")
	}
}

// A git log that dies within the commit the list stops at (a broken tree
// mid-diff: the commit's head and some of its files printed, then exit
// 128) is an error, never that commit with the files git got to: a
// hidden file cut off would be neither hidden nor scrubbed from its
// message (review b6-4b1b1 F1).
func TestChangesLogCutShortByGitIsAnError(t *testing.T) {
	storeOnDiskOnly(t, "a git log cut short")
	cn := importOpContent(t)
	pastContentWriteRel(t, cn, "main/a.md", "# A\n")
	pastContentWriteRel(t, cn, "main/secret/b.md", "# B\n")
	for _, args := range [][]string{{"add", "-f", "a.md", "secret/b.md"}, {"-c", "user.name=a", "-c", "user.email=a@zone", "commit", "-q", "-m", "Update both"}} {
		if r := storetest.GitIn(t, cn.Store, "main", args...); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	out := filepath.Join(bin, "out")
	script := "#!/bin/sh\nfor a in \"$@\"; do [ \"$a\" = log ] && {\n" + real + " \"$@\" > " + out + "\n" +
		"off=$(grep -abo 'secret/' " + out + " | head -n1 | cut -d: -f1)\nhead -c $((off-2)) " + out +
		"\necho 'fatal: unable to read tree' >&2\nexit 128\n}; done\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	see := func(sha, path string) bool { return !strings.HasPrefix(path, "main/secret/") }
	if entries, err := cn.changesLog("", nil, 1, see, nil); err == nil {
		t.Errorf("a log git cut short (exit 128) read as whole: %+v", entries)
	}
}

// A watched path that is no rel once cleaned (a hand-edited watch file's
// "/x/" or "x/../") is left out: the other paths are listed as without
// it, never an error for the whole list (review b6-4b1b1 F3). One that
// cleans to a rel ("./main/top.md", "main/x/../top.md") is that rel, as git's
// literal pathspec read it.
func TestChangesLogSkipsAPathThatIsNoCleanRel(t *testing.T) {
	cn := x3ChangesLogWiki(t)
	want, err := cn.changesLog("", []string{"main/top.md"}, 50, nil, nil)
	if err != nil || len(want) == 0 {
		t.Fatalf("main/top.md alone: %v, %d rows", err, len(want))
	}
	changesLogUnclocked(want)
	got, err := cn.changesLog("", []string{"/x/", "main/top.md", "x/../", "/main/top.md"}, 50, nil, nil)
	changesLogUnclocked(got)
	if err != nil || changesLogRows(got) != changesLogRows(want) {
		t.Errorf("with paths that are no clean rel: %v\n%s\nwant\n%s", err, changesLogRows(got), changesLogRows(want))
	}
	if got, err := cn.changesLog("", []string{"/x/", "x/../"}, 50, nil, nil); err != nil || len(got) != 0 {
		t.Errorf("only paths that are no clean rel: %v, %d rows", err, len(got))
	}
	got, err = cn.changesLog("", []string{"./main/top.md", "main/x/../top.md"}, 50, nil, nil)
	changesLogUnclocked(got)
	if err != nil || changesLogRows(got) != changesLogRows(want) {
		t.Errorf("paths that clean to top.md: %v\n%s\nwant\n%s", err, changesLogRows(got), changesLogRows(want))
	}
}

// dayStart reads a day in the server's zone (time.Local, TZ), not UTC: in
// a child of this test run at UTC+14 (TZ=Pacific/Kiritimati), the 1st of
// March starts at 10:00 UTC on the 28th of February (review b6-4b1b1 F4;
// a child, as time.Local is the process's).
func TestChangesLogDayStartsInTheServersZone(t *testing.T) {
	const child = "ZONEWIKI_CHANGESLOG_DAYSTART_CHILD"
	if os.Getenv(child) == "" {
		if _, err := time.LoadLocation("Pacific/Kiritimati"); err != nil {
			t.Skip("no zone database:", err)
		}
		// A wiki's own zone (the setting timezone) is its day's.
		if got, _ := dayStart("2026-03-01", must(time.LoadLocation("Pacific/Kiritimati"))); !got.Equal(time.Date(2026, 2, 28, 10, 0, 0, 0, time.UTC)) {
			t.Errorf("dayStart(2026-03-01) in the wiki's zone: %v", got)
		}
		cmd := exec.Command(os.Args[0], "-test.run=^TestChangesLogDayStartsInTheServersZone$", "-test.count=1", "-test.v")
		cmd.Env = append(os.Environ(), "TZ=Pacific/Kiritimati", child+"=1")
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "--- PASS: TestChangesLogDayStartsInTheServersZone") {
			t.Fatalf("at UTC+14: %v\n%s", err, out)
		}
		return
	}
	got, ok := dayStart("2026-03-01", store.ServerZone())
	if want := time.Date(2026, 2, 28, 10, 0, 0, 0, time.UTC); !ok || !got.Equal(want) {
		t.Errorf("dayStart(2026-03-01) at %v: %v %v, want %v", time.Local, got, ok, want)
	}
}

// x3ChangesLogWiki: changesLogWiki on git; on the SQLite store, whose
// history git can't write, versions of top.md, x/a.md and x/b.md landed
// through it.
func x3ChangesLogWiki(t *testing.T) *Content {
	t.Helper()
	if store.OpenerInUse() == nil {
		return changesLogWiki(t)
	}
	cn := testContent(t, nil)
	storetest.GitOn(t, cn.Store)
	wikiZoneForLogs(t, cn)
	storeLand(t, cn, "alice", "Create top", map[string]string{"main/top.md": "more\n", "main/x/a.md": "more\n"})
	storeLand(t, cn, "alice", "Update b", map[string]string{"main/x/b.md": "more\n"})
	storeLand(t, cn, "alice", "Main edit", map[string]string{"main/top.md": "more\nmore\n"})
	return cn
}

// A commit's co-writers are told with the rest of its words (CommitSaid):
// to who sees all its files, and in sharing mode as out of it; to one
// who doesn't see one of them none, as its assistant and source aren't.
func TestChangesLogTellsCoWritersWithTheCommitsWords(t *testing.T) {
	storeOnDiskOnly(t, "a commit by hand of two files")
	t.Parallel()
	cn := importOpContent(t)
	pastContentWriteRel(t, cn, "main/pub.md", "# Pub\n")
	pastContentWriteRel(t, cn, layouttest.Own("bob", "mine.md"), "# Mine\n")
	changesLogGit(t, cn, "add", "pub.md", layouttest.Own("bob", "mine.md"))
	changesLogGit(t, cn, "commit", "-q", "-m", "Save pub and mine\n\n"+storage.CoWriterTrailer("carol"))
	sha := headSHA(t, cn)
	for _, c := range []struct {
		user string
		of   history.ChangesOf
		want []string
	}{
		{"bob", history.ChangesOf{}, []string{"carol"}},
		{"bob", history.ChangesOf{Sharing: true}, []string{"carol"}},
		{"alice", history.ChangesOf{}, nil},
	} {
		if e, ok := changesLogEntry(t, cn, c.user, c.of, sha); !ok || !reflect.DeepEqual(e.With, c.want) {
			t.Errorf("to %s (%+v): listed %v with %q, want %q", c.user, c.of, ok, e.With, c.want)
		}
	}
}

// Changes by=carol takes a version carol co-wrote, to who sees all its
// files; to one who doesn't see one of them it isn't taken, as its row
// names no carol (else the filter would tell them she co-wrote it).
func TestChangesByTakesACoWrittenVersionOnlySeenWhole(t *testing.T) {
	storeOnDiskOnly(t, "a commit by hand of two files")
	t.Parallel()
	cn := importOpContent(t)
	pastContentWriteRel(t, cn, "main/pub.md", "# Pub\n")
	pastContentWriteRel(t, cn, layouttest.Own("bob", "mine.md"), "# Mine\n")
	changesLogGit(t, cn, "add", "pub.md", layouttest.Own("bob", "mine.md"))
	changesLogGit(t, cn, "commit", "-q", "-m", "Save pub and mine\n\n"+storage.CoWriterTrailer("carol"))
	sha := headSHA(t, cn)
	for _, c := range []struct {
		user string
		want bool
	}{{"bob", true}, {"alice", false}} {
		if _, ok := changesLogEntry(t, cn, c.user, history.ChangesOf{By: "carol"}, sha); ok != c.want {
			t.Errorf("by=carol to %s: listed %v, want %v", c.user, ok, c.want)
		}
	}
}
