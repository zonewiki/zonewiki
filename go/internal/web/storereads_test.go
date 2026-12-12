package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// storeReadsEnded: r as alice asks it, its context ended before it is
// served: every read of the store for it fails, none as "not there".
func storeReadsEnded(r *http.Request) *http.Request {
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	return withUser(r.WithContext(ended), "alice")
}

// What lists the pages for a request (the page list, a page's view with
// its backlinks, related pages and a note's pages to link from, a list's
// Backlinks) answers an error where they couldn't be listed, never a wiki
// without pages.
func TestAViewWhosePagesCantBeListedFails(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"a": "# A\n", "b": "# B\n\n[[a]]\n"})
	wikitest.WithUsers(t, wk, "alice")
	sv := web(wk)
	for _, c := range []struct {
		url, slug string
		handle    func(http.ResponseWriter, *http.Request)
	}{
		{"/api/pages-list", "", sv.apiPagesList},
		{"/page/a", "a", sv.viewPage},
		{"/tasks?list=groceries", "", sv.tasksPage},
	} {
		r := storeReadsEnded(httptest.NewRequest("GET", c.url, nil))
		if c.slug != "" {
			r.SetPathValue("slug", c.slug)
		}
		w := httptest.NewRecorder()
		c.handle(w, r)
		if w.Code != http.StatusInternalServerError {
			t.Errorf("%s: %d %.200s", c.url, w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	sv.apiPagesList(w, withUser(httptest.NewRequest("GET", "/api/pages-list", nil), "alice"))
	if w.Code != http.StatusOK {
		t.Errorf("the page list: %d", w.Code)
	}
}

// A private or a space's home that can't be looked at (a folder in its
// file's place) is an error: neither opened as if it were there nor made
// anew over what is there.
func TestAHomeThatCantBeLookedAtIsAnError(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:team")
	sv := web(wk)
	home := sv.wk.PrivateSpaceHome(wiki.AsUser("alice"), "")
	for _, slug := range []string{home, wiki.GroupHomeSlug("team")} {
		if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, filepath.FromSlash(slug)+".md"), 0o777); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		url    string
		handle func(http.ResponseWriter, *http.Request)
	}{{"/private", sv.privateRoute}, {"/groups/team", sv.groupRoute}} {
		r := withUser(httptest.NewRequest("GET", c.url, nil), "alice")
		r.SetPathValue("group", "team")
		w := httptest.NewRecorder()
		c.handle(w, r)
		if w.Code != http.StatusInternalServerError {
			t.Errorf("%s: %d %s", c.url, w.Code, w.Header().Get("Location"))
		}
	}
}

// Append to page refuses a page that can't be looked at, saying so, and
// not as a page that isn't there.
func TestAppendAsksOfAPageThatCantBeLookedAt(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"a": "# A\n"})
	wikitest.WithUsers(t, wk, "alice")
	if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, "b.md"), 0o777); err != nil {
		t.Fatal(err)
	}
	sv := web(wk)
	if got := sv.appendAsk(wiki.AsUser("alice"), "notes/2026-01-01-x", "b", ""); got != "That page couldn't be read just now" {
		t.Errorf("b: %q", got)
	}
	if got := sv.appendAsk(wiki.AsUser("alice"), "notes/2026-01-01-x", "c", ""); got != "There is no page of that name" {
		t.Errorf("c: %q", got)
	}
}
