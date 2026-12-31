package news

import (
	"database/sql"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// watchUnreadWiki: bob in dev and zeta, alice in zeta, ann an admin in
// neither, each watching main/a, zeta/a, dev/a, dev/ and ~/ (what they no
// longer see too), and carol's change of each page since; the clock the
// test's.
func watchUnreadWiki(t *testing.T) (*newsWiki, *time.Time) {
	t.Helper()
	wk := testNews(t, map[string]string{"main/a": "# A\n", "zeta/a": "# Z\n", "dev/a": "# D\n", "dev/b": "# B\n"})
	newsWithGroups(t, wk, nil, "alice:zeta", "bob:dev,zeta", "carol:dev,zeta", "ann")
	wk.Store.Settings().Users["ann"].Role = people.RoleAdmin
	for _, name := range []string{"alice", "bob", "ann", store.Visitor} {
		wk.ChangeWatches(name, func(w *shared.Watched) bool {
			w.Watch = map[string]int64{"main/a": 1, "zeta/a": 1, "dev/a": 1, "dev/": 1, "~/": 1}
			return true
		})
	}
	for _, slug := range []string{"main/a", "zeta/a", "dev/a", "dev/b"} {
		newsCommitText(t, wk, "carol", slug+".md", "# P\n\ncarol's\n", "Update "+slug)
	}
	now := time.Now()
	newsSet(t, &wk.Store.Clock, func() time.Time { return now })
	return wk, &now
}

// watchUnreadBreak: dev can't be read (its folder on git, the row of dev/a
// in the SQLite store), until mend.
func watchUnreadBreak(t *testing.T, wk *newsWiki) (mend func()) {
	t.Helper()
	data := wk.Store.Cfg.Data
	if !storetest.KeptWhole() {
		dir := filepath.Join(data, "dev")
		if err := os.Chmod(dir, 0); err != nil {
			t.Fatal(err)
		}
		mend = func() { _ = os.Chmod(dir, 0o755) }
		t.Cleanup(mend)
		return mend
	}
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: filepath.Join(data, store.DBName)}).EscapedPath()+"?_pragma=busy_timeout(10000)")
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

// watchUnreadTold: all user is told: Updates' rows and how many more, the
// bell's number, the line, and the morning's mail.
type watchUnreadTold struct {
	shown         []ShownWatched
	more, count   int
	line          bool
	subject, body string
}

func watchUnreadTell(wk *newsWiki, user access.Asker) watchUnreadTold {
	var told watchUnreadTold
	told.shown, told.more = wk.WatchedShown(&shared.Req{User: user})
	told.count = wk.WatchCount(&shared.Req{User: user})
	told.line = wk.WatchUnread(user) != ""
	d := wk.digestFor(user.Name, time.Unix(2, 0), wk.Store.Now())
	told.subject, told.body = d.mail(wk.Store.Settings())
	return told
}

// watchUnreadRestart: the wiki's last commits are forgotten, as at a start.
func watchUnreadRestart(wk *newsWiki) {
	wk.LastCommits.Lock()
	defer wk.LastCommits.Unlock()
	wk.LastCommits.Wiki = ""
}

// watchUnreadLater: d passes on the clock, and the look at what couldn't be
// read that the next request starts is waited for.
func watchUnreadLater(t *testing.T, wk *newsWiki, now *time.Time, d time.Duration) {
	t.Helper()
	*now = now.Add(d)
	for end := time.Now().Add(20 * time.Second); wk.LastCommitsNow(nil) && len(wk.LastCommitsUnread()) > 0; {
		if time.Now().After(end) {
			t.Fatal("still unread")
		}
		time.Sleep(time.Millisecond)
	}
}

// A space that can't be read, from the start or later, changes nothing of
// what those outside it are told, an admin and bob narrowed to main among
// them, whatever they still watch there; bob, who is in it, is told that
// some of what he watches couldn't be read, without its name, on Updates
// and in the mail, nothing of it counted or marked seen, and its news come
// once it is back.
func TestWatchUnreadTellsWhoSeesTheSpaceAlone(t *testing.T) {
	for _, when := range []string{"from the start", "later"} {
		t.Run(when, func(t *testing.T) {
			wk, now := watchUnreadWiki(t)
			if when == "later" && storetest.KeptWhole() {
				t.Skip("the history of a damaged row's page is still read: nothing is missing")
			}
			bob := access.AsUser("bob")
			outside := map[string]access.Asker{"alice": access.AsUser("alice"), "ann": access.AsUser("ann"),
				"a visitor": {Name: store.Visitor}, "bob in main": {Name: "bob", OnlySpaces: true, Spaces: []string{"main"}}}
			healthy := map[string]watchUnreadTold{"bob": watchUnreadTell(wk, bob)}
			for who, user := range outside {
				healthy[who] = watchUnreadTell(wk, user)
			}
			if h := healthy["bob"]; h.count != 4 || h.line || healthy["alice"].count != 2 || healthy["ann"].count != 1 {
				t.Fatalf("healthy: bob %d, alice %d, ann %d; want 4, 2, 1", healthy["bob"].count, healthy["alice"].count, healthy["ann"].count)
			}
			mend := watchUnreadBreak(t, wk)
			if when == "from the start" {
				watchUnreadRestart(wk)
				if wk.digestFor("bob", time.Unix(2, 0), wk.Store.Now()).pagesUnread == "" {
					t.Error("bob's mail, the first look after the start: no line")
				}
			}
			for who, user := range outside {
				if who == "bob in main" {
					continue // his mail is bob's own, never narrowed; below
				}
				if got := watchUnreadTell(wk, user); !reflect.DeepEqual(got, healthy[who]) {
					t.Errorf("%s, dev broken: %+v\nwant %+v", who, got, healthy[who])
				}
			}
			if wk.WatchUnread(outside["bob in main"]) != "" {
				t.Error("bob narrowed to main is told that something couldn't be read")
			}
			got := watchUnreadTell(wk, bob)
			want := 2 // and what was known of dev, where it broke later
			if when == "later" {
				want = 4
			}
			if !got.line || got.count != want {
				t.Errorf("bob: line %v, count %d; want the line and %d", got.line, got.count, want)
			}
			if !strings.Contains(got.body, watchUnreadSaid) || strings.Contains(watchUnreadSaid, "dev") {
				t.Errorf("bob's mail: %s", got.body)
			}
			seen := maps.Clone(wk.WatchesOf("bob").Seen)
			wk.ReadWatched(&shared.Req{User: bob}, "main/a")
			seen["main/a"] = wk.WatchesOf("bob").Seen["main/a"]
			if now := wk.WatchesOf("bob").Seen; !maps.Equal(now, seen) {
				t.Errorf("seen after main/a was read: %v, want %v", now, seen)
			}
			mend()
			newsCommitText(t, wk, "carol", "dev/b.md", "# B\n\ncarol's, later\n", "Update dev/b")
			watchUnreadLater(t, wk, now, time.Hour)
			news := wk.WatchNewsFor(bob, nil)
			_, a := news["dev/a"]
			_, b := news["dev/b"]
			if !a || !b || len(news) != 3 || wk.WatchUnread(bob) != "" {
				t.Errorf("bob, dev back: %v, line %q; want dev/a, dev/b and zeta/a", news, wk.WatchUnread(bob))
			}
		})
	}
}

// A mail is sent for what is new, never for the line alone; with it, the
// line stands under Pages you watch though none of them changed.
func TestWatchUnreadSendsNoMailOfItsOwn(t *testing.T) {
	d := digest{user: "bob", pagesUnread: watchUnreadSaid}
	if d.worthSending() {
		t.Error("a mail is sent for the line alone")
	}
	d.DueToday = []digestTask{{Path: "/tasks?task=t", Title: "Water"}}
	if _, body := d.mail(&people.Settings{}); !strings.Contains(body, "\nPAGES YOU WATCH\n\n  "+watchUnreadSaid+"\n") {
		t.Errorf("the mail: %s", body)
	}
}

// Which watch lacks what: a page in the unread folder or a folder in it or
// above it, told only to who sees the unread folder itself.
func TestWatchLacksIsJudgedByTheUnreadFolder(t *testing.T) {
	wk, _ := watchUnreadWiki(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	for _, c := range []struct {
		user        access.Asker
		key, unread string
		want        bool
	}{
		{bob, "dev/a", "dev", true}, {bob, "dev/", "dev", true}, {bob, "dev/sub/", "dev", true},
		{bob, "zeta/a", "dev", false}, {bob, "device/a", "dev", false},
		{alice, "dev/a", "dev", false}, {alice, "dev/", "dev", false},
		{alice, "~/", "~/alice/home", true}, {bob, "~/", "~/alice/home", false},
		{alice, "zeta/a", "", true}, {alice, "dev/a", "", false}, // a wiki kept whole
	} {
		if got := watchLacks(wk.News, c.user, c.key, c.unread); got != c.want {
			t.Errorf("%s, watching %s, %q unread: %v", c.user.Name, c.key, c.unread, got)
		}
	}
}

// A page deleted in a space that couldn't be read a moment before is no
// news, though what was known of it is kept until the space is read again;
// one the store can't say it of stays.
func TestWatchUnreadLeavesOutAPageThatIsGone(t *testing.T) {
	newsOnDiskOnly(t, "a space's folder that can't be read; a damaged row leaves the history readable")
	wk, _ := watchUnreadWiki(t)
	bob := access.AsUser("bob")
	wk.WatchNewsFor(bob, nil)
	mend := watchUnreadBreak(t, wk)
	if _, a := wk.WatchNewsFor(bob, nil)["dev/a"]; !a {
		t.Error("dev/a is no news while nobody can say whether it is there")
	}
	mend()
	if _, err := wk.Store.Land(store.Landing{User: "carol", Message: "Delete dev/a", Writes: []storage.Write{{Rel: "dev/a.md"}}}); err != nil {
		t.Fatal(err)
	}
	news := wk.WatchNewsFor(bob, nil)
	_, a := news["dev/a"]
	_, b := news["dev/b"]
	if a || !b || wk.WatchUnread(bob) == "" {
		t.Errorf("news of the deleted dev/a %v, of dev/b %v, the line %q; want dev/b's and the line", a, b, wk.WatchUnread(bob))
	}
	if told := watchUnreadTell(wk, bob); told.count != 3 || strings.Contains(told.body, "dev/a") {
		t.Errorf("the bell %d, the mail: %s", told.count, told.body)
	}
}
