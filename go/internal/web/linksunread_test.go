package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/render"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// linksUnreadLine: what a page's view and editor say in place of Backlinks
// and Related where the listing they go by failed, and above them where a
// page alone couldn't be read.
const linksUnreadLine = "The pages linked with this one couldn’t all be read just now, so some may be missing here."

// linksUnreadOdd: links a store can't look up or has under another name:
// too long for a file, a folder too long, in another case, a loop
// (wikitest.LinkLoops), a page's file as a folder, and the like into dev.
var linksUnreadOdd = func() string {
	long, out := strings.Repeat("x", 300), ""
	for _, to := range []string{long, long + "/a", "F/X", "loop", "loop/a", "p/sub", "f", "/main/" + long, "/main/loop", "/dev/" + long, "/dev/P", "/Dev/p", "/dev/loop", "/nospace/" + long} {
		out += "- [[" + to + "|odd]] [md](" + to + ")\n"
	}
	return out
}()

// linksUnreadWeb: brokenPastWeb with pages of zeta and main that link to
// each other, to pages of dev and to one that is nowhere.
func linksUnreadWeb(t *testing.T) (*wiki.Wiki, func(user, method, target string, form url.Values) *httptest.ResponseRecorder) {
	t.Helper()
	wk, do := brokenPastWeb(t)
	text := "# P\n\n[[f/x|inside]] [[nosuch|nowhere]] [[/dev/p|broken]] [[/dev/f/x|beside]]\n" + linksUnreadOdd
	back := "# X\n\n[[p]]\n"
	for _, space := range []string{"zeta", "main"} {
		wikitest.LandTexts(t, wk, "bob", "Link", map[string]*string{space + "/p.md": &text, space + "/f/x.md": &back})
	}
	wikitest.LinkLoops(t, wk, "zeta", "main")
	return wk, do
}

// linksUnreadPages: views and editors of pages outside dev.
var linksUnreadPages = []string{"/page/zeta/p", "/edit/zeta/p", "/page/main/p", "/edit/main/p", "/edit/zeta/p?section=0"}

// With a space he sees unreadable (its folder, a page's row) bob still opens
// his other pages, view and editor: without Backlinks and their chip, a line
// in their place, no page of the broken space called missing and one that
// is nowhere still so. Who doesn't see it gets the whole page as before,
// byte for byte.
func TestAPageOpensBesideASpaceThatCantBeReadOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk, do := linksUnreadWeb(t)
	ask := func(user, target string) string {
		w := do(user, "GET", target, nil)
		return http.StatusText(w.Code) + w.Header().Get("Location") + brokenPastAgo.ReplaceAllString(w.Body.String(), "ago")
	}
	outside, before := []string{"alice", "dana", ""}, map[string]string{}
	for _, target := range linksUnreadPages {
		for _, user := range outside {
			before[user+target] = ask(user, target)
		}
		if got := ask("bob", target); !strings.HasPrefix(got, "OK") || !strings.Contains(got, `class="bl-count"`) || strings.Contains(got, "links-unread") {
			t.Fatalf("bob's %s, dev whole: no backlinks, or the line: %.300s", target, got)
		}
	}
	wikitest.Unlisted(t, wk, "dev", "dev/p")
	for _, target := range linksUnreadPages {
		w, lines := do("bob", "GET", target, nil), 1
		got := w.Body.String()
		if strings.HasPrefix(target, "/page/") {
			lines = 2 // at the page's end, and the right column's copy
		}
		if w.Code != 200 || strings.Count(got, linksUnreadLine) != lines {
			t.Errorf("bob's %s: %d, %d lines, want %d: %.300s", target, w.Code, strings.Count(got, linksUnreadLine), lines, got)
		}
		for _, part := range []string{`class="bl-count"`, `>Backlinks<`, `>Related<`} {
			if strings.Contains(got, part) {
				t.Errorf("bob's %s: has %s", target, part)
			}
		}
		for _, user := range outside {
			if got := ask(user, target); got != before[user+target] {
				t.Errorf("%q, %s: changed: %.300s", user, target, got)
			}
		}
	}
	for _, target := range []string{"/page/zeta/p", "/page/main/p"} {
		page := ask("bob", target)
		for label, missing := range map[string]bool{"inside": false, "nowhere": true, "broken": false, "beside": false} {
			_, tag, _ := strings.Cut(page[:max(strings.Index(page, ">"+label+"</a>"), 0)], "<article")
			tag = tag[strings.LastIndex(tag, "<a ")+1:]
			if !strings.Contains(tag, "wikilink") || strings.Contains(tag, "wikilink-missing") != missing {
				t.Errorf("bob's %s: the link %s is %q; missing: want %v", target, label, tag, missing)
			}
		}
	}
}

// Related goes with Backlinks: a page that has some shows none while the
// pages it could be taken from aren't all listed, as the five nearest of
// a part of them would pass for the five nearest.
func TestRelatedIsLeftOutWhereThePagesCantAllBeListedOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk, do := brokenPastWeb(t)
	golf, car := "# Golf\n\nTermin beim Mechaniker, Bremsen quietschen, Werkstatt.\n", "# Car\n\nThe car needs a repair, the Bremsen, Werkstatt.\n"
	wikitest.LandTexts(t, wk, "bob", "Cars", map[string]*string{"zeta/golf.md": &golf, "zeta/car.md": &car})
	x := wikitest.SemanticIndex(t, wk)
	x.Sync()
	wk.Search.Semantic = x
	t.Cleanup(func() { wk.Search.Semantic = nil })
	const related = `/page/zeta/car"`
	if got := do("bob", "GET", "/page/zeta/golf", nil).Body.String(); !strings.Contains(got, ">Related<") || !strings.Contains(got, related) {
		t.Fatalf("dev whole: no Related: %s", got[max(0, len(got)-3000):])
	}
	outside := do("alice", "GET", "/page/zeta/golf", nil).Body.String()
	wikitest.Unlisted(t, wk, "dev", "dev/p")
	got := do("bob", "GET", "/page/zeta/golf", nil).Body.String()
	if strings.Contains(got, ">Related<") || !strings.Contains(got, linksUnreadLine) {
		t.Errorf("bob's page: Related %v, the line %v", strings.Contains(got, ">Related<"), strings.Contains(got, linksUnreadLine))
	}
	if now := do("alice", "GET", "/page/zeta/golf", nil).Body.String(); !strings.Contains(outside, ">Related<") || brokenPastAgo.ReplaceAllString(now, "ago") != brokenPastAgo.ReplaceAllString(outside, "ago") {
		t.Error("alice's page: no Related before, or changed")
	}
}

// The wiki's guide, which who isn't in the main space reads but finds in no
// list, shows them the pages of theirs that link to it, no other, and no
// Related.
func TestTheGuideSeenOutsideMainNamesNoPageOfIt(t *testing.T) {
	t.Parallel()
	const car = "Termin beim Mechaniker, Bremsen quietschen, Werkstatt.\n"
	wk := wikitest.New(t, map[string]string{"main/wiki-guide": "# Guide\n\n" + car, "main/a": "# Main close\n\n" + car,
		"main/b": "# Main links\n\n[[wiki-guide]]\n", "~/alice/home/c": "# Own close\n\n" + car, "~/alice/home/d": "# Own links\n\n[[/main/wiki-guide]]\n"})
	file := filepath.Join(store.StateDirIn(wk.Store.Cfg.Data), people.SpaceFilesDir, place.MainSpaceFile)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("members = bob:owns\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wikitest.WithUsers(t, wk, "alice", "bob")
	x := wikitest.SemanticIndex(t, wk)
	x.Sync()
	wk.Search.Semantic = x
	t.Cleanup(func() { wk.Search.Semantic = nil })
	for who, want := range map[string][]string{"alice": {"backlinks Own links"}, "bob": {"backlinks Main links", "related Main close"}} {
		f, _, err := web(wk).frameLinked(&shared.Req{User: access.AsUser(who)}, "main/wiki-guide", "", "# Guide\n",
			func([]wiki.TaskLink, []render.PageHeading) []string { return nil })
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, s := range f.LinkSections {
			for _, l := range s.Links {
				got = append(got, s.ID+" "+l.Title)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", who, got, want)
		}
	}
}

// linksUnreadOutside: what of dev's break could show to who doesn't see it,
// each door's whole answer by its name: pages with links no store can look
// up (linksUnreadOdd), their previews, the editor's preview, and doors asked
// for such a name itself; and bob's page over what gives him main and zeta
// alone (no session is narrowed, so drawn without a request).
func linksUnreadOutside(t *testing.T, wk *wiki.Wiki, do func(user, method, target string, form url.Values) *httptest.ResponseRecorder, users ...string) map[string]string {
	t.Helper()
	out, long := map[string]string{}, strings.Repeat("x", 300)
	text, err := wk.Pages.PageText(nil, "zeta/p")
	if err != nil {
		t.Fatal(err)
	}
	targets := append([]string{"/api/page-preview/zeta/p", "/api/page-preview/main/p", "/api/page-preview/zeta/p?card=1", "/api/page-preview/dev/p?card=1", "/history/zeta/p", "/search?q=two",
		"/page/zeta/" + long, "/edit/zeta/" + long, "/page/zeta/P", "/page/zeta/loop", "/edit/zeta/loop", "/page/main/" + long,
		"/page/dev/p", "/page/dev/" + long, "/page/Dev/p", "/edit/dev/p"}, linksUnreadPages...)
	for _, user := range users {
		for _, target := range targets {
			out[user+" "+target] = nameUnreadAnswer(do(user, "GET", target, nil))
		}
		w := previewUnread(t, wk, user, text)
		out[user+" /api/preview"] = nameUnreadAnswer(w)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "wikilink") {
			t.Fatalf("%q, the editor's preview: %d %.200s", user, w.Code, w.Body)
		}
	}
	narrowed := &shared.Req{User: access.AsUser("bob").WithSpaces([]string{"main", "zeta"})}
	for _, slug := range []string{"zeta/p", "main/p"} {
		out["bob narrowed "+slug] = web(wk).renderMd(narrowed, text, RenderOpts{Page: slug, Rel: slug + ".md"})
	}
	return out
}

// previewUnread: the editor's preview of text on zeta/p for user.
func previewUnread(t *testing.T, wk *wiki.Wiki, user, text string) *httptest.ResponseRecorder {
	t.Helper()
	var cookie *http.Cookie
	if user != "" {
		cookie = gateSession(t, wk, user)
	}
	return sessionDo(web(wk).NewHandler(), cookie, "POST", "/api/preview?page=zeta/p", "", strings.NewReader(text))
}

// linksUnreadSame: the answers now are those before.
func linksUnreadSame(t *testing.T, before, now map[string]string) {
	t.Helper()
	for door, was := range before {
		if got := now[door]; got != was {
			at := 0
			for at < min(len(got), len(was)) && got[at] == was[at] {
				at++
			}
			from := max(at-80, 0)
			t.Errorf("%.60s: changed: %.200q; was %.200q", door, got[min(from, len(got)):], was[min(from, len(was)):])
		}
	}
}

// Who doesn't see the broken space can't tell from any link or name, however
// odd, that a space is broken: every answer is byte for byte the same.
func TestNoOddLinkTellsAnOutsiderOfABrokenSpaceOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk, do := linksUnreadWeb(t)
	before := linksUnreadOutside(t, wk, do, "alice", "dana")
	wikitest.Unlisted(t, wk, "dev", "dev/p")
	linksUnreadSame(t, before, linksUnreadOutside(t, wk, do, "alice", "dana"))
}

// A closed space's store, and a removed user's, that can't be read tell
// nobody, those who were in it neither.
func TestAClosedSpacesAndARemovedUsersStoreUnreadTellNobodyOnSQLiteToo(t *testing.T) {
	t.Parallel()
	t.Run("closed", func(t *testing.T) {
		wk, do := linksUnreadWeb(t)
		gitDoorSpaceFile(t, wk, "dev", "members = bob:owns\nended = yes\n")
		do("bob", "GET", "/page/zeta/p", nil) // the file taken up
		if wk.Access.CanSee(access.AsUser("bob"), "dev/p") {
			t.Fatal("dev isn't closed")
		}
		before := linksUnreadOutside(t, wk, do, "alice", "bob", "dana")
		wikitest.Unlisted(t, wk, "dev", "dev/p")
		linksUnreadSame(t, before, linksUnreadOutside(t, wk, do, "alice", "bob", "dana"))
	})
	t.Run("removed", func(t *testing.T) {
		wk, do := linksUnreadWeb(t)
		home := strings.TrimSuffix(wk.Access.PrivateSpaceHome(access.AsUser("dana"), ""), "/index")
		text := "# Hers\n"
		wikitest.LandTexts(t, wk, "dana", "Hers", map[string]*string{home + "/p.md": &text})
		delete(wk.Store.Settings().Users, "dana")
		before := linksUnreadOutside(t, wk, do, "alice", "bob")
		wikitest.Unlisted(t, wk, home, home+"/p")
		linksUnreadSame(t, before, linksUnreadOutside(t, wk, do, "alice", "bob"))
	})
}

// A request that ended is no broken space: its frame is an error, not a page
// that says so.
func TestAFrameOfAnEndedRequestIsAnError(t *testing.T) {
	t.Parallel()
	wk, _ := brokenPastWeb(t)
	ctx, end := context.WithCancel(context.Background())
	end()
	rq := &shared.Req{User: access.AsUser("bob"), Ctx: ctx}
	none := func([]wiki.TaskLink, []render.PageHeading) []string { return nil }
	if f, _, err := web(wk).frameLinked(rq, "zeta/p", wk.Access.PagePathKey("zeta/p"), "# P\n", none); err == nil {
		t.Errorf("no error, LinksUnread %v", f.LinksUnread)
	}
}

// With dev's git objects gone alone its pages are still listed: bob's other
// pages are whole, as before.
func TestAPageBesideASpaceWithoutItsObjectsIsWhole(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "git's objects gone")
	wk, do := linksUnreadWeb(t)
	brokenPastBreak(t, wk)
	for _, target := range linksUnreadPages {
		if w := do("bob", "GET", target, nil); w.Code != 200 || !strings.Contains(w.Body.String(), `class="bl-count"`) || strings.Contains(w.Body.String(), linksUnreadLine) {
			t.Errorf("bob's %s: %d %.300s", target, w.Code, w.Body)
		}
	}
}

// A page whose name is kept and whose text can't be read (a row damaged;
// on git the folder shut, its name unjudged) is said so in words at every
// door that reads its text.
func TestAPagesTextUnreadIsSaidInWordsOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk, do := brokenPastWeb(t)
	wikitest.Unlisted(t, wk, "dev", "dev/p")
	for _, target := range []string{"/page/dev/p", "/api/page-preview/dev/p", "/api/page-preview/dev/p?card=1", "/history/dev/p", "/diff-uncommitted/dev/p"} {
		t.Run(target, func(t *testing.T) { brokenPastRefused(t, do("bob", "GET", target, nil)) })
	}
	// The editor's by an admin in main: who writes no guide of the page's is
	// told before that who may change it can't be told.
	wk, do = brokenPastWeb(t)
	wikitest.Unlisted(t, wk, "main", "main/p")
	t.Run("the editor", func(t *testing.T) { brokenPastRefused(t, do("dana", "GET", "/edit/main/p", nil)) })
}

// In sharing mode a page not for sharing stays hidden with its space shut,
// at every door as with it whole.
func TestAPageNotForSharingStaysHiddenWhereItCantBeRead(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a folder no one can read")
	wk, do := brokenPastWeb(t)
	wk.Store.Settings().NoshareFolder = []string{"dev/"}
	const user = "bob, sharing"
	asks := []struct{ method, target string }{{"GET", "/page/dev/p"}, {"GET", "/edit/dev/p"}, {"GET", "/api/page-preview/dev/p"},
		{"GET", "/api/page-preview/dev/p?card=1"},
		{"GET", "/history/dev/p"}, {"GET", "/diff-uncommitted/dev/p"}, {"POST", "/tell/dev/p"}}
	before := map[string]string{}
	for _, a := range asks {
		before[a.target] = nameUnreadAnswer(do(user, a.method, a.target, url.Values{}))
	}
	if !strings.Contains(before["/page/dev/p"], "Hidden page") {
		t.Fatalf("dev whole: %.300s", before["/page/dev/p"])
	}
	wikitest.Unlisted(t, wk, "dev", "dev/p")
	lists := regexp.MustCompile(`(role="none">)<p id="lists.unread" class="has-line">Some lists.*?</p>(<div class="nav-half" role="none">)<a href="/tasks" role="menuitem" data-place="all".*?</a>(</div>)`)
	for _, a := range asks {
		got := nameUnreadAnswer(do(user, a.method, a.target, url.Values{}))
		got = strings.Replace(got, `<p class="nav-unread">Some lists`, `<p class="nav-unread" hidden>Some lists`, 1) // dev's lists aren't read either, which the sidebar says
		got = lists.ReplaceAllString(got, "$1$2$3")                                                                  // and the strip's menu of them
		if got != before[a.target] {
			t.Errorf("%s: %.200s; want as before: %.200s", a.target, got, before[a.target])
		}
	}
}

// A visit of a home that can't be looked at says so in words, to who sees
// the space alone, and makes nothing.
func TestAVisitOfAHomeThatCantBeReadSaysSo(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a folder no one can read")
	wk, do := brokenPastWeb(t)
	if w := do("bob", "GET", "/private", nil); w.Code != http.StatusFound {
		t.Fatalf("/private: %d %.200s", w.Code, w.Body)
	}
	before := nameUnreadAnswer(do("alice", "GET", "/groups/dev", nil))
	wikitest.Unlisted(t, wk, "dev", "dev/index")
	brokenPastRefused(t, do("bob", "GET", "/groups/dev", nil))
	if got := nameUnreadAnswer(do("alice", "GET", "/groups/dev", nil)); got != before {
		t.Errorf("alice's /groups/dev: %.200s; want as before", got)
	}
	home := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(filepath.Dir(wk.Access.PrivateSpaceHome(access.AsUser("bob"), ""))))
	if err := os.Chmod(home, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(home, 0o755) })
	brokenPastRefused(t, do("bob", "GET", "/private", nil))
}

// A write that stopped before its first change says so, one saved in part
// or not committed that, any other failure a bare 500; an editor's save says
// nothing of one saved, which the editor takes for not saved.
func TestNothingChangedIsSaidOnlyWhereItIsTrue(t *testing.T) {
	t.Parallel()
	stopped, half := pagefiles.NothingWritten("a part couldn't be read", os.ErrPermission), pagefiles.WriteFailed("the home page is made", pagefiles.NothingWritten("x", os.ErrPermission))
	nothing, bare := wiki.MsgNothingChanged.With().String(), "Internal Server Error"
	said := func(answer func(w http.ResponseWriter, r *http.Request)) string {
		w := httptest.NewRecorder()
		answer(w, httptest.NewRequest("POST", "/x", nil))
		return strings.TrimSpace(w.Body.String())
	}
	uncommitted := pagefiles.NotCommitted(storage.ErrNotCommitted)
	failed := func(err error) func(w http.ResponseWriter, r *http.Request) {
		return func(w http.ResponseWriter, r *http.Request) { writeFailed(w, r, err) }
	}
	for name, c := range map[string]struct {
		answer func(w http.ResponseWriter, r *http.Request)
		want   string
	}{
		"import stopped":                      {func(w http.ResponseWriter, r *http.Request) { (&Server{}).importFailed(w, r, nil, stopped) }, nothing},
		"import, home made":                   {func(w http.ResponseWriter, r *http.Request) { (&Server{}).importFailed(w, r, nil, half) }, bare},
		"not committed":                       {failed(uncommitted), savedNotCommitted},
		"taken back in part":                  {failed(pagefiles.NotCommitted(storage.ErrTakeBack)), savedInPart},
		"put back in part":                    {failed(pagefiles.NotCommitted(errors.Join(storage.ErrTakeBack, storage.ErrPutBack))), putBackInPart},
		"put back whole":                      {failed(errors.Join(storage.ErrChanged, storage.ErrPutBack)), bare},
		"made in part":                        {failed(pagefiles.MadeInPart("the rest at the next start", uncommitted)), savedInPart},
		"another's draft not committed first": {failed(pagefiles.NotCommittedFirst("a draft", uncommitted)), nothing},
		"a list unread beside":                {failed(errors.Join(uncommitted, taskfiles.ErrCorrupt)), savedNotCommitted},
		"a list unread":                       {failed(taskfiles.ErrCorrupt), taskfiles.ErrCorrupt.Error()},
		"save stopped":                        {func(w http.ResponseWriter, r *http.Request) { saveFailed(w, r, stopped) }, nothing},
		"save failed":                         {func(w http.ResponseWriter, r *http.Request) { saveFailed(w, r, os.ErrPermission) }, bare},
		"save not committed":                  {func(w http.ResponseWriter, r *http.Request) { saveFailed(w, r, uncommitted) }, bare},
	} {
		if got := said(c.answer); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
