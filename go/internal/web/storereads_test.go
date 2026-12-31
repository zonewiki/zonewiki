package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"zonewiki/internal/access"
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
// its backlinks, related pages and a note's pages to link from) answers an
// error where they couldn't be listed, never a wiki without pages. A list
// opens then, and says it (TestAListOpensBesideASpaceThatCantBeListed…).
func TestAViewWhosePagesCantBeListedFails(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n", "main/b": "# B\n\n[[main/a]]\n"})
	wikitest.WithUsers(t, wk, "alice")
	sv := web(wk)
	for _, c := range []struct {
		url, slug string
		handle    func(http.ResponseWriter, *http.Request)
	}{
		{"/api/pages-list", "", sv.apiPagesList},
		{"/page/main/a", "main/a", sv.viewPage},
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
	wikitest.OnDiskOnly(t, "a folder in a page file's place")
	// The stores made first, so the folder in a home's place is in one.
	wk := wikitest.New(t, map[string]string{"~/alice/home/x": "# X\n", "team/x": "# X\n"})
	wikitest.WithGroups(t, wk, nil, "alice:team")
	sv := web(wk)
	home := sv.wk.Access.PrivateSpaceHome(access.AsUser("alice"), "")
	for _, slug := range []string{home, sv.wk.Access.GroupHomeSlug("team")} {
		if err := os.MkdirAll(filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(slug)+".md"), 0o777); err != nil {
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
// not as a page that isn't there, also where it can be by the time the
// dialog is back.
func TestAppendAsksOfAPageThatCantBeLookedAt(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a folder in a page file's place")
	const note = "~/alice/home/2026-01-02_10-00-00_idea"
	wk := wikitest.New(t, map[string]string{"~/alice/home/a": "# A\n", note: "# Idea\n"})
	wikitest.WithUsers(t, wk, "alice")
	if err := os.MkdirAll(filepath.Join(wk.Store.Cfg.Data, "main", "b.md"), 0o777); err != nil {
		t.Fatal(err)
	}
	sv := web(wk)
	if got := sv.appendAsk(access.AsUser("alice"), "main/notes/2026-01-01-x", "main/b", "", "").Refused; got != "That page couldn't be read just now" {
		t.Errorf("b: %q", got)
	}
	if got := sv.appendAsk(access.AsUser("alice"), "main/notes/2026-01-01-x", "main/c", "", "").Refused; got != "There is no page of that name" {
		t.Errorf("c: %q", got)
	}
	w := postForm(underPagesLock(sv, sv.appendPage), "alice", "/append/"+note, note, url.Values{"page": {"main/b"}, "heading": {"Idea"}})
	back, err := url.Parse(w.Header().Get("Location"))
	if err != nil || w.Code != http.StatusFound {
		t.Fatalf("the append: %d %q %s", w.Code, w.Header().Get("Location"), w.Body)
	}
	// Another page for main/b mended: one that can be read.
	if got := sv.appendAsk(access.AsUser("alice"), note, "~/alice/home/a", "Idea", back.Query().Get("refused")).Refused; got != "That page couldn't be read just now" {
		t.Errorf("back once it can be read (%s): %q", back, got)
	}
}

// storeReadsOnce: a context whose first look (Err) finds it going and
// every later one ended: the page's read, which looks once, succeeds, and
// the listing after it, which looks at each entry, fails as a whole.
type storeReadsOnce struct {
	context.Context
	looks atomic.Int32
}

func (c *storeReadsOnce) Err() error {
	if c.looks.Add(1) > 1 {
		return context.Canceled
	}
	return nil
}

// A page that reads but whose wiki can't be listed (its backlinks, a
// note's pages to link from, related pages) is an error, never a page
// nothing links to: the view's listing check on its own, the page read
// before it going well.
func TestAViewWhoseListingAloneFailsFails(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n", "main/b": "# B\n\n[[main/a]]\n"})
	wikitest.WithUsers(t, wk, "alice")
	sv := web(wk)
	ctx := &storeReadsOnce{Context: context.Background()}
	r := withUser(httptest.NewRequest("GET", "/page/main/a", nil).WithContext(ctx), "alice")
	r.SetPathValue("slug", "main/a")
	w := httptest.NewRecorder()
	sv.viewPage(w, r)
	if w.Code != http.StatusInternalServerError || ctx.looks.Load() < 2 {
		t.Errorf("/page/main/a, its listing failing alone: %d after %d looks, %.200s", w.Code, ctx.looks.Load(), w.Body.String())
	}
}

// A page to link a note from whose file can't be looked at (a folder in
// its place) is no page to link from: no link is offered on a guess.
func TestANoteIsLinkedFromNoPageThatCantBeLookedAt(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n"})
	wikitest.WithUsers(t, wk, "alice")
	if err := os.MkdirAll(filepath.Join(wk.Store.Cfg.Data, "main", "b.md"), 0o777); err != nil {
		t.Fatal(err)
	}
	sv, alice := web(wk), access.AsUser("alice")
	if got, ok := sv.linkFrom(alice, "note", "main/b"); ok || got != "" {
		t.Errorf("linkFrom(b): %q, %v", got, ok)
	}
	if got, ok := sv.linkFrom(alice, "note", "main/a"); !ok || got != "main/a" {
		t.Errorf("linkFrom(a): %q, %v", got, ok)
	}
}

// A file where the private folder would be is told to its owner as the
// refusal it is, not as a server error.
func TestPrivateHomePastAFileIsRefused(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a file in a folder's place")
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	dir := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(wk.Access.PrivateFolder(access.AsUser("alice"))))
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("raw"), 0o666); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	web(wk).privateRoute(w, withUser(httptest.NewRequest("GET", "/private", nil), "alice"))
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "a file is where a folder on its way would be") {
		t.Errorf("%d %q", w.Code, w.Body.String())
	}
	if b, err := os.ReadFile(dir); err != nil || string(b) != "raw" {
		t.Errorf("the file in the way: %q, %v; want it as it was", b, err)
	}
}

// A folder whose pages couldn't all be listed is no folder that isn't:
// its view is an error, not a 404. One in a place the asker doesn't see
// answers 404 still, as one that isn't, and so does every one in sharing
// mode, which would tell of a folder it hides.
func TestAFolderViewThatCantBeListedIsAnError(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a folder that can't be read")
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n", "~/alice/home/shut/x": "# X\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	shut := filepath.Join(wk.Store.Cfg.Data, "~", "alice", "home", "shut")
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o755) })
	sv := web(wk)
	for _, c := range []struct {
		user, folder string
		sharing      bool
		code         int
	}{
		{"alice", "~/alice/home/shut", false, http.StatusInternalServerError},
		{"alice", "~/alice/home/shut", true, http.StatusNotFound},
		{"alice", "~/alice/home/none", true, http.StatusNotFound},
		{"alice", "main/none", false, http.StatusNotFound},
		{"bob", "~/alice/home/shut", false, http.StatusNotFound},
		{"bob", "~/alice/home/none", false, http.StatusNotFound},
	} {
		r := withUser(httptest.NewRequest("GET", "/folder/"+c.folder, nil), c.user)
		r.SetPathValue("path", c.folder)
		if c.sharing {
			r.AddCookie(&http.Cookie{Name: sharingCookie, Value: "1"})
		}
		w := httptest.NewRecorder()
		sv.folderPage(w, r)
		if w.Code != c.code || strings.Contains(w.Body.String(), "shut") {
			t.Errorf("%s, %s, sharing %v: %d %.200s; want %d", c.user, c.folder, c.sharing, w.Code, w.Body.String(), c.code)
		}
		if c.code == http.StatusNotFound && !strings.Contains(w.Body.String(), noSuchPageSaid) {
			t.Errorf("%s, %s, sharing %v: %.200q; want the words for a folder that never was", c.user, c.folder, c.sharing, w.Body.String())
		}
	}
}
