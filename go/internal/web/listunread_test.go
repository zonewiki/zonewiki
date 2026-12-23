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
	if body := w.Body.String(); w.Code != 200 || strings.Count(body, linksUnreadLine) != 1 || strings.Contains(body, `class="bl-count"`) {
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

// A name with its space asks that space alone: while dev's lists can't be
// read bob is told so of a name in dev, and of one in main, zeta or a space
// that isn't there that there is none. To alice, who sees zeta and not dev,
// a name in dev answers as one in a space that isn't there, zeta's lists
// unread too.
func TestANameInAnotherSpaceIsNoneBesideUnreadListsOnSQLiteToo(t *testing.T) {
	wk, get := listUnreadWeb(t)
	none := func(user, name string) string {
		t.Helper()
		w := get(user, "/tasks?list="+name)
		if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "There is no list") {
			t.Errorf("%s, ?list=%s: %d %.300s", user, name, w.Code, w.Body)
		}
		return strings.ReplaceAll(w.Body.String(), name, "NAME")
	}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { wikitest.NewTask(ph, t, wk, "bob", "Sow", false, "list", "zeta/general") })
	wikitest.TasksUnread(t, wk, "dev", "lists.json")
	for _, name := range []string{"main/nosuch", "zeta/nosuch", "xyz/nosuch", "private/nosuch", "private/xyz/nosuch"} {
		none("bob", name)
	}
	brokenPastRefused(t, get("bob", "/tasks?list=dev/nosuch"))
	if unseen, nowhere := none("alice", "dev/general"), none("alice", "xyz/general"); unseen != nowhere {
		t.Error("dev, its lists unread, is told from no space")
	}
	wikitest.TasksUnread(t, wk, "zeta", "lists.json")
	brokenPastRefused(t, get("alice", "/tasks?list=zeta/nosuch"))
	brokenPastRefused(t, get("alice", "/tasks?list=nosuch"))
	if unseen, nowhere := none("alice", "dev/general"), none("alice", "xyz/general"); unseen != nowhere {
		t.Error("beside zeta's unread lists dev is told from no space")
	}
}
