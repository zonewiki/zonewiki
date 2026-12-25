package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// The web's reads of a page's being there and its text, on the SQLite
// store, whose pages are no files (storage plan B6.8c1b1): each answers as
// the store has the page, not as a page gone for having no file.

// webRowsNotes: the page notes, its title not its name's.
const webRowsNotes = "# Kept Title\n\nKept words.\n\n- [ ] a box\n"

// webRowsSha: the newest version of the page slug's history as alice
// sees it.
func webRowsSha(t *testing.T, sv *Server, slug string) string {
	t.Helper()
	rq := sv.newReq(withUser(httptest.NewRequest("GET", "/history/"+slug, nil), "alice"))
	entries, err := sv.wk.Pages.PageLog(rq.User, false, sv.wk.Access.PagePathKey(slug))
	if err != nil || len(entries) == 0 {
		t.Fatalf("the history of %s: %v, %v", slug, entries, err)
	}
	return string(entries[0].Sha.ID)
}

// webRowsOnBoth: check run on the wiki of pages on git and on the SQLite
// store (pageReadsOnSQLite: skipped without the tag), each with a
// history of its pages and alice and bob its users: git's answers as they were, SQLite's the same.
func webRowsOnBoth(t *testing.T, pages map[string]string, check func(t *testing.T, wk *wiki.Wiki)) {
	t.Run("git", func(t *testing.T) {
		wk := wikitest.New(t, pages)
		wikitest.WithUsers(t, wk, "alice", "bob")
		storetest.GitOn(t, wk.Store) // the pages its first version
		check(t, wk)
	})
	t.Run("sqlite", func(t *testing.T) { check(t, pageReadsOnSQLite(t, pages)) })
}

// webRowsPost: what alice is answered for a form posted to target,
// handled by h with the route's slug.
func webRowsPost(sv *Server, h func(http.ResponseWriter, *http.Request), target, slug string, form url.Values) *httptest.ResponseRecorder {
	r := withUser(httptest.NewRequest("POST", target, strings.NewReader(form.Encode())), "alice")
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetPathValue("slug", slug)
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

// A page's history, a version of it and its changes show the page as
// there, with its title and its current version marked, not as a page
// deleted (under Deleted Pages, restored as one gone).
func TestOnBothStoresAPagesHistoryShowsItThere(t *testing.T) {
	webRowsOnBoth(t, map[string]string{"main/notes": webRowsNotes}, func(t *testing.T, wk *wiki.Wiki) {
		sv := web(wk)
		w := pageReadsGet(sv, sv.historyView, "/history/main/notes", "main/notes")
		if b := w.Body.String(); w.Code != http.StatusOK || !strings.Contains(b, "Kept Title") || !strings.Contains(b, "hist-badge") || strings.Contains(b, "Deleted Pages") {
			t.Errorf("history: %d %.400s", w.Code, b)
		}
		sha := webRowsSha(t, sv, "main/notes")
		for name, h := range map[string]func(http.ResponseWriter, *http.Request){"revision": sv.revisionView, "diff": sv.diffView} {
			r := withUser(httptest.NewRequest("GET", "/"+name+"/main/notes/"+sha, nil), "alice")
			r.SetPathValue("rest", "main/notes/"+sha)
			w := httptest.NewRecorder()
			h(w, r)
			if b := w.Body.String(); w.Code != http.StatusOK || strings.Contains(b, "Deleted Pages") || strings.Contains(b, "restore-deleted") {
				t.Errorf("%s: %d %.400s", name, w.Code, b)
			}
		}
	})
}

// A box ticked on a page there is not refused as on a page not there:
// a tick that names no box is a bad request; one on a page not there is
// not found. (Its write goes through the landing, which a store that
// keeps no file takes with storage plan B6.8b1.)
func TestOnBothStoresATickIsOnAPageThere(t *testing.T) {
	webRowsOnBoth(t, map[string]string{"main/notes": webRowsNotes}, func(t *testing.T, wk *wiki.Wiki) {
		sv := web(wk)
		if w := webRowsPost(sv, underPagesLock(sv, sv.apiToggleCheckbox), "/api/toggle-checkbox/main/notes", "main/notes", url.Values{"idx": {"-1"}}); w.Code != http.StatusBadRequest {
			t.Errorf("tick of no box: %d %.300s", w.Code, w.Body.String())
		}
		if w := webRowsPost(sv, underPagesLock(sv, sv.apiToggleCheckbox), "/api/toggle-checkbox/main/gone", "main/gone", url.Values{"idx": {"0"}}); w.Code != http.StatusNotFound {
			t.Errorf("tick on a page not there: %d %.300s", w.Code, w.Body.String())
		}
	})
}

// A box ticked on a page there is written, on either store: the page
// then holds it ticked (on SQLite once a 500, its write's landing given
// no path).
func TestOnBothStoresATickIsWritten(t *testing.T) {
	webRowsOnBoth(t, map[string]string{"main/notes": webRowsNotes}, func(t *testing.T, wk *wiki.Wiki) {
		sv := web(wk)
		if w := webRowsPost(sv, underPagesLock(sv, sv.apiToggleCheckbox), "/api/toggle-checkbox/main/notes", "main/notes", url.Values{"idx": {"0"}}); w.Code != http.StatusOK {
			t.Errorf("the tick: %d %.300s", w.Code, w.Body.String())
		}
		if text, err := wk.Pages.PageText(nil, "main/notes"); err != nil || !strings.Contains(text, "- [x] a box") {
			t.Errorf("notes after the tick: %q, %v", text, err)
		}
	})
}

// A page told of is there: told, not answered as a page not found.
func TestOnBothStoresAPageIsToldOf(t *testing.T) {
	webRowsOnBoth(t, map[string]string{"main/notes": webRowsNotes}, func(t *testing.T, wk *wiki.Wiki) {
		sv := web(wk)
		w := webRowsPost(sv, sv.tellRoute, "/tell/main/notes", "main/notes", url.Values{"user": {"bob"}})
		if w.Code != http.StatusSeeOther {
			t.Errorf("tell: %d %.300s", w.Code, w.Body.String())
		}
	})
}

// A page's view lists the pages it links to, its paste hint names a page
// with its title, and when it last changed is said.
func TestOnBothStoresAPagesViewHasItsLinksAndChange(t *testing.T) {
	webRowsOnBoth(t, map[string]string{"main/notes": webRowsNotes + "\n[[other]]\n", "main/other": "# Other Title\n"}, func(t *testing.T, wk *wiki.Wiki) {
		sv := web(wk)
		rq := sv.newReq(withUser(httptest.NewRequest("GET", "/page/main/notes", nil), "alice"))
		if got := sv.outlinks(rq, "main/notes", ""); len(got) != 1 || got[0].Title != "Other Title" {
			t.Errorf("links to: %+v", got)
		}
		if got := sv.pasteHint(rq, "main/other", false); got == nil || !strings.Contains(got.Link, "Other Title") {
			t.Errorf("paste hint: %+v", got)
		}
		if changed, _, _ := sv.lastChanged("main/notes", sv.wk.Access.PagePathKey("main/notes"), "Kept Title"); changed == nil {
			t.Errorf("no last change said")
		}
	})
}

// Example pages there already are not offered again, and Add example
// pages opens them as they are.
func TestOnBothStoresExamplePagesThereAreNotAddedAgain(t *testing.T) {
	webRowsOnBoth(t, map[string]string{"main/index": "# Home\n", "main/tour/index": "# Tour\n\nMine now.\n"}, func(t *testing.T, wk *wiki.Wiki) {
		sv := web(wk)
		rq := sv.newReq(withUser(httptest.NewRequest("GET", "/page/main/index", nil), "alice"))
		if v := sv.gettingStarted(rq, "main/index", "# Home\n"); v == nil || v.Examples {
			t.Errorf("getting started: %+v", v)
		}
		w := webRowsPost(sv, underPagesLock(sv, sv.examplePagesRoute), "/examples", "", url.Values{})
		if got, err := wk.Pages.PageText(nil, wk.ExamplesIndex()); w.Code != http.StatusSeeOther || err != nil || !strings.Contains(got, "Mine now.") {
			t.Errorf("add examples: %d %.300s; the index %q, %v", w.Code, w.Body.String(), got, err)
		}
	})
}

// A user with private pages is listed with them, and the page after their
// removal says those stay (TestAdminRemovalSaysWhatStays posts one).
func TestOnBothStoresAUsersPrivatePagesAreSeen(t *testing.T) {
	webRowsOnBoth(t, map[string]string{layouttest.Own("bob", "diary"): "# Diary\n"}, func(t *testing.T, wk *wiki.Wiki) {
		wk.Store.Settings().Users["alice"].Role = people.RoleAdmin
		sv := web(wk)
		v := sv.usersData(withUser(httptest.NewRequest("GET", "/admin/users", nil), "alice"))
		for _, u := range v.Users {
			if u.Private != (u.Name == "bob") {
				t.Errorf("%s listed with private pages %v", u.Name, u.Private)
			}
		}
		delete(wk.Store.Settings().Users, "bob") // removed
		r := withUser(httptest.NewRequest("GET", "/admin/users?done=remove-kept&user=bob", nil), "alice")
		w := httptest.NewRecorder()
		sv.usersPage(w, r)
		if b := w.Body.String(); !strings.Contains(b, "Their private pages and tasks stay") {
			_, done, _ := strings.Cut(b, "users-done")
			t.Errorf("removed: %d %.300s", w.Code, done)
		}
	})
}
