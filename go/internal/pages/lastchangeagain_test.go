package pages

import (
	"database/sql"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// lastAgainWiki: alice in zeta, bob in dev and zeta, a page or two of main,
// zeta and dev landed by bob; the clock the test's.
func lastAgainWiki(t *testing.T) (*Pages, *time.Time) {
	t.Helper()
	pg := testPages(t, nil)
	accesstest.Groups(t, pg.Access, nil, "alice:zeta", "bob:dev,zeta")
	if !storetest.KeptWhole() {
		storetest.GitOn(t, pg.Store, "dev", "zeta")
	}
	pg.PageStore() // opened before the first landing
	for _, slug := range []string{"main/a", "zeta/a", "dev/a", "dev/b"} {
		r5SplitLand(t, pg, "bob", slug+".md", r5SplitText("# "+slug+"\n"))
	}
	now := time.Now()
	pg.Clock = func() time.Time { return now }
	return pg, &now
}

// lastAgainBreaks: the ways dev is broken, each giving what mends it: on
// git its folder can't be read, its repository's objects are gone, or it has
// no repository to open; in the SQLite store the row of dev/a is damaged.
func lastAgainBreaks() map[string]func(t *testing.T, pg *Pages) (mend func()) {
	if storetest.KeptWhole() {
		return map[string]func(*testing.T, *Pages) func(){"damaged row": lastAgainDamage}
	}
	return map[string]func(*testing.T, *Pages) func(){"unreadable": lastAgainShut, "no objects": lastAgainEmpty, "no repository": lastAgainUnopened}
}

// lastAgainOnStores: run for each way dev is broken, on git and, under the
// tag sqlitestore, in the SQLite store (foldersOnStores, for its opener).
func lastAgainOnStores(t *testing.T, run func(t *testing.T, how string, breaks func(*testing.T, *Pages) func())) {
	foldersOnStores(t, func(t *testing.T, _ *Pages) {
		for how, breaks := range lastAgainBreaks() {
			t.Run(how, func(t *testing.T) { run(t, how, breaks) })
		}
	})
}

func lastAgainShut(t *testing.T, pg *Pages) func() {
	t.Helper()
	dir := filepath.Join(pg.Cfg.Data, "dev")
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	mend := func() { _ = os.Chmod(dir, 0o755) }
	t.Cleanup(mend)
	return mend
}

func lastAgainEmpty(t *testing.T, pg *Pages) func() {
	t.Helper()
	dir := filepath.Join(pg.Cfg.Data, "dev", ".git", "objects")
	if err := os.Rename(dir, dir+"-away"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := os.Remove(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(dir+"-away", dir); err != nil {
			t.Fatal(err)
		}
	}
}

// lastAgainUnopened: dev's .git is away and its store not open yet, so its
// history can't be opened, as where the others fail at its head or log.
func lastAgainUnopened(t *testing.T, pg *Pages) func() {
	t.Helper()
	dir := filepath.Join(pg.Cfg.Data, "dev", ".git")
	if err := os.Rename(dir, dir+"-away"); err != nil {
		t.Fatal(err)
	}
	pg.SplitStores(pg.HistoryKeys()) // the pages opened again
	if _, err := pg.HistoryIn("dev"); err == nil {
		t.Fatal("dev's history is opened without a repository")
	}
	return func() {
		if err := os.Rename(dir+"-away", dir); err != nil {
			t.Fatal(err)
		}
	}
}

func lastAgainDamage(t *testing.T, pg *Pages) func() {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: filepath.Join(pg.Cfg.Data, store.DBName)}).EscapedPath()+"?_pragma=busy_timeout(10000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	var was any
	if err := db.QueryRow("SELECT stamp FROM entries WHERE rel = 'dev/a.md'").Scan(&was); err != nil {
		t.Fatal(err)
	}
	set := func(to any) {
		if _, err := db.Exec("UPDATE entries SET stamp = ? WHERE rel = 'dev/a.md'", to); err != nil {
			t.Fatal(err)
		}
	}
	set("broken")
	return func() { set(was) }
}

// lastAgainSays: who changed the pages last, as user is told ("" unknown);
// a page's file taken as older than any commit.
func lastAgainSays(t *testing.T, pg *Pages, user string, slugs ...string) []string {
	t.Helper()
	by := pg.WhoChanged(&shared.Req{User: access.AsUser(user)})
	if by == nil {
		t.Fatal("not known")
	}
	var out []string
	for _, slug := range slugs {
		out = append(out, by(slug, time.Unix(1, 0)))
	}
	return out
}

// lastAgainLooked: the look at what couldn't be read that a request starts
// now, waited for; whether there was one: it may have ended by the time
// the request has, but leaves no store it was for noted as before, each is
// read or to be tried again later.
func lastAgainLooked(pg *Pages) bool {
	lc := &pg.LastCommits
	lc.RLock()
	before := maps.Clone(lc.unread)
	lc.RUnlock()
	pg.LastCommitsNow(nil)
	lc.RLock()
	again := lc.again
	lc.RUnlock()
	if again != nil {
		<-again
	}
	lc.RLock()
	defer lc.RUnlock()
	for key, was := range before {
		if u, still := lc.unread[key]; !still || !u.next.Equal(was.next) {
			return true
		}
	}
	return false
}

// lastAgainMinute: a minute passes for pg, and what couldn't be read is
// looked at again.
func lastAgainMinute(pg *Pages) {
	later := time.Now().Add(time.Minute)
	pg.Clock = func() time.Time { return later }
	lastAgainLooked(pg)
}

// A space broken from the start takes nobody else's names; it is tried
// again once a wait, twice as long each time, and once it is back its
// pages have theirs, without a restart.
func TestLastCommitsPassOverASpaceBrokenAtTheStartOnEveryStore(t *testing.T) {
	lastAgainOnStores(t, func(t *testing.T, how string, breaks func(*testing.T, *Pages) func()) {
		pg, now := lastAgainWiki(t)
		mend := breaks(t, pg)
		if got := lastAgainSays(t, pg, "alice", "main/a", "zeta/a"); !slices.Equal(got, []string{"by bob", "by bob"}) {
			t.Errorf("alice, dev broken: %q", got)
		}
		if got := lastAgainSays(t, pg, "bob", "dev/a", "dev/b"); !slices.Equal(got, []string{"", ""}) {
			t.Errorf("bob, dev broken: %q", got)
		}
		if got := pg.LastCommitsUnread(); !slices.Equal(got, []string{"dev"}) {
			t.Errorf("unread: %q", got)
		}
		for _, wait := range []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute} {
			*now = now.Add(wait - time.Second)
			gits, walks := pg.lastCommitGits.Load(), pg.PageWalks.Load()
			if lastAgainLooked(pg) || pg.lastCommitGits.Load() != gits || pg.PageWalks.Load() != walks {
				t.Errorf("looked at again before %v had passed", wait)
			}
			*now = now.Add(time.Second)
			if !lastAgainLooked(pg) {
				t.Errorf("not looked at again after %v", wait)
			}
			if lastAgainLooked(pg) {
				t.Errorf("looked at twice after %v", wait)
			}
		}
		mend()
		*now = now.Add(time.Hour)
		if !lastAgainLooked(pg) {
			t.Error("not looked at again once mended")
		}
		if got := lastAgainSays(t, pg, "bob", "main/a", "dev/a", "dev/b"); !slices.Equal(got, []string{"by bob", "by bob", "by bob"}) {
			t.Errorf("bob, dev back: %q", got)
		}
		if got := pg.LastCommitsUnread(); len(got) != 0 {
			t.Errorf("unread, dev back: %q", got)
		}
		scanned := pg.scannedCommits.Load()
		*now = now.Add(24 * time.Hour)
		if lastAgainLooked(pg) || pg.scannedCommits.Load() != scanned {
			t.Error("looked at again though all was read")
		}
	})
}

// A space that breaks once its pages are known stops nobody either: what
// is landed elsewhere is taken in, and what was known of the broken one's
// pages stays until it can be read, without being told as who changed them
// last.
func TestLastCommitsPassOverASpaceBrokenLaterOnEveryStore(t *testing.T) {
	lastAgainOnStores(t, func(t *testing.T, how string, breaks func(*testing.T, *Pages) func()) {
		pg, now := lastAgainWiki(t)
		if got := lastAgainSays(t, pg, "bob", "main/a", "dev/a"); !slices.Equal(got, []string{"by bob", "by bob"}) {
			t.Fatalf("healthy: %q", got)
		}
		mend := breaks(t, pg)
		r5SplitLand(t, pg, "alice", "zeta/a.md", r5SplitText("# A\n\nalice's\n"))
		if got := lastAgainSays(t, pg, "alice", "main/a", "zeta/a"); !slices.Equal(got, []string{"by bob", "by alice"}) {
			t.Errorf("alice, dev broken: %q", got)
		}
		if how == "unreadable" || how == "no repository" { // else its history stands as it was read, or can still be
			if got := pg.LastCommitsUnread(); !slices.Equal(got, []string{"dev"}) {
				t.Errorf("unread: %q", got)
			}
			if got := lastAgainSays(t, pg, "bob", "dev/a"); got[0] != "" {
				t.Errorf("bob is told an old name of a history that can't be read: %q", got)
			}
		}
		pg.LastCommits.RLock()
		_, kept := pg.LastCommits.Pages["dev/a.md"]
		pg.LastCommits.RUnlock()
		if !kept {
			t.Error("what was known of dev/a is dropped")
		}
		mend()
		r5SplitLand(t, pg, "alice", "dev/a.md", r5SplitText("# A\n\nalice's\n"))
		*now = now.Add(time.Minute)
		lastAgainLooked(pg)
		if got := lastAgainSays(t, pg, "bob", "main/a", "zeta/a", "dev/a", "dev/b"); !slices.Equal(got, []string{"by bob", "by alice", "by alice", "by bob"}) {
			t.Errorf("bob, dev back: %q", got)
		}
	})
}

// A space made while another is broken is scanned alone, the broken one
// not asked before its wait; one that is gone takes its pages along.
func TestLastCommitsScanANewSpaceAlone(t *testing.T) {
	storeOnDiskOnly(t, "a repository a space")
	pg, _ := lastAgainWiki(t)
	mend := lastAgainShut(t, pg)
	lastAgainSays(t, pg, "alice", "main/a")
	mend() // to make yard; dev's wait hasn't passed
	accesstest.Groups(t, pg.Access, nil, "alice:zeta,yard", "bob:dev,zeta")
	storetest.GitOn(t, pg.Store, "yard")
	r5SplitLand(t, pg, "alice", "yard/a.md", r5SplitText("# Yard\n"))
	gits, scanned := pg.lastCommitGits.Load(), pg.scannedCommits.Load()
	if got := lastAgainSays(t, pg, "alice", "main/a", "yard/a"); !slices.Equal(got, []string{"by bob", "by alice"}) {
		t.Errorf("alice, yard made: %q", got)
	}
	if n := pg.lastCommitGits.Load() - gits; n != 2 {
		t.Errorf("git asked %d times, want 2 (yard's head and log)", n)
	}
	if n := pg.scannedCommits.Load() - scanned; n < 1 || n > 2 {
		t.Errorf("%d commits scanned, want yard's alone", n)
	}
	r5SplitLand(t, pg, "alice", "yard/b/AGENTS.md", r5SplitText("# Yard\n"))
	r5SplitLand(t, pg, "bob", "main/wiki-guide.md", r5SplitText("# Guide\n"))
	guides := func() []string {
		return slices.Sorted(maps.Keys(pg.GuideCommits(func(string) bool { return true })))
	}
	if pg.LastCommitsNow(nil); !slices.Equal(guides(), []string{"main/wiki-guide", "yard/b/AGENTS"}) {
		t.Errorf("the guides, yard made: %q", guides())
	}
	r5SplitLand(t, pg, "bob", "main/AGENTS.md", r5SplitText("# Guide\n"))
	pg.LastCommitsNow(nil)
	r5SplitLand(t, pg, "bob", "main/AGENTS.md", nil)
	if pg.LastCommitsNow(nil); !slices.Equal(guides(), []string{"main/wiki-guide", "yard/b/AGENTS"}) {
		t.Errorf("the guides, one deleted: %q", guides())
	}
	marks := must(pg.HistoryMarks())
	delete(marks, "yard")
	pg.forgetStores(marks)
	if got := guides(); !slices.Equal(got, []string{"main/wiki-guide"}) {
		t.Errorf("the guides, yard gone: %q", got)
	}
	pg.LastCommits.RLock()
	defer pg.LastCommits.RUnlock()
	_, yard := pg.LastCommits.Pages["yard/a.md"]
	_, main := pg.LastCommits.Pages["main/a.md"]
	if _, at := pg.LastCommits.at["yard"]; yard || at || !main {
		t.Errorf("yard gone: its page kept %v, its head kept %v, main's page kept %v", yard, at, main)
	}
}
