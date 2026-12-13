package web

import (
	"encoding/json"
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

// saveChangedWiki: a wiki with git, users alice and bob, the page p
// committed with a checkbox, and bob's auto-saved draft of it; the page
// is then edited by hand while bob's draft is committed first (its
// commit step: after the save's read, before its write).
func saveChangedWiki(t *testing.T) (*wiki.Wiki, string) {
	t.Helper()
	wk := wikitest.New(t, nil)
	wk.Cfg.Caps.History = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	wikitest.WithUsers(t, wk, "alice", "bob")
	path := filepath.Join(wk.Cfg.Data, "p.md")
	if err := os.WriteFile(path, []byte("# P\n\n- [ ] one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wikitest.LandFiles(wk, "", "Add p", path)
	if w := saveChangedPost(wk, "bob", "/api/save/p", url.Values{"content": {"# P\n\n- [ ] one\n\nbob's line\n"}}, web(wk).apiSave); w.Code != 200 {
		t.Fatalf("bob's auto-save: %d %s", w.Code, w.Body)
	}
	wikitest.AtCommitOf(wk, "bob", func() {
		if err := os.WriteFile(path, []byte("# P\n\n- [ ] one\n\nbob's line\n\nby hand\n"), 0o644); err != nil {
			t.Error(err)
		}
	})
	return wk, path
}

// saveChangedPost: user's form posted to the handler h.
func saveChangedPost(wk *wiki.Wiki, user, target string, form url.Values, h func(w http.ResponseWriter, r *http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", target, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetPathValue("slug", "p")
	w := httptest.NewRecorder()
	h(w, withAsker(r, wiki.AsUser(user), ""))
	return w
}

// A save whose page is edited by hand between its read and its write
// (here: while another's draft is committed first) writes nothing and
// answers as for a page changed since the editor loaded it: Done goes
// to the conflict, an auto-save and Keep mine answer 409 file_changed,
// a tick 409 page_changed (before B6.1b1 each wrote over the hand edit).
func TestASaveOverAHandEditMadeMeanwhileIsAConflict(t *testing.T) {
	t.Parallel()
	hand := "# P\n\n- [ ] one\n\nbob's line\n\nby hand\n"
	for name, c := range map[string]struct {
		target string
		form   url.Values
		h      func(sv *Server) func(w http.ResponseWriter, r *http.Request)
		code   int
		answer string
	}{
		"Done":      {"/edit/p", url.Values{"content": {"# P\n\nalice's\n"}}, func(sv *Server) func(http.ResponseWriter, *http.Request) { return sv.savePage }, 302, "?conflict=1"},
		"auto-save": {"/api/save/p", url.Values{"content": {"# P\n\nalice's\n"}}, func(sv *Server) func(http.ResponseWriter, *http.Request) { return sv.apiSave }, 409, "file_changed"},
		"Keep mine": {"/api/save/p", url.Values{"content": {"# P\n\nalice's\n"}, "overwrite": {"1"}}, func(sv *Server) func(http.ResponseWriter, *http.Request) { return sv.apiSave }, 409, "file_changed"},
		"a tick":    {"/api/toggle-checkbox/p", url.Values{"idx": {"0"}}, func(sv *Server) func(http.ResponseWriter, *http.Request) { return sv.apiToggleCheckbox }, 409, "page_changed"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk, path := saveChangedWiki(t)
			w := saveChangedPost(wk, "alice", c.target, c.form, c.h(web(wk)))
			said := w.Header().Get("Location")
			if c.code == 409 {
				var answer map[string]any
				_ = json.Unmarshal(w.Body.Bytes(), &answer)
				said, _ = answer["error"].(string)
			}
			if w.Code != c.code || !strings.HasSuffix(said, c.answer) {
				t.Errorf("answered %d %q (%s), want %d %q", w.Code, said, w.Body, c.code, c.answer)
			}
			if b, err := os.ReadFile(path); err != nil || string(b) != hand {
				t.Errorf("p holds %q, %v; want the hand edit", b, err)
			}
		})
	}
}
