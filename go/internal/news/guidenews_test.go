package news

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// guideNewsWiki: a main space of alice, carol and val (a viewer), with
// outside it oscar (an editor), vera (a viewer) and ann (an admin); the
// wiki's guide, which carol made, then changed, and a page main/a of hers.
func guideNewsWiki(t *testing.T) *newsWiki {
	t.Helper()
	wk := testNews(t, map[string]string{"main/a": "# A\n"})
	newsWithUsers(t, wk, "alice", "carol", "val", "oscar", "vera", "ann")
	users := wk.Store.Settings().Users
	users["val"].Role, users["vera"].Role, users["ann"].Role = people.RoleViewer, people.RoleViewer, people.RoleAdmin
	newsWriteSpace(t, wk, "main", "title = Main\nmembers = alice:owns, carol:writes, val:reads\n")
	newsCommitText(t, wk, "carol", "main/wiki-guide.md", "# Guide\n\none\n", "Create main/wiki-guide")
	newsCommitText(t, wk, "carol", "main/wiki-guide.md", "# Guide\n\ntwo\n", "Update main/wiki-guide")
	return wk
}

// Who watches the wiki's guide from outside the main space, whose past
// they don't see (FindsPast), isn't told who changed it, on Updates or in
// the morning's mail.
func TestAWatcherOutsideIsNotToldWhoChangedTheGuide(t *testing.T) {
	t.Parallel()
	wk := guideNewsWiki(t)
	oscar := access.AsUser("oscar")
	if key := wk.WatchKey(oscar, "main/wiki-guide", ""); key != "main/wiki-guide" {
		t.Fatalf("oscar may not watch the guide: %q", key)
	}
	wk.ChangeWatches("oscar", func(w *shared.Watched) bool {
		w.Watch = map[string]int64{"main/wiki-guide": 1}
		return true
	})
	rows, _ := wk.WatchedShown(&shared.Req{User: oscar})
	for _, row := range rows {
		if row.By != "" {
			t.Errorf("Updates names %q", row.By)
		}
	}
	if _, body := wk.digestFor("oscar", time.Unix(2, 0), wk.Now()).mail(wk.Settings()); strings.Contains(body, "carol") {
		t.Errorf("the mail names carol:\n%s", body)
	}
}

// guideRow: a row of GuideShown as the tests compare it.
type guideRow struct {
	slug, by string
	changes  int
	diff     bool
}

// guideTold: what user is told of the guides, over all rows, which the count
// is the number of.
func guideTold(t *testing.T, wk *newsWiki, rq *shared.Req) []guideRow {
	t.Helper()
	rows, unread := wk.GuideShown(rq)
	if len(unread) > 0 {
		t.Errorf("%s: %s", rq.User.Name, unread)
	}
	if n := wk.GuideCount(rq); n != len(rows) {
		t.Errorf("%s: the count %d, rows %+v", rq.User.Name, n, rows)
	}
	var out []guideRow
	for _, row := range rows {
		for _, r := range row.Pages {
			if r.At.IsZero() || r.Sha == "" || r.Title != "Guide" || r.Href != "/page/"+r.Slug {
				t.Errorf("%s: the row %+v", rq.User.Name, r)
			}
			out = append(out, guideRow{r.Slug, r.By, r.Changes, r.DiffHref != ""})
		}
	}
	return out
}

// guideSha: the last change of the guide, as its row has it.
func guideSha(t *testing.T, wk *newsWiki, rq *shared.Req) string {
	t.Helper()
	rows, _ := wk.GuideShown(rq)
	if len(rows) != 1 || len(rows[0].Pages) != 1 {
		t.Fatalf("%s: rows %+v", rq.User.Name, rows)
	}
	return rows[0].Pages[0].Sha
}

// Every user is told once that the guide changed, though they watch
// nothing and never looked: the last change alone. Who made it, how many and
// the diff only to who reads its past; nothing to who made it, a visitor,
// no one, a user who is disabled, or in sharing mode. It is no watch.
func TestEveryUserIsToldThatTheGuideChanged(t *testing.T) {
	t.Parallel()
	wk := guideNewsWiki(t)
	named, unnamed := []guideRow{{"main/wiki-guide", "carol", 1, true}}, []guideRow{{"main/wiki-guide", "", 0, false}}
	wk.Settings().Users["gone"] = &people.User{Name: "gone", Role: people.RoleEditor, Disabled: true}
	for _, c := range []struct {
		name string
		rq   shared.Req
		want []guideRow
	}{
		{"in the main space", shared.Req{User: access.AsUser("alice")}, named},
		{"a viewer in it", shared.Req{User: access.AsUser("val")}, named},
		{"who made it", shared.Req{User: access.AsUser("carol")}, nil},
		{"an editor outside", shared.Req{User: access.AsUser("oscar")}, unnamed},
		{"a viewer outside", shared.Req{User: access.AsUser("vera")}, unnamed},
		{"an admin outside", shared.Req{User: access.AsUser("ann")}, named},
		{"a connection without the main space", shared.Req{User: access.Asker{Name: "alice", OnlySpaces: true, Spaces: []string{"dev"}}}, unnamed},
		{"a visitor", shared.Req{User: access.Asker{Name: store.Visitor}}, nil},
		{"no one", shared.Req{}, nil},
		{"disabled", shared.Req{User: access.AsUser("gone")}, nil},
		{"sharing mode", shared.Req{User: access.AsUser("alice"), Sharing: true}, nil},
	} {
		if got := guideTold(t, wk, &c.rq); !slices.Equal(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
		if n := wk.WatchCount(&c.rq); n != 0 || len(wk.WatchedItems(c.rq.User)) != 0 {
			t.Errorf("%s: watches %v, %d of them with news", c.name, wk.WatchedItems(c.rq.User), n)
		}
	}
	wk.Cfg.Caps.History = false
	if got := guideTold(t, wk, &shared.Req{User: access.AsUser("alice")}); got != nil {
		t.Errorf("without a history: %+v", got)
	}
}

// Which pages it is of: the guide by any of its names, in any case, a row a
// page, and a folder's. One deleted is told no longer, one renamed to
// another of the names is.
func TestTheGuideIsToldByEachOfItsNames(t *testing.T) {
	t.Parallel()
	wk := guideNewsWiki(t)
	slugs := func() (out []string) {
		for _, r := range guideTold(t, wk, &shared.Req{User: access.AsUser("alice")}) {
			out = append(out, r.slug)
		}
		slices.Sort(out)
		return out
	}
	newsCommitText(t, wk, "carol", "main/Claude.md", "# Guide\n", "Create main/Claude")
	newsCommitText(t, wk, "carol", "main/sub/AGENTS.md", "# Guide\n", "Create main/sub/AGENTS")
	if got := slugs(); !slices.Equal(got, []string{"main/Claude", "main/sub/AGENTS", "main/wiki-guide"}) {
		t.Errorf("told of %v", got)
	}
	text := "# Guide\n\ntwo\n"
	if _, err := wk.Store.Land(store.Landing{User: "carol", Message: "Rename", Writes: []storage.Write{{Rel: "main/wiki-guide.md"}, {Rel: "main/AGENTS.md", Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	if got := slugs(); !slices.Equal(got, []string{"main/AGENTS", "main/Claude", "main/sub/AGENTS"}) {
		t.Errorf("renamed, told of %v", got)
	}
	if _, err := wk.Store.Land(store.Landing{User: "carol", Message: "Delete", Writes: []storage.Write{{Rel: "main/Claude.md"}}}); err != nil {
		t.Fatal(err)
	}
	if got := slugs(); !slices.Equal(got, []string{"main/AGENTS", "main/sub/AGENTS"}) {
		t.Errorf("deleted, told of %v", got)
	}
}

// Mark read reads the change its row showed, kept over another write and
// a restart for who watches nothing; one made since stays, told from there;
// it can be marked unread. Opening the guide reads it.
func TestTheGuidesNewsIsRead(t *testing.T) {
	t.Parallel()
	wk := guideNewsWiki(t)
	rq := &shared.Req{User: access.AsUser("alice")}
	first := guideSha(t, wk, rq)
	second := newsCommitText(t, wk, "ann", "main/wiki-guide.md", "# Guide\n\nthree\n", "Update main/wiki-guide")
	newsCommitText(t, wk, "carol", "main/wiki-guide.md", "# Guide\n\nfour\n", "Update main/wiki-guide")
	read := func(sha string) {
		t.Helper()
		if err := wk.ReadGuides(rq, map[string]string{"main/wiki-guide": sha, "main/a": sha}); err != nil {
			t.Fatal(err)
		}
	}
	want := func(when string, rows ...guideRow) {
		t.Helper()
		if got := guideTold(t, wk, rq); !slices.Equal(got, rows) {
			t.Errorf("%s: %+v, want %+v", when, got, rows)
		}
	}
	unseen := guideRow{"main/wiki-guide", "carol", 1, true}
	read("0000000")
	want("a change that isn't its own marked", unseen)
	read(first)
	read(first) // the same press again: what was seen before it is kept
	want("two changes after the one marked", guideRow{"main/wiki-guide", "carol and ann", 2, true})
	if err := wk.UnreadWatched(rq, "main/wiki-guide"); err != nil {
		t.Fatal(err)
	}
	want("marked twice, then unread", unseen)
	read(second)
	want("one change after the one marked", unseen)
	last := guideSha(t, wk, rq)
	read(last)
	want("the last one marked")
	newsMailOn(t, wk, "alice", "mentioned") // another write of the file
	newsMailOn(t, wk, "alice", "")
	if b, err := os.ReadFile(wk.WatchPath("alice")); err != nil || !strings.Contains(string(b), `"sha": "`+last+`"`) {
		t.Errorf("the file after another write: %s (%v)", b, err)
	}
	wk.WatchStore.By = nil // as at a start
	want("read again")
	if err := wk.UnreadWatched(rq, "main/wiki-guide"); err != nil {
		t.Fatal(err)
	}
	want("marked unread", unseen)
	wk.LookedAt(rq, "main/wiki-guide")
	want("opened")
}

// A row marked read after the last change was seen elsewhere takes that
// look back to nothing older; with a change since, what is newer than the
// row is news again, never less.
func TestAnOlderGuideRowTakesNoLookBack(t *testing.T) {
	t.Parallel()
	wk := guideNewsWiki(t)
	rq := &shared.Req{User: access.AsUser("alice")}
	shown := guideSha(t, wk, rq)
	change := func(text string) {
		newsCommitText(t, wk, "carol", "main/wiki-guide.md", "# Guide\n\n"+text+"\n", "Update")
	}
	read := func() {
		t.Helper()
		if err := wk.ReadGuides(rq, map[string]string{"main/wiki-guide": shown}); err != nil {
			t.Fatal(err)
		}
	}
	change("three")
	wk.LookedAt(rq, "main/wiki-guide")
	if read(); len(guideTold(t, wk, rq)) != 0 {
		t.Error("the last change, seen, is news again")
	}
	change("four")
	if read(); !slices.Equal(guideTold(t, wk, rq), []guideRow{{"main/wiki-guide", "carol", 2, true}}) {
		t.Errorf("after one more: %+v, want both after the row's", guideTold(t, wk, rq))
	}
}

// guideByHand: text committed at rel with git alone, by mallory, dated at.
func guideByHand(t *testing.T, wk *newsWiki, rel, text string, at time.Time) {
	t.Helper()
	page := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
	if err := os.WriteFile(page, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	day := at.UTC().Format(time.RFC3339)
	for _, args := range [][]string{{"add", filepath.Base(page)}, {"commit", "-q", "-m", "by hand"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = filepath.Dir(page)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=mallory", "GIT_AUTHOR_EMAIL=m@x", "GIT_COMMITTER_NAME=mallory", "GIT_COMMITTER_EMAIL=m@x", "GIT_AUTHOR_DATE="+day, "GIT_COMMITTER_DATE="+day)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

// A change of a guide is news whatever its commit's date: one made by hand
// and dated before the one seen, and one after a commit of a clock that was
// ahead. All since the one seen is told; where that is in the history no
// more, the changes the history has, with the last one's diff.
func TestAGuidesChangeIsNewsWhateverItsDate(t *testing.T) {
	newsOnDiskOnly(t, "commits made by git alone")
	t.Parallel()
	for _, c := range []struct {
		name  string
		after func(t *testing.T, wk *newsWiki, look func())
		by    string
		n     int
		since bool
	}{
		{"dated before", func(t *testing.T, wk *newsWiki, look func()) {
			look()
			guideByHand(t, wk, "main/wiki-guide.md", "# Guide\n\nhand\n", time.Now().Add(-time.Hour))
		}, "mallory", 1, false},
		{"dated before, and one more", func(t *testing.T, wk *newsWiki, look func()) {
			look()
			guideByHand(t, wk, "main/wiki-guide.md", "# Guide\n\nhand\n", time.Now().Add(-time.Hour))
			newsCommitText(t, wk, "carol", "main/wiki-guide.md", "# Guide\n\nnext\n", "Update")
		}, "carol and mallory", 2, true},
		{"after a clock ahead", func(t *testing.T, wk *newsWiki, look func()) {
			guideByHand(t, wk, "main/wiki-guide.md", "# Guide\n\nhand\n", time.Now().Add(24*time.Hour))
			look()
			newsCommitText(t, wk, "carol", "main/wiki-guide.md", "# Guide\n\nnext\n", "Update")
		}, "carol", 1, false},
		{"the one seen is gone", func(t *testing.T, wk *newsWiki, look func()) {
			wk.ChangeWatches("alice", func(w *shared.Watched) bool {
				w.Seen["main/wiki-guide"] = shared.SeenAt{At: time.Now().Unix() + 60, Sha: strings.Repeat("f", 40)}
				return true
			})
		}, "carol", 2, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			wk := guideNewsWiki(t)
			rq := &shared.Req{User: access.AsUser("alice")}
			c.after(t, wk, func() { wk.LookedAt(rq, "main/wiki-guide") })
			rows, _ := wk.GuideShown(rq)
			if len(rows) != 1 || wk.GuideCount(rq) != 1 {
				t.Fatalf("rows %+v", rows)
			}
			if r := rows[0].Pages[0]; r.By != c.by || r.Changes != c.n || strings.Contains(r.DiffHref, "?since=") != c.since {
				t.Errorf("by %q, %d changes, %s", r.By, r.Changes, r.DiffHref)
			}
			if guideReadAll(t, wk, "alice"); len(guideTold(t, wk, &shared.Req{User: rq.User})) != 0 {
				t.Error("marked read, it is news still")
			}
		})
	}
}

// Changes' Mark all read reads the watched pages, and no guide, watched or
// not: it is told on Updates, where who doesn't read its past sees it alone.
func TestMarkAllReadOnChangesLeavesTheGuides(t *testing.T) {
	t.Parallel()
	wk := guideNewsWiki(t)
	rq := &shared.Req{User: access.AsUser("alice")}
	wk.ChangeWatches("alice", func(w *shared.Watched) bool {
		w.Watch = map[string]int64{"main/wiki-guide": 1, "main/a": 1}
		return true
	})
	newsCommitText(t, wk, "carol", "main/a.md", "# A\n\ncarol's\n", "Update main/a")
	if n := wk.WatchCount(rq); n != 1 {
		t.Fatalf("%d watched pages with news", n)
	}
	if err := wk.ReadWatched(rq); err != nil {
		t.Fatal(err)
	}
	if n, guides := wk.WatchCount(rq), guideTold(t, wk, rq); n != 0 || len(guides) != 1 {
		t.Errorf("after it %d watched pages with news, the guides %+v", n, guides)
	}
}

// A watch of the guide, or of the folder it is in, doesn't read its news,
// nor has it among the watched pages' and their lines: it is told once.
func TestAWatchedGuideIsToldOnce(t *testing.T) {
	t.Parallel()
	wk := guideNewsWiki(t)
	rq := &shared.Req{User: access.AsUser("alice")}
	for _, key := range []string{"main/wiki-guide", "main/"} {
		if err := wk.SetWatch(rq.User, key, true); err != nil {
			t.Fatal(err)
		}
	}
	if got := guideTold(t, wk, rq); len(got) != 1 {
		t.Errorf("after the watch began: %+v", got)
	}
	wk.ChangeWatches("alice", func(w *shared.Watched) bool { w.Watch["main/wiki-guide"], w.Watch["main/"] = 1, 1; return true })
	newsCommitText(t, wk, "carol", "main/a.md", "# A\n\ncarol's\n", "Update main/a")
	rows, _ := wk.WatchedShown(rq)
	if len(rows) != 1 || rows[0].Slug != "main/a" || wk.WatchCount(rq) != 1 {
		t.Errorf("the watched pages: %+v, count %d; want main/a alone", rows, wk.WatchCount(rq))
	}
	d := wk.digestFor("alice", time.Unix(2, 0), wk.Now())
	if len(d.Pages) != 1 || d.OlderPages != 0 || len(d.Guides) != 1 {
		t.Errorf("the mail: %+v", d)
	}
	if _, has := wk.WatchNewsFor(rq.User, nil)["main/wiki-guide"]; !has {
		t.Error("Changes doesn't mark the watched guide's change as new")
	}
	wk.LookedAt(rq, "main/wiki-guide")
	if _, has := wk.WatchNewsFor(rq.User, nil)["main/wiki-guide"]; has || len(guideTold(t, wk, rq)) != 0 {
		t.Error("one look doesn't read both")
	}
	for _, text := range []string{"three", "four"} {
		newsCommitText(t, wk, "carol", "main/wiki-guide.md", "# Guide\n\n"+text+"\n", "Update main/wiki-guide")
	}
	wk.ChangeWatches("alice", func(w *shared.Watched) bool {
		w.Watch["main/wiki-guide"] = time.Now().Unix() + 60
		delete(w.Watch, "main/")
		return true
	})
	if got := guideTold(t, wk, &shared.Req{User: rq.User}); len(got) != 1 || got[0].changes != 2 {
		t.Errorf("a watch begun after both changes: %+v, want both", got)
	}
}

// What can't be read is never silence: the last commits not known, or the
// main space's not read, say so to who watches nothing, and what was known
// stays; a watch file that can't be read is no look, and Mark read fails.
func TestWhatCantBeReadOfTheGuideIsSaid(t *testing.T) {
	alice := access.AsUser("alice")
	t.Run("not known yet", func(t *testing.T) {
		wk := guideNewsWiki(t)
		sha := guideSha(t, wk, &shared.Req{User: alice})
		watchUnreadRestart(wk)
		ended, end := context.WithCancel(context.Background())
		end()
		rq := &shared.Req{User: alice, Ctx: ended}
		if rows, unread := wk.GuideShown(rq); len(rows) != 0 || !slices.Equal(unread, []string{guidesUnreadSaid}) {
			t.Errorf("rows %+v, the lines %q", rows, unread)
		}
		if !wk.WikiGuideMayBe(rq) {
			t.Error("the user menu leaves the guide out")
		}
		for what, err := range map[string]error{
			"a guide": wk.ReadGuides(rq, map[string]string{"main/wiki-guide": sha}), "a watched page": wk.ReadWatched(rq, "main/a"),
		} {
			if !pagefiles.NothingChanged(err) {
				t.Errorf("Mark read of %s: %v", what, err)
			}
		}
		if err := wk.ReadGuides(rq, nil); err != nil {
			t.Errorf("no guide marked read: %v", err)
		}
		wk.Settings().Users["oscar"].Disabled = true
		if rows, unread := wk.GuideShown(&shared.Req{User: access.AsUser("oscar"), Ctx: ended}); rows != nil || unread != nil {
			t.Errorf("disabled: rows %+v, the lines %q", rows, unread)
		}
		if rows, unread := wk.GuideShown(&shared.Req{User: alice, Ctx: ended, Sharing: true}); rows != nil || unread != nil {
			t.Errorf("sharing mode: rows %+v, the lines %q", rows, unread)
		}
	})
	t.Run("the main space", func(t *testing.T) {
		newsOnDiskOnly(t, "a space's folder that can't be read")
		for _, when := range []string{"from the start", "later"} {
			wk := guideNewsWiki(t)
			wk.ChangeWatches("val", func(w *shared.Watched) bool { w.Watch = map[string]int64{"main/wiki-guide": 1}; return true })
			known := 0
			if when == "later" {
				known = len(guideTold(t, wk, &shared.Req{User: alice}))
			} else {
				watchUnreadRestart(wk)
			}
			dir := filepath.Join(wk.Cfg.Data, "main")
			if err := os.Chmod(dir, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
			for _, name := range []string{"alice", "oscar", "val"} {
				want := []string{guideUnreadSaid, "Whether a guide of Main changed couldn't be read just now."}
				if name == "oscar" { // not in it
					want = want[:1]
				}
				if rows, unread := wk.GuideShown(&shared.Req{User: access.AsUser(name)}); len(rows) != known || !slices.Equal(unread, want) {
					t.Errorf("%s, %s: rows %+v, the lines %q", when, name, rows, unread)
				}
			}
			if g := wk.WikiGuideFor(&shared.Req{User: alice}); g == nil || !g.At.IsZero() || g.By != "" {
				t.Errorf("%s, Connect an assistant: %+v, want the guide without a date", when, g)
			}
			if !wk.WikiGuideMayBe(&shared.Req{User: alice}) {
				t.Errorf("%s: the user menu leaves the guide out", when)
			}
			if when == "later" {
				if err := wk.ReadGuides(&shared.Req{User: alice}, map[string]string{"main/wiki-guide": "0000000"}); err == nil {
					t.Error("a row's change that can't be looked up is marked read")
				}
			}
			if line := wk.WatchUnread(access.AsUser("val")); line != "" {
				t.Errorf("%s, a watch of the guide alone: %q too", when, line)
			}
			if d := wk.digestFor("alice", time.Unix(2, 0), wk.Now()); len(d.guidesUnread) == 0 || d.worthSending() {
				t.Errorf("%s, the mail: %+v", when, d)
			}
			_ = os.Chmod(dir, 0o755)
		}
	})
	t.Run("the watch file", func(t *testing.T) {
		wk := guideNewsWiki(t)
		rq := &shared.Req{User: alice}
		sha := guideSha(t, wk, rq)
		brokenWatchFile(t, wk.Content, "alice")
		wk.WatchStore.By = nil
		if got := guideTold(t, wk, rq); len(got) != 1 {
			t.Errorf("told %+v", got)
		}
		if err := wk.ReadGuides(rq, map[string]string{"main/wiki-guide": sha}); err == nil {
			t.Error("Mark read says it was kept")
		}
	})
}

// The morning's mail has the guide's change, from before the last mail too,
// as no mail went out for it alone; named to who reads its past alone.
func TestTheMorningsMailHasTheGuide(t *testing.T) {
	t.Parallel()
	wk := guideNewsWiki(t)
	now := wk.Now()
	for _, c := range []struct {
		name  string
		since time.Time
		by    string
		end   string
	}{
		{"alice", time.Unix(2, 0), "by carol ", "\n"},
		{"oscar", time.Unix(2, 0), "", "\n"},
		{"alice", now.Add(time.Hour), "by carol ", ", not looked at yet\n"},
		{"carol", time.Unix(2, 0), "none", ""},
	} {
		d := wk.digestFor(c.name, c.since, now)
		if d.worthSending() {
			t.Errorf("%s: a mail is sent for the guide alone", c.name)
		}
		_, body := d.mail(wk.Settings())
		if c.by == "none" {
			if strings.Contains(body, "GUIDES") {
				t.Errorf("%s:\n%s", c.name, body)
			}
			continue
		}
		rows, _ := wk.GuideShown(&shared.Req{User: access.AsUser(c.name)})
		want := "\nGUIDES FOR YOU AND YOUR ASSISTANTS\n\n  The wiki's guide changed\n  main/wiki-guide, " + c.by + "on " + rows[0].Pages[0].At.Format("Jan 2, 15:04") + c.end
		if !strings.Contains(body, want) || c.by == "" && strings.Contains(body, "carol") {
			t.Errorf("%s: no %q in:\n%s", c.name, want, body)
		}
	}
}

// A mention on the wiki's guide tells who it names outside the main space,
// whose past they don't see (FindsPast), of the page and never who wrote
// it: on Updates, in the morning's mail and in the mail of its own. Who told
// them of it with Tell… is named, as they meant to be.
func TestAMentionOnTheGuideNamesItsWriterToWhoReadsItsPast(t *testing.T) {
	wk := guideNewsWiki(t)
	smtp := newsStartSMTP(t)
	newsSet(t, &wk.Cfg.Mail, smtp.config("none"))
	guide := "# Guide\n"
	for i, c := range []struct{ name, by, said string }{
		{"alice", "carol", "carol mentioned you"}, {"ann", "carol", "carol mentioned you"}, {"oscar", "", "You were mentioned"},
	} {
		wk.Settings().Users[c.name].Email = c.name + "@example.com"
		newsMailOn(t, wk, c.name, "mentioned")
		guide += "\nAsk @" + c.name + ".\n"
		newsCommitText(t, wk, "carol", "main/wiki-guide.md", guide, "Update main/wiki-guide")
		if m := wk.MentionsShown(access.AsUser(c.name)); len(m) != 1 || m[0].By != c.by || m[0].Said == "" {
			t.Errorf("Updates to %s: %+v", c.name, m)
		}
		_, morning := wk.digestFor(c.name, time.Unix(2, 0), wk.Now()).mail(wk.Settings())
		tellWhoTo(t, smtp, i+1)
		_, own := smtp.mailsSent()
		for what, text := range map[string]string{"the morning's mail": morning, "the mail": own} {
			if !strings.Contains(text, c.said) || c.by == "" && strings.Contains(text, "carol") {
				t.Errorf("%s to %s:\n%s", what, c.name, text)
			}
		}
	}
	newsMailOn(t, wk, "oscar", "")
	if _, _, err := wk.TellPage(access.AsUser("carol"), "main/wiki-guide", []string{"oscar"}, nil, "Look"); err != nil {
		t.Fatal(err)
	}
	if m := wk.MentionsShown(access.AsUser("oscar")); len(m) != 1 || !m[0].Told || m[0].By != "carol" {
		t.Errorf("told by carol: %+v", m)
	}
}

// guideSpacesWiki: guideNewsWiki's users with the space recipes (Recipes) of
// alice, who owns it, and carol, who made its two guides and the one in a
// folder of the main space, and a guide in alice's personal space that carol
// changed too. Everyone has read the wiki's guide, which isn't there.
func guideSpacesWiki(t *testing.T) *newsWiki {
	t.Helper()
	wk := testNews(t, map[string]string{"main/a": "# A\n", "recipes/a": "# A\n", "~/alice/home/a": "# A\n"})
	newsWithUsers(t, wk, "alice", "carol", "val", "oscar", "ann")
	wk.Settings().Users["ann"].Role = people.RoleAdmin
	newsWriteSpace(t, wk, "main", "title = Main\nmembers = alice:owns, carol:writes, val:reads\n")
	guideRecipes(t, wk, "")
	for _, rel := range []string{"main/sub/AGENTS.md", "recipes/AGENTS.md", "recipes/a/b/claude.md", "~/alice/home/AGENTS.md"} {
		newsCommitText(t, wk, "carol", rel, "# Guide\n", "Create "+rel)
	}
	return wk
}

// guideRecipes: recipes' file, with more in its list and after it.
func guideRecipes(t *testing.T, wk *newsWiki, more string) {
	t.Helper()
	newsWriteSpace(t, wk, "recipes", "title = Recipes\nmembers = alice:owns, carol:writes"+more+"\n")
}

// guideRows: the rows of user, each with what it says and its guides, A–Z.
func guideRows(t *testing.T, wk *newsWiki, user string) (out []string) {
	t.Helper()
	rq := &shared.Req{User: access.AsUser(user)}
	guideTold(t, wk, rq)
	rows, _ := wk.GuideShown(rq)
	for _, row := range rows {
		var slugs []string
		for _, p := range row.Pages {
			slugs = append(slugs, p.Slug)
		}
		slices.Sort(slugs)
		out = append(out, row.Space+", "+row.Said()+": "+strings.Join(slugs, " "))
	}
	slices.Sort(out)
	return out
}

// guideReadAll: user marks every row read.
func guideReadAll(t *testing.T, wk *newsWiki, user string) {
	t.Helper()
	rq := &shared.Req{User: access.AsUser(user)}
	rows, _ := wk.GuideShown(rq)
	for _, row := range rows {
		shown := map[string]string{}
		for _, p := range row.Pages {
			shown[p.Slug] = p.Sha
		}
		if err := wk.ReadGuides(rq, shown); err != nil {
			t.Fatal(err)
		}
	}
}

// Who is in a space is told of its guides, its folders' among them, in one
// row; of the main space's folders who is in that; nobody else, an admin
// neither, and of a user's own guide nobody. Who joins is told once, who
// left nothing, and who comes back what changed meanwhile. An archived
// space's stay told to who still sees it, a closed one's to no one.
func TestWhoIsInASpaceIsToldOfItsGuides(t *testing.T) {
	t.Parallel()
	wk := guideSpacesWiki(t)
	recipes := "recipes, Recipes: 2 guides changed: recipes/AGENTS recipes/a/b/claude"
	folders := "main, Main: 1 guide changed: main/sub/AGENTS"
	want := func(when, user string, rows ...string) {
		t.Helper()
		if got := guideRows(t, wk, user); !slices.Equal(got, rows) {
			t.Errorf("%s, %s: %q, want %q", when, user, got, rows)
		}
	}
	want("made", "alice", folders, recipes)
	want("made", "carol")
	want("made", "val", folders)
	want("made", "oscar")
	want("made", "ann")
	narrowed := &shared.Req{User: access.Asker{Name: "alice", OnlySpaces: true, Spaces: []string{"recipes"}}}
	if rows, _ := wk.GuideShown(narrowed); len(rows) != 1 || rows[0].Space != "recipes" || rows[0].Pages[0].By != "carol" {
		t.Errorf("a connection with recipes alone: %+v", rows)
	}
	_, body := wk.digestFor("alice", time.Unix(2, 0), wk.Now()).mail(wk.Settings())
	for _, line := range []string{"\n  Recipes: 2 guides changed\n", "\n  Main: 1 guide changed\n  main/sub/AGENTS, by carol on "} {
		if !strings.Contains(body, line) {
			t.Errorf("the mail lacks %q:\n%s", line, body)
		}
	}

	guideRecipes(t, wk, ", oscar:reads")
	want("joined", "oscar", recipes)
	guideReadAll(t, wk, "oscar")
	want("joined and read", "oscar")
	guideRecipes(t, wk, "")
	newsCommitText(t, wk, "carol", "recipes/AGENTS.md", "# Guide\n\ntwo\n", "Update recipes/AGENTS")
	want("left", "oscar")
	guideRecipes(t, wk, ", oscar:reads")
	want("back", "oscar", "recipes, Recipes: 1 guide changed: recipes/AGENTS")

	guideRecipes(t, wk, "\narchived = yes")
	want("archived", "alice", folders, recipes)
	guideRecipes(t, wk, "\nended = yes")
	want("closed", "alice", folders)
}

// Of a space with more guides changed than Updates lists, the first are told
// in full, one looked at before by all that changed since, and the rest are
// counted; Mark read takes them all.
func TestARowOfManyGuidesListsTheFirst(t *testing.T) {
	t.Parallel()
	wk := guideSpacesWiki(t)
	guideRows(t, wk, "alice")
	rq := &shared.Req{User: access.AsUser("alice")}
	guideReadAll(t, wk, "alice")
	text := "# Guide\n\nmore\n"
	var writes []storage.Write
	for i := range guidesListedMost + 2 {
		writes = append(writes, storage.Write{Rel: fmt.Sprintf("recipes/f%02d/AGENTS.md", i), Text: &text})
	}
	if _, err := wk.Store.Land(store.Landing{User: "carol", Message: commitwords.Subject("Many"), Writes: writes}); err != nil {
		t.Fatal(err)
	}
	rows, _ := wk.GuideShown(rq)
	if len(rows) != 1 || rows[0].Said() != "Recipes: 32 guides changed" {
		t.Fatalf("rows %+v", rows)
	}
	listed, left := rows[0].Listed(), rows[0].Left()
	if len(listed) != guidesListedMost || listed[0].Title != "Guide" || len(left) != 2 || left[0].Slug != "recipes/f30/AGENTS" || left[0].Sha == "" {
		t.Errorf("listed %d, %+v; left %+v", len(listed), listed[0], left)
	}
	guideReadAll(t, wk, "alice")
	if got := guideRows(t, wk, "alice"); len(got) != 0 {
		t.Errorf("read, still told: %q", got)
	}
}

// Connect an assistant names the wiki's guide to who reads it, with who
// changed it for who reads its past, the reader too; without a date where
// its last change isn't known, and not at all where there is none or in
// sharing mode.
func TestTheWikisGuideIsNamedWithItsLastChange(t *testing.T) {
	t.Parallel()
	wk := guideNewsWiki(t)
	said := func(rq shared.Req) string {
		g := wk.WikiGuideFor(&rq)
		if g == nil {
			return "none"
		}
		return fmt.Sprintf("%s by %q, dated %v", g.Href, g.By, !g.At.IsZero())
	}
	want := func(when string, rq shared.Req, want string) {
		t.Helper()
		if got := said(rq); got != want {
			t.Errorf("%s: %s, want %s", when, got, want)
		}
	}
	const named, unnamed, undated = `/page/main/wiki-guide by "carol", dated true`, `/page/main/wiki-guide by "", dated true`, `/page/main/wiki-guide by "", dated false`
	alice := shared.Req{User: access.AsUser("alice")}
	want("in the main space", alice, named)
	if !wk.WikiGuideMayBe(&alice) {
		t.Error("the user menu leaves the guide out")
	}
	want("who made it", shared.Req{User: access.AsUser("carol")}, named)
	want("an admin outside", shared.Req{User: access.AsUser("ann")}, named)
	want("an editor outside", shared.Req{User: access.AsUser("oscar")}, unnamed)
	want("sharing mode", shared.Req{User: access.AsUser("alice"), Sharing: true}, "none")
	want("no one", shared.Req{User: access.Asker{Name: store.Visitor}}, "none")
	wk.Cfg.Caps.History = false
	want("without a history", alice, undated)
	if !wk.WikiGuideMayBe(&alice) {
		t.Error("without a history the user menu leaves the guide out")
	}
	wk.Cfg.Caps.History = true
	if _, err := wk.Store.Land(store.Landing{User: "carol", Message: commitwords.Subject("Delete"), Writes: []storage.Write{{Rel: "main/wiki-guide.md"}}}); err != nil {
		t.Fatal(err)
	}
	want("deleted", alice, "none")
	wk.LastCommitsNow(nil) // as the bell does before the menu
	if wk.WikiGuideMayBe(&shared.Req{User: access.AsUser("alice")}) {
		t.Error("deleted, the user menu leads to the guide still")
	}
	wk.Cfg.Caps.History = false
	if wk.WikiGuideMayBe(&alice) {
		t.Error("deleted, without a history the user menu leads to the guide")
	}
	ended, end := context.WithCancel(context.Background())
	end()
	if !wk.WikiGuideMayBe(&shared.Req{User: access.AsUser("alice"), Ctx: ended}) {
		t.Error("without a history, and no answer, the user menu leaves the guide out")
	}
}

// The guides told follow the commits, with no restart: a folder's move and a
// delete (a store that goes: TestLastCommitsScanANewSpaceAlone in pages).
func TestTheSpacesGuidesFollowTheCommits(t *testing.T) {
	t.Parallel()
	wk := guideSpacesWiki(t)
	guideRows(t, wk, "alice") // read once: what follows is taken in
	land := func(msg string, writes ...storage.Write) {
		t.Helper()
		if _, err := wk.Store.Land(store.Landing{User: "carol", Message: commitwords.Subject(msg), Writes: writes}); err != nil {
			t.Fatal(err)
		}
	}
	want := func(when string, recipes ...string) {
		t.Helper()
		got := slices.DeleteFunc(guideRows(t, wk, "alice"), func(row string) bool { return strings.HasPrefix(row, "main, ") })
		if !slices.Equal(got, recipes) {
			t.Errorf("%s: %q, want %q", when, got, recipes)
		}
	}
	text := "# Guide\n"
	land("Move", storage.Write{Rel: "recipes/a/b/claude.md"}, storage.Write{Rel: "recipes/c/claude.md", Text: &text})
	want("moved", "recipes, Recipes: 2 guides changed: recipes/AGENTS recipes/c/claude")
	land("Delete", storage.Write{Rel: "recipes/AGENTS.md"})
	want("deleted", "recipes, Recipes: 1 guide changed: recipes/c/claude")
}

// While a space's history can't be read, what was known of its guides is
// still told, but for one that is no longer there.
func TestAGuideGoneWhileItsSpaceIsUnreadIsNotTold(t *testing.T) {
	newsOnDiskOnly(t, "a space's repository that can't be read")
	wk := guideSpacesWiki(t)
	guideRows(t, wk, "alice")
	git := filepath.Join(wk.Cfg.Data, "recipes", ".git")
	if err := os.Chmod(git, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(git, 0o755) })
	if err := os.Remove(filepath.Join(wk.Cfg.Data, "recipes", "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	rows, unread := wk.GuideShown(&shared.Req{User: access.AsUser("alice")})
	i := slices.IndexFunc(rows, func(r GuideRow) bool { return r.Space == "recipes" })
	if i < 0 || len(rows[i].Pages) != 1 || rows[i].Pages[0].Slug != "recipes/a/b/claude" || len(unread) != 1 {
		t.Errorf("rows %+v, the lines %q", rows, unread)
	}
}

// A space whose history can't be read is said by its title to who is in it,
// and to nobody else that there is anything; a user's own is no news.
func TestASpacesGuidesThatCantBeReadAreSaidToItsMembers(t *testing.T) {
	newsOnDiskOnly(t, "a space's folder that can't be read")
	wk := guideSpacesWiki(t)
	// A folder with a guide's name is no guide: a watch of it has its line.
	wk.ChangeWatches("alice", func(w *shared.Watched) bool { w.Watch = map[string]int64{"recipes/agents/": 1}; return true })
	watchUnreadRestart(wk)
	for _, rel := range []string{"recipes", "~/alice/home"} {
		dir := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		if err := os.Chmod(dir, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	}
	for name, want := range map[string][]string{"alice": {"Whether a guide of Recipes changed couldn't be read just now."}, "val": nil, "oscar": nil, "ann": nil} {
		if _, unread := wk.GuideShown(&shared.Req{User: access.AsUser(name)}); !slices.Equal(unread, want) {
			t.Errorf("%s: %q, want %q", name, unread, want)
		}
	}
	if wk.WatchUnread(access.AsUser("alice")) != watchUnreadSaid {
		t.Error("no line for a watch of recipes/agents/")
	}
}
