package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// listUnreadWeb: brokenPastWeb with a list team of the main space's, which
// a page of zeta embeds.
func listUnreadWeb(t *testing.T) (*wiki.Wiki, func(user, target string) *httptest.ResponseRecorder) {
	t.Helper()
	wk, do := brokenPastWeb(t)
	text := "# Q\n\n[[tasks: list=main/team]]\n"
	wikitest.LandTexts(t, wk, "bob", "Embed", map[string]*string{"zeta/q.md": &text})
	if w := do("bob", "POST", "/tasks/new-list", url.Values{"name": {"team"}}); w.Code != http.StatusFound {
		t.Fatalf("new-list: %d %s", w.Code, w.Body)
	}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { wikitest.NewTask(ph, t, wk, "bob", "Ship", false, "list", "dev/general") })
	return wk, func(user, target string) *httptest.ResponseRecorder { return do(user, "GET", target, nil) }
}

// Beside a space whose pages can't be listed a list opens, a line in the
// place of its Backlinks for who sees that space; a name no list has is a
// 404 for everyone.
func TestAListOpensBesideASpaceThatCantBeListedOnSQLiteToo(t *testing.T) {
	wk, get := listUnreadWeb(t)
	if w := get("bob", "/tasks?list=team"); w.Code != 200 || !strings.Contains(w.Body.String(), `class="bl-count"`) || strings.Contains(w.Body.String(), linksUnreadLine) {
		t.Fatalf("all whole: %d %.300s", w.Code, w.Body)
	}
	for _, name := range []string{"nosuch", "dev/nosuch", "%00", "../x", strings.Repeat("a", 300)} {
		if w := get("bob", "/tasks?list="+name); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "There is no list") {
			t.Errorf("?list=%.20s: %d", name, w.Code)
		}
	}
	wikitest.Unlisted(t, wk, "dev", "dev/p")
	w := get("bob", "/tasks?list=team")
	if body := w.Body.String(); w.Code != 200 || strings.Count(body, linksUnreadLine) != 2 || strings.Contains(body, `class="bl-count"`) {
		t.Errorf("bob's list beside dev: %d, %d lines: %.300s", w.Code, strings.Count(body, linksUnreadLine), body)
	}
	if w := get("alice", "/tasks?list=team"); w.Code != 200 || !strings.Contains(w.Body.String(), `class="bl-count"`) || strings.Contains(w.Body.String(), linksUnreadLine) {
		t.Errorf("alice, who doesn't see dev: %d", w.Code)
	}
}

// While dev's lists can't be read a name no list has may be one of its: bob
// is told that a part couldn't be read, not that there is none, and alice,
// who doesn't see dev, that there is none.
func TestAListThatCantBeReadIsNotSaidToBeNoneOnSQLiteToo(t *testing.T) {
	wk, get := listUnreadWeb(t)
	if w := get("bob", "/tasks?list=dev/general"); w.Code != 200 {
		t.Fatalf("dev whole: %d", w.Code)
	}
	wikitest.TasksUnread(t, wk, "dev", "lists.json")
	brokenPastRefused(t, get("bob", "/tasks?list=dev/general"))
	brokenPastRefused(t, get("bob", "/tasks?list=nosuch"))
	if w := get("bob", "/tasks?list=team"); w.Code != 200 {
		t.Errorf("bob's list beside dev: %d", w.Code)
	}
	if w := get("alice", "/tasks?list=dev/general"); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "There is no list") {
		t.Errorf("alice: %d %.300s", w.Code, w.Body)
	}
}
