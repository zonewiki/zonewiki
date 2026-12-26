package web

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// notePagesNote: a note of alice.
const notePagesNote = "~/alice/home/2026-01-02_10-00-00_idea"

// notePagesSaid: the pages alice's note view offers to append to, as the
// view's HTML lists them, in sharing mode or not.
func notePagesSaid(t *testing.T, wk *wiki.Wiki, sharing bool) string {
	t.Helper()
	req := httptest.NewRequest("GET", "/page/"+notePagesNote, nil)
	req.Host = "localhost"
	req.AddCookie(gateSession(t, wk, "alice"))
	if sharing {
		req.AddCookie(&http.Cookie{Name: sharingCookie, Value: "1"})
	}
	w := httptest.NewRecorder()
	web(wk).NewHandler().ServeHTTP(w, req)
	_, list, ok := strings.Cut(w.Body.String(), `<datalist id="wiki-pages">`)
	list, _, _ = strings.Cut(list, "</datalist>")
	if w.Code != http.StatusOK || !ok {
		t.Fatalf("the note: %d, a list of pages %v: %.300s", w.Code, ok, w.Body.String())
	}
	return list
}

// A note's view asks no store again for the title of each page it offers:
// 200 pages in two spaces cost as many asks as 5, but for what telling
// whether alice may write each costs by itself (CanWrite, which looks each
// up as a guide's page may be one), taken off here. The slack is for what
// goes by the clock (the guides, read again after a second).
func TestNotePagesAskNoStorePerPageOnSQLiteToo(t *testing.T) {
	t.Parallel()
	asks := func(n int) int64 {
		pages := map[string]string{notePagesNote: "# Idea\n"}
		for i := range n {
			pages[fmt.Sprintf("%s/p%d", []string{"main", "dev"}[i%2], i)] = fmt.Sprintf("# P%d\n", i)
		}
		wk := wikitest.New(t, pages)
		wikitest.WithGroups(t, wk, nil, "alice:dev")
		if got := notePagesSaid(t, wk, false); strings.Count(got, "<option") < n || !strings.Contains(got, `value="dev/p1">P1<`) {
			t.Fatalf("the note offers not each of %d pages: %.300s", n, got)
		}
		wk.Settle()
		before := wk.Store.StoreAsks.Load()
		notePagesSaid(t, wk, false)
		viewed := wk.Store.StoreAsks.Load()
		for slug := range pages {
			if slug != notePagesNote && !wk.Access.CanWrite(access.AsUser("alice"), slug) {
				t.Fatalf("alice may not write %s", slug)
			}
		}
		return viewed - before - (wk.Store.StoreAsks.Load() - viewed)
	}
	if few, many := asks(5), asks(200); few == 0 || many-few >= 50 {
		t.Errorf("the stores were asked %d times for 5 pages, %d for 200; want about as often, and counted", few, many)
	}
}

// Who may find a page is asked after the listing: alice, taken out of dev
// while her note is drawn, is offered none of its pages; nor is she one of
// a space she was never in, ops.
func TestNotePagesLeaveOutASpaceLeftSinceTheirListingOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk, next := wikitest.AfterList(t, map[string]string{notePagesNote: "# Idea\n", "main/a": "# Alpha\n", "dev/b": "# Beta\n", "ops/c": "# Gamma\n"})
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob:dev,ops")
	if got := notePagesSaid(t, wk, false); !strings.Contains(got, `value="dev/b">Beta<`) || strings.Contains(got, "ops/c") {
		t.Fatalf("before: %q; want dev/b, not ops/c", got)
	}
	did := next(func() { wikitest.WithGroups(t, wk, nil, "alice", "bob:dev,ops") })
	if got := notePagesSaid(t, wk, false); !did() || strings.Contains(got, "dev/b") || strings.Contains(got, "ops/c") || !strings.Contains(got, `value="main/a">Alpha<`) {
		t.Errorf("alice taken out of dev (%v) once the pages were listed: %q; want main/a, neither dev/b nor ops/c", did(), got)
	}
}

// In sharing mode a choice's title is the one of now, as its noshare tag
// is: a save that takes the tag and the title away while the note is drawn
// offers the page by its new title.
func TestNotePagesInSharingModeTellNoTitleOfBeforeOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk, next := wikitest.AfterList(t, map[string]string{notePagesNote: "# Idea\n", "main/a": "# Alpha\n", "main/s": "---\ntags: [noshare]\n---\n# Telling\n"})
	wikitest.WithUsers(t, wk, "alice")
	if got := notePagesSaid(t, wk, false); !strings.Contains(got, `value="main/s">Telling<`) {
		t.Fatalf("before, not sharing: %q", got)
	}
	if got := notePagesSaid(t, wk, true); !strings.Contains(got, `value="main/a">Alpha<`) || strings.Contains(got, "main/s") {
		t.Fatalf("before, sharing: %q; want main/a without main/s", got)
	}
	text := "# Plain\n"
	did := next(func() { wikitest.LandTexts(t, wk, "alice", "Edit main/s", map[string]*string{"main/s.md": &text}) })
	if got := notePagesSaid(t, wk, true); !did() || !strings.Contains(got, `value="main/s">Plain<`) {
		t.Errorf("main/s saved for sharing (%v) once the pages were listed: %q; want it titled Plain", did(), got)
	}
}

// Choices that can't be listed are none, and the log says so; not where the
// request merely ended.
func TestNotePagesUnlistedAreLogged(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/a": "# Alpha\n"})
	wikitest.WithUsers(t, wk, "alice")
	const line = "a note's page choices couldn't be listed"
	choices := func(wk *wiki.Wiki, ctx context.Context) (got []wiki.PageRef, logged string) {
		logged = serverStateStderr(t, func() { got = web(wk).notePages(&shared.Req{User: access.AsUser("alice"), Ctx: ctx}) })
		return got, logged
	}
	ended, end := context.WithCancel(t.Context())
	end()
	late, endLate := context.WithDeadline(t.Context(), time.Unix(1, 0))
	defer endLate()
	for _, ctx := range []context.Context{ended, late} {
		if got, logged := choices(wk, ctx); len(got) != 0 || strings.Contains(logged, line) {
			t.Errorf("choices of a request that ended (%v): %v, logged %q; want none, and that not said", ctx.Err(), got, logged)
		}
	}
	wikitest.OnDiskOnly(t, "a table of the spaces' stores")
	untold := wikitest.New(t, nil)
	if err := untold.Store.TakeFolder(untold.Store.Cfg); err != nil { // its stores not scanned: no part can be told
		t.Fatal(err)
	}
	if got, logged := choices(untold, t.Context()); len(got) != 0 || !strings.Contains(logged, line) {
		t.Errorf("choices where the parts can't be told: %v, logged %q; want none, and that said", got, logged)
	}
}

// A space whose listing fails, on SQLite halfway, after dev/a, gives none
// of its pages among the choices; the other spaces' are all there.
func TestNotePagesPastASpaceUnlistedHalfwayOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{notePagesNote: "# Idea\n", "main/a": "# Alpha\n", "dev/a": "# Beta\n", "dev/b": "# Gamma\n", "zeta/z": "# Zed\n"})
	wikitest.WithGroups(t, wk, nil, "alice:dev,zeta")
	if got := notePagesSaid(t, wk, false); strings.Count(got, `value="dev/`) != 2 {
		t.Fatalf("before: %q; want dev's two pages", got)
	}
	wikitest.Unlisted(t, wk, "dev", "dev/b")
	if got := notePagesSaid(t, wk, false); strings.Contains(got, "dev/") || !strings.Contains(got, `value="main/a">Alpha<`) || !strings.Contains(got, `value="zeta/z">Zed<`) {
		t.Errorf("dev unlisted: %q; want main/a and zeta/z, none of dev", got)
	}
}
