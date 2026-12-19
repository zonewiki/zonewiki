package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// saveChangedWiki: a wiki with git, users alice and bob, the page p
// committed with a checkbox, and bob's auto-saved draft of it; the page
// is then edited by hand while bob's draft is committed first (its
// commit step: after the save's read, before its write).
func saveChangedWiki(t *testing.T) (*wiki.Wiki, string) {
	t.Helper()
	wk := wikitest.New(t, nil)
	wk.Store.Cfg.Caps.History = true
	if err := wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	wikitest.WithUsers(t, wk, "alice", "bob")
	path := filepath.Join(wk.Store.Cfg.Data, "p.md")
	p := "# P\n\n- [ ] one\n"
	wikitest.LandTexts(t, wk, "", "Add p", map[string]*string{"p.md": &p})
	if w := saveChangedPost(wk, "bob", "/api/save/p", url.Values{"content": {"# P\n\n- [ ] one\n\nbob's line\n"}}, underPagesLock(web(wk), web(wk).apiSave)); w.Code != 200 {
		t.Fatalf("bob's auto-save: %d %s", w.Code, w.Body)
	}
	wikitest.AtCommitOf(wk, "bob", func() {
		suiteByHand(t, wk, path, "# P\n\n- [ ] one\n\nbob's line\n\nby hand\n")
	})
	return wk, path
}

// saveChangedPost: user's form posted to the handler h.
func saveChangedPost(wk *wiki.Wiki, user, target string, form url.Values, h func(w http.ResponseWriter, r *http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", target, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetPathValue("slug", "p")
	w := httptest.NewRecorder()
	h(w, withAsker(r, access.AsUser(user), ""))
	return w
}

// A save whose page is edited by hand between its read and its write
// (here: while another's draft is committed first, before a save that
// names no hash) writes nothing and answers as for a page changed since
// the editor loaded it: Done goes to the conflict, an auto-save and Keep
// mine answer 409 file_changed (before B6.1b1 each wrote over the hand
// edit). A tick joins the draft (Pages.TickRead), so nothing is committed
// between its read and its write; its write rests on the same stamp
// (TestATickOverAHandEditMadeMeanwhileIsPageChanged).
func TestASaveOverAHandEditMadeMeanwhileIsAConflict(t *testing.T) {
	t.Parallel()
	hand := "# P\n\n- [ ] one\n\nbob's line\n\nby hand\n"
	for name, c := range map[string]struct {
		target string
		form   url.Values
		h      func(sv *Server) func(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request)
		code   int
		answer string
	}{
		"Done":      {"/edit/p", url.Values{"content": {"# P\n\nalice's\n"}}, func(sv *Server) func(shared.PagesHeld, http.ResponseWriter, *http.Request) { return sv.savePage }, 302, "?conflict=1"},
		"auto-save": {"/api/save/p", url.Values{"content": {"# P\n\nalice's\n"}}, func(sv *Server) func(shared.PagesHeld, http.ResponseWriter, *http.Request) { return sv.apiSave }, 409, "file_changed"},
		"Keep mine": {"/api/save/p", url.Values{"content": {"# P\n\nalice's\n"}, "overwrite": {"1"}}, func(sv *Server) func(shared.PagesHeld, http.ResponseWriter, *http.Request) { return sv.apiSave }, 409, "file_changed"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk, path := saveChangedWiki(t)
			sv := web(wk)
			w := saveChangedPost(wk, "alice", c.target, c.form, underPagesLock(sv, c.h(sv)))
			said := w.Header().Get("Location")
			if c.code == 409 {
				var answer map[string]any
				_ = json.Unmarshal(w.Body.Bytes(), &answer)
				said, _ = answer["error"].(string)
			}
			if w.Code != c.code || !strings.HasSuffix(said, c.answer) {
				t.Errorf("answered %d %q (%s), want %d %q", w.Code, said, w.Body, c.code, c.answer)
			}
			if b := suiteStoreText(t, wk, path); b != hand {
				t.Errorf("p holds %q; want the hand edit", b)
			}
		})
	}
}

// A tick whose page is edited by hand between its read and its write
// (here: when the tick asks the time for the box's date, after the read)
// writes nothing and answers 409 page_changed (tickFailed), as for a page
// changed since the view: its write rests on the read's stamp.
func TestATickOverAHandEditMadeMeanwhileIsPageChanged(t *testing.T) {
	t.Parallel()
	wk, path := saveChangedTickWiki(t)
	hand := "# P\n\n- [ ] one\n\nby hand\n"
	edited := false
	wk.Store.Clock = func() time.Time {
		if !edited {
			edited = true
			suiteByHand(t, wk, path, hand)
		}
		return time.Now()
	}
	sv := web(wk)
	w := saveChangedPost(wk, "alice", "/api/toggle-checkbox/p", url.Values{"idx": {"0"}}, underPagesLock(sv, sv.apiToggleCheckbox))
	var answer map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &answer)
	if !edited || w.Code != 409 || answer["error"] != "page_changed" {
		t.Errorf("answered %d %s (hand edit made: %v), want 409 page_changed", w.Code, w.Body, edited)
	}
	if b := suiteStoreText(t, wk, path); b != hand {
		t.Errorf("p holds %q; want the hand edit", b)
	}
}

// saveChangedTickWiki: a wiki with git, user alice, the page p committed
// with a checkbox.
func saveChangedTickWiki(t *testing.T) (*wiki.Wiki, string) {
	t.Helper()
	wk := wikitest.New(t, nil)
	wk.Store.Cfg.Caps.History = true
	if err := wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	wikitest.WithUsers(t, wk, "alice")
	p := "# P\n\n- [ ] one\n"
	wikitest.LandTexts(t, wk, "", "Add p", map[string]*string{"p.md": &p})
	return wk, filepath.Join(wk.Store.Cfg.Data, "p.md")
}
