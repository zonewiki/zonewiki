package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// nameUnreadAsks: the doors that name a page (%s) and those that change
// one, each with what it posts.
var nameUnreadAsks = []struct {
	method, target string
	form           url.Values
}{
	{"GET", "/page/%s", nil},
	{"GET", "/api/page-preview/%s", nil},
	{"GET", "/api/page-preview/%s?card=1", nil},
	{"GET", "/edit/%s", nil},
	{"GET", "/history/%s", nil},
	{"GET", "/revision/%s/0123456789abcdef0123456789abcdef01234567", nil},
	{"GET", "/diff/%s/0123456789abcdef0123456789abcdef01234567", nil},
	{"GET", "/diff-uncommitted/%s", nil},
	{"POST", "/edit/%s", url.Values{"content": {"# Typed\n"}}},
	{"POST", "/api/save/%s", url.Values{"content": {"# Typed\n"}}},
	{"POST", "/api/page-hash/%s", nil},
	{"POST", "/api/toggle-checkbox/%s", url.Values{"key": {"0"}, "on": {"true"}}},
	{"POST", "/restore/%s/0123456789abcdef0123456789abcdef01234567", nil},
	{"POST", "/delete/%s", nil},
	{"POST", "/rename/%s", url.Values{"new_name": {"dev/other"}}},
	{"POST", "/tell/%s", url.Values{"user": {"dana"}}},
}

// nameUnreadAnswer: all of an answer that its asker can tell.
func nameUnreadAnswer(w *httptest.ResponseRecorder) string {
	return http.StatusText(w.Code) + " " + w.Header().Get("Location") + " " + w.Header().Get("Content-Type") + " " + brokenPastAgo.ReplaceAllString(w.Body.String(), "ago")
}

// With dev's folder shut every door that names a page there tells bob, who
// sees dev, that it couldn't be read (a change: that nothing was changed),
// for a page that is there and for one that isn't; alice, an admin outside
// dev and a visitor get what they got with dev whole, byte for byte, which
// is what a space that isn't there gives.
func TestAPageThatCantBeReadIsSaidToWhoSeesItsSpace(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a folder no one can read")
	wk, do := brokenPastWeb(t)
	ask := func(user string, i int, slug string) *httptest.ResponseRecorder {
		a := nameUnreadAsks[i]
		return do(user, a.method, strings.Replace(a.target, "%s", slug, 1), a.form)
	}
	outside, before := []string{"alice", "dana", ""}, map[string]string{}
	for i, a := range nameUnreadAsks {
		for _, user := range outside {
			for _, slug := range []string{"dev/p", "dev/nosuch"} {
				before[user+a.method+a.target+slug] = nameUnreadAnswer(ask(user, i, slug))
			}
			none, whole := nameUnreadAnswer(ask(user, i, "nosuch/p")), before[user+a.method+a.target+"dev/p"]
			if strings.NewReplacer("nosuch/", "dev/", "nosuch%2F", "dev%2F").Replace(none) != whole {
				t.Errorf("%q, %s %s, dev whole: %.200s; want as of no space: %.200s", user, a.method, a.target, whole, none)
			}
		}
	}
	dir := filepath.Join(wk.Store.Cfg.Data, "dev")
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	for i, a := range nameUnreadAsks {
		want := wiki.MsgPartUnread.With().String()
		if a.method == "POST" {
			want = wiki.MsgNothingChanged.With().String()
		}
		for _, slug := range []string{"dev/p", "dev/nosuch"} {
			if w := ask("bob", i, slug); w.Code != 500 || strings.TrimSpace(w.Body.String()) != want {
				t.Errorf("bob, %s %s of %s: %d %.200s; want 500 %q", a.method, a.target, slug, w.Code, w.Body, want)
			}
			for _, user := range outside {
				if got := nameUnreadAnswer(ask(user, i, slug)); got != before[user+a.method+a.target+slug] {
					t.Errorf("%q, %s %s of %s: %.300s\nwant as before: %.300s", user, a.method, a.target, slug, got, before[user+a.method+a.target+slug])
				}
			}
		}
	}
}

// With dev's folder shut, or a page's row damaged, bob's view of the page is
// a failure in either store, never a wrong name or a page not there, and
// his save of it is refused.
func TestAPageUnreadIsNeverMissingOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk, do := brokenPastWeb(t)
	wikitest.Unlisted(t, wk, "dev", "dev/p")
	for _, target := range []string{"/page/dev/p", "/api/page-preview/dev/p"} {
		if w := do("bob", "GET", target, nil); w.Code != 500 {
			t.Errorf("%s: %d %.200s; want 500", target, w.Code, w.Body)
		}
		if w := do("alice", "GET", target, nil); w.Code != 404 {
			t.Errorf("alice, %s: %d; want 404", target, w.Code)
		}
	}
	if w := do("bob", "POST", "/api/save/dev/p", url.Values{"content": {"# Typed\n"}}); w.Code < 400 || w.Code == 404 || w.Code == 400 {
		t.Errorf("bob's save: %d %.200s", w.Code, w.Body)
	}
}

// With dev's git objects gone its pages are still files: bob's view and
// preview say nothing of a wrong name or a page not there.
func TestAPageOfASpaceWithoutItsObjectsIsNotMissing(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "git's objects gone")
	wk, do := brokenPastWeb(t)
	brokenPastBreak(t, wk)
	if w := do("bob", "GET", "/page/dev/p", nil); w.Code == 400 || w.Code == 404 {
		t.Errorf("bob's page: %d %.200s", w.Code, w.Body)
	}
	if w := do("bob", "GET", "/api/page-preview/dev/p", nil); w.Code != 200 {
		t.Errorf("bob's preview: %d %.200s", w.Code, w.Body)
	}
}

// Where a link is on the way in a space that can be read, the name is a bad
// one, as before, to the view and to a save.
func TestALinkOnAPagesWayIsStillABadName(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a link")
	wk, do := brokenPastWeb(t)
	if err := os.Symlink(t.TempDir(), filepath.Join(wk.Store.Cfg.Data, "dev", "link")); err != nil {
		t.Fatal(err)
	}
	if w := do("bob", "GET", "/page/dev/link/x", nil); w.Code != 400 {
		t.Errorf("the view: %d %.200s; want 400", w.Code, w.Body)
	}
	if w := do("bob", "POST", "/edit/dev/link/x", url.Values{"content": {"x"}}); w.Code != 400 {
		t.Errorf("a save: %d %.200s; want 400", w.Code, w.Body)
	}
	if w := do("bob", "GET", "/api/page-preview/dev/link/x", nil); w.Code != 404 {
		t.Errorf("the preview: %d; want 404", w.Code)
	}
}
