package web

// A new page's editor whose page someone else made meanwhile: its save
// is a conflict, never a write over their page.

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"zonewiki/internal/pages"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// editNewStaleForm: the hidden field name's value in the editor's form
// body ("" where there is none).
func editNewStaleForm(body, name string) string {
	_, after, ok := strings.Cut(body, `name="`+name+`"`)
	if !ok {
		return ""
	}
	_, after, ok = strings.Cut(after, `value="`)
	if !ok {
		return ""
	}
	v, _, _ := strings.Cut(after, `"`)
	return v
}

// editNewStalePost: alice's form posted to h for the page fresh.
func editNewStalePost(form url.Values, h func(http.ResponseWriter, *http.Request), target string) *httptest.ResponseRecorder {
	r := withUser(httptest.NewRequest("POST", target, strings.NewReader(form.Encode())), "alice")
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetPathValue("slug", "main/fresh")
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

// editNewStaleWiki: a wiki with git and alice and bob, alice's editor
// opened on the page fresh while it isn't there (its form's fields), and
// bob's fresh made and committed since, with his text.
func editNewStaleWiki(t *testing.T) (*wiki.Wiki, *Server, url.Values, string) {
	t.Helper()
	wk := wikitest.New(t, nil)
	storetest.GitOn(t, wk.Store)
	wikitest.WithUsers(t, wk, "alice", "bob")
	sv := web(wk)
	r := withUser(httptest.NewRequest("GET", "/edit/main/fresh", nil), "alice")
	r.SetPathValue("slug", "main/fresh")
	w := httptest.NewRecorder()
	sv.editPage(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("the new page's editor: %d", w.Code)
	}
	body := w.Body.String()
	form := url.Values{"content": {"# Fresh\n\nAlice's words.\n"}, "file_hash": {editNewStaleForm(body, "file_hash")}}
	if v := editNewStaleForm(body, "new"); v != "" {
		form.Set("new", v)
	}
	bobs := "# Fresh\n\nBob's words.\n"
	wikitest.LandTexts(t, wk, "bob", "Add fresh", map[string]*string{"main/fresh.md": &bobs})
	return wk, sv, form, bobs
}

// The auto-save of a new page's editor, opened before bob made the page,
// is refused as a conflict (409 file_changed, the page's hash to merge
// from by hand), bob's text kept (before: written over it, as a save
// with no hash was taken for a page's first).
func TestANewPagesAutoSaveOntoAPageMadeSinceIsAConflict(t *testing.T) {
	t.Parallel()
	wk, sv, form, bobs := editNewStaleWiki(t)
	w := editNewStalePost(form, underPagesLock(sv, sv.apiSave), "/api/save/main/fresh")
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "file_changed") {
		t.Errorf("the save: %d %.300s", w.Code, w.Body.String())
	}
	if got, err := wk.Pages.PageText(nil, "main/fresh"); err != nil || got != bobs {
		t.Errorf("fresh after the save: %q, %v", got, err)
	}
}

// Done in a new page's editor, opened before bob made the page, goes to
// the conflict (?conflict=1), bob's text kept.
func TestANewPagesDoneOntoAPageMadeSinceIsAConflict(t *testing.T) {
	t.Parallel()
	wk, sv, form, bobs := editNewStaleWiki(t)
	w := editNewStalePost(form, underPagesLock(sv, sv.savePage), "/edit/main/fresh")
	if w.Code != http.StatusFound || !strings.Contains(w.Header().Get("Location"), "conflict=1") {
		t.Errorf("Done: %d %q", w.Code, w.Header().Get("Location"))
	}
	if got, err := wk.Pages.PageText(nil, "main/fresh"); err != nil || got != bobs {
		t.Errorf("fresh after Done: %q, %v", got, err)
	}
}

// Done's conflict in a new page's editor onto a page made since keeps
// alice's text as her left draft: the editor at ?conflict=1 offers it
// (the conflict banner's choices), as after a refused save on leaving
// (before: kept nowhere, the native form post's text lost).
func TestANewPagesDoneOntoAPageMadeSinceKeepsTheText(t *testing.T) {
	t.Parallel()
	wk, sv, form, _ := editNewStaleWiki(t)
	editNewStalePost(form, underPagesLock(sv, sv.savePage), "/edit/main/fresh")
	if d, ok := wk.Pages.DraftLeft("alice", "main/fresh"); !ok || d.Content != form.Get("content") {
		t.Errorf("alice's left draft after Done: %v %+v", ok, d)
	}
	r := withUser(httptest.NewRequest("GET", "/edit/main/fresh?conflict=1", nil), "alice")
	r.SetPathValue("slug", "main/fresh")
	w := httptest.NewRecorder()
	sv.editPage(w, r)
	if body := w.Body.String(); !strings.Contains(body, `id="left-draft"`) || !strings.Contains(body, "Alice&#39;s words.") {
		t.Errorf("the editor after Done's conflict offers no left draft: %d %.300s", w.Code, body)
	}
}

// A visitor's refused save on leaving keeps nothing, so a section that
// can't be placed is no error either (answers as before, not 500).
func TestAVisitorsUnplacedSectionLeftIsNoError(t *testing.T) {
	t.Parallel()
	_, sv, _, _ := editNewStaleWiki(t)
	r := withUser(httptest.NewRequest("POST", "/api/save/main/fresh", nil), store.Visitor)
	sv.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := sv.keepLeftDraft(ph, r, &pages.EditorSave{Slug: "main/fresh", Section: true, Text: "## S\n\nx\n"}); err != nil {
			t.Errorf("a visitor's section left: %v", err)
		}
	})
}
