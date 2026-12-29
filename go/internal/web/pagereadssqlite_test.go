package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// pageReadsSQLiteUse: the test's wikis kept in the SQLite store until it
// ends, set in the build with the tag sqlitestore
// (pagereadssqlite_sqlite_test.go); nil: the tests on it are skipped.
var pageReadsSQLiteUse func(t *testing.T)

// pageReadsOnSQLite: wikitest.New on the SQLite store, which can keep a
// history and nothing more of git's, with alice and bob as its users;
// skipped in a build without the tag. Not parallel: the store a wiki is
// kept in is the process's (storetest.OpenerInUse()).
func pageReadsOnSQLite(t *testing.T, pages map[string]string) *wiki.Wiki {
	t.Helper()
	plaintest.Alone(t)
	if pageReadsSQLiteUse == nil {
		t.Skip("the SQLite store is in the build with the tag sqlitestore alone")
	}
	pageReadsSQLiteUse(t)
	wk := wikitest.New(t, pages)
	c := &wk.Store.Cfg.Caps
	c.History, c.Transfer, c.Upkeep = true, false, false
	wikitest.WithUsers(t, wk, "alice", "bob")
	return wk
}

// pageReadsGet: what alice is answered for target, handled by h with the
// route's slug.
func pageReadsGet(sv *Server, h func(http.ResponseWriter, *http.Request), target, slug string) *httptest.ResponseRecorder {
	r := withUser(httptest.NewRequest("GET", target, nil), "alice")
	r.SetPathValue("slug", slug)
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

// On a SQLite wiki an existing page opens in the editor with its text,
// not as a new page (whose save over it would be the page's text lost),
// nor refused as a bad name for having no file.
func TestOnSQLiteAPageOpensInTheEditorWithItsText(t *testing.T) {
	wk := pageReadsOnSQLite(t, map[string]string{"main/notes": "# Notes\n\nKept words.\n"})
	sv := web(wk)
	w := pageReadsGet(sv, sv.viewPage, "/page/main/notes", "main/notes")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Kept words.") {
		t.Errorf("view: %d %.300s", w.Code, w.Body.String())
	}
	w = pageReadsGet(sv, sv.editPage, "/edit/main/notes", "main/notes")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Kept words.") {
		t.Errorf("editor: %d %.300s", w.Code, w.Body.String())
	}
}

// pageReadsSQLiteHash: the file_hash the editor's form carries in body
// ("" where it carries none or an empty one: a new page's).
func pageReadsSQLiteHash(body string) string {
	_, after, ok := strings.Cut(body, `name="file_hash" id="section-file-hash" value="`)
	if !ok {
		return ""
	}
	hash, _, _ := strings.Cut(after, `"`)
	return hash
}

// Where the newest version's text can't be read, whether the page is as it
// was saved isn't known: its History and an older version's page say so and
// claim neither a current version, a change in no version nor how far back
// one is, and the older one can still be restored. The page of the version
// that can't be read is refused.
func TestOnSQLiteThePastOfAPageWhoseNewestVersionIsUnread(t *testing.T) {
	wk := pageReadsOnSQLite(t, nil)
	fault := new(storetest.Fault)
	storetest.WrapOpened(t, wk.Store, func(s storage.Store) storage.Store { return storetest.FaultStore{Store: s, Fault: fault} })
	one, two := "# P\n\none\n", "# P\n\ntwo\n"
	wikitest.LandTexts(t, wk, "alice", "Edit", map[string]*string{"main/p.md": &one})
	first := wikitest.HeadSHA(t, wk, "main")
	wikitest.LandTexts(t, wk, "alice", "Edit", map[string]*string{"main/p.md": &two})
	newest := wikitest.HeadSHA(t, wk, "main")
	unread := func(op, arg string) error {
		if op == "At" && arg == storetest.FaultAt(storage.Version(newest), "main/p.md") {
			return storetest.ErrFault
		}
		return nil
	}
	h := web(wk).NewHandler()
	ask := func(method, target string) *httptest.ResponseRecorder {
		return sessionDo(h, gateSession(t, wk, "alice"), method, target, "application/x-www-form-urlencoded", strings.NewReader(""))
	}
	const untold = "Whether the page as it is now is its newest version couldn't be read just now"
	restore := `action="/restore/main/p/` + first
	for _, c := range []struct {
		target          string
		always, healthy []string // on the page in any case; only where all is read
	}{
		{"/history/main/p", []string{"/revision/main/p/" + first}, []string{"hist-current", `hist-badge">Current`}},
		{"/revision/main/p/" + first, []string{restore, "The version of "}, []string{"1 version back", "Current →"}},
	} {
		for _, f := range []storetest.Fault{nil, unread} {
			*fault = f
			w := ask("GET", c.target)
			said := strings.ReplaceAll(w.Body.String(), "&#39;", "'")
			if w.Code != http.StatusOK || strings.Contains(said, untold) != (f != nil) {
				t.Errorf("%s, unread %v: %d %s", c.target, f != nil, w.Code, said)
			}
			for _, s := range c.always {
				if !strings.Contains(said, s) {
					t.Errorf("%s, unread %v: no %q", c.target, f != nil, s)
				}
			}
			for _, s := range append(c.healthy, "Not committed yet", "2 versions back") {
				if want := f == nil && slices.Contains(c.healthy, s); strings.Contains(said, s) != want {
					t.Errorf("%s, unread %v: %q said: %v", c.target, f != nil, s, !want)
				}
			}
		}
	}
	if w := ask("GET", "/revision/main/p/"+newest); w.Code != http.StatusInternalServerError {
		t.Errorf("the version unread: %d %.300s", w.Code, w.Body)
	}
	if w := ask("POST", "/restore/main/p/"+first); w.Code != http.StatusFound {
		t.Errorf("Restore of the older one: %d %.300s", w.Code, w.Body)
	}
	if text, err := wk.Pages.PageText(nil, "main/p"); err != nil || text != one {
		t.Errorf("restored: %q, %v; want %q", text, err, one)
	}
}

// On a SQLite wiki the editor of an existing page is never a new page's:
// it carries the text's hash (a save from it is checked against the page
// as it is then), not a new page's empty editor with no hash, whose save
// would write over the page's text.
func TestOnSQLiteTheEditorOfAPageIsNeverANewOnes(t *testing.T) {
	text := "# Notes\n\nKept words.\n"
	wk := pageReadsOnSQLite(t, map[string]string{"main/notes": text})
	sv := web(wk)
	w := pageReadsGet(sv, sv.editPage, "/edit/main/notes", "main/notes")
	if w.Code != http.StatusOK {
		t.Fatalf("editor: %d %.300s", w.Code, w.Body.String())
	}
	if got := pageReadsSQLiteHash(w.Body.String()); got != mdtext.ContentHash(text) {
		t.Errorf("the editor's hash %q, not its text's %q: opened as a new page", got, mdtext.ContentHash(text))
	}
	if strings.Contains(w.Body.String(), "<textarea") && !strings.Contains(w.Body.String(), "Kept words.") {
		t.Errorf("the editor without the page's text: %.300s", w.Body.String())
	}
}

// On a SQLite wiki a save from the editor over a page changed since it
// was opened (by hand) is refused as a conflict, the hand's text kept.
func TestOnSQLiteASaveOverAPageChangedSinceIsRefused(t *testing.T) {
	wk := pageReadsOnSQLite(t, map[string]string{"main/notes": "# Notes\n\nKept words.\n"})
	sv := web(wk)
	w := pageReadsGet(sv, sv.editPage, "/edit/main/notes", "main/notes")
	hash := pageReadsSQLiteHash(w.Body.String())
	bobs := "# Notes\n\nBob's words.\n"
	wikitest.ByHand(t, wk, "main/notes.md", &bobs)
	form := url.Values{"content": {"# Notes\n\nAlice's words.\n"}, "file_hash": {hash}}
	r := withUser(httptest.NewRequest("POST", "/api/save/main/notes", strings.NewReader(form.Encode())), "alice")
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetPathValue("slug", "main/notes")
	w = httptest.NewRecorder()
	underPagesLock(sv, sv.apiSave)(w, r)
	if w.Code != http.StatusConflict {
		t.Errorf("the save over the hand's change: %d %.300s", w.Code, w.Body.String())
	}
	if got, err := wk.Pages.PageText(nil, "main/notes"); err != nil || got != bobs {
		t.Errorf("notes after the save: %q, %v", got, err)
	}
}

// On a SQLite wiki, where no page has a file, a draft is kept by the
// page's name: offered on that page's editor to its own user, never on
// another page's, never to another user; none is kept under no name.
func TestOnSQLiteTheEditorOffersItsUsersDraftOfThatPage(t *testing.T) {
	wk := pageReadsOnSQLite(t, map[string]string{"main/notes": "# Notes\n\nKept words.\n", "main/other": "# Other\n"})
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.Pages.LeaveDraft(ph, "alice", "", "# Other\n\nDraft of no page.\n", ""); err == nil {
			t.Error("a draft of no page's name said kept")
		}
		if err := wk.Pages.LeaveDraft(ph, "alice", "main/notes", "# Notes\n\nAlice's draft.\n", "# Notes\n\nKept words.\n"); err != nil {
			t.Fatal(err)
		}
	})
	sv := web(wk)
	w := pageReadsGet(sv, sv.editPage, "/edit/main/notes", "main/notes")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Alice&#39;s draft.") {
		t.Errorf("alice's editor of notes: %d, offers her draft: %v", w.Code, strings.Contains(w.Body.String(), "Alice&#39;s draft."))
	}
	w = pageReadsGet(sv, sv.editPage, "/edit/main/other", "main/other")
	if strings.Contains(w.Body.String(), "Alice&#39;s draft.") || strings.Contains(w.Body.String(), "Draft of no page.") {
		t.Errorf("another page's editor offers a draft not its own: %.300s", w.Body.String())
	}
	r := withUser(httptest.NewRequest("GET", "/edit/main/notes", nil), "bob")
	r.SetPathValue("slug", "main/notes")
	w = httptest.NewRecorder()
	sv.editPage(w, r)
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "Alice&#39;s draft.") {
		t.Errorf("bob's editor of notes: %d, offers alice's draft: %v", w.Code, strings.Contains(w.Body.String(), "Alice&#39;s draft."))
	}
}

// A page's uncommitted change is asked of the store by the page's name
// (PageNamed's gate, PagePathKey's key), not refused on SQLite for having
// no file: a page there that the store keeps whole has none ("(no
// changes)"); another user's private page answers as one that isn't
// there, a 404 alike, on either store.
func TestOnBothStoresAPagesUncommittedDiffIsAskedOfTheStore(t *testing.T) {
	webRowsOnBoth(t, map[string]string{"main/notes": "# Notes\n\nKept words.\n", layouttest.Own("bob", "diary"): "# Diary\n\nBob's secret.\n"}, func(t *testing.T, wk *wiki.Wiki) {
		sv := web(wk)
		if w := pageReadsGet(sv, sv.diffUncommitted, "/diff-uncommitted/main/notes", "main/notes"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "(no changes)") {
			t.Errorf("notes: %d %.300s", w.Code, w.Body.String())
		}
		gone := pageReadsGet(sv, sv.diffUncommitted, "/diff-uncommitted/main/gone", "main/gone")
		bobs := pageReadsGet(sv, sv.diffUncommitted, "/diff-uncommitted/"+layouttest.Own("bob", "diary"), layouttest.Own("bob", "diary"))
		if gone.Code != http.StatusNotFound || bobs.Code != gone.Code || bobs.Body.String() != gone.Body.String() {
			t.Errorf("bob's diary to alice: %d %.300q; a page that isn't there: %d %.300q", bobs.Code, bobs.Body.String(), gone.Code, gone.Body.String())
		}
	})
}
