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
	"zonewiki/internal/render"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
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
	wikitest.WithUsers(t, wk, "alice", "bob")
	storetest.GitOn(t, wk.Store)
	path := filepath.Join(wk.Store.Cfg.Data, "main/p.md")
	p := "# P\n\n- [ ] one\n"
	wikitest.LandTexts(t, wk, "", "Add p", map[string]*string{"main/p.md": &p})
	if w := saveChangedPost(wk, "bob", "/api/save/main/p", url.Values{"content": {"# P\n\n- [ ] one\n\nbob's line\n"}}, underPagesLock(web(wk), web(wk).apiSave)); w.Code != 200 {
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
	r.SetPathValue("slug", "main/p")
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
		"Done":      {"/edit/main/p", url.Values{"content": {"# P\n\nalice's\n"}}, func(sv *Server) func(shared.PagesHeld, http.ResponseWriter, *http.Request) { return sv.savePage }, 302, "?conflict=1"},
		"auto-save": {"/api/save/main/p", url.Values{"content": {"# P\n\nalice's\n"}}, func(sv *Server) func(shared.PagesHeld, http.ResponseWriter, *http.Request) { return sv.apiSave }, 409, "file_changed"},
		"Keep mine": {"/api/save/main/p", url.Values{"content": {"# P\n\nalice's\n"}, "overwrite": {"1"}}, func(sv *Server) func(shared.PagesHeld, http.ResponseWriter, *http.Request) { return sv.apiSave }, 409, "file_changed"},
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
	w := saveChangedPost(wk, "alice", "/api/toggle-checkbox/main/p", url.Values{"idx": {"0"}}, underPagesLock(sv, sv.apiToggleCheckbox))
	var answer map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &answer)
	if !edited || w.Code != 409 || answer["error"] != "page_changed" {
		t.Errorf("answered %d %s (hand edit made: %v), want 409 page_changed", w.Code, w.Body, edited)
	}
	if b := suiteStoreText(t, wk, path); b != hand {
		t.Errorf("p holds %q; want the hand edit", b)
	}
}

// A tick whose answer was lost is sent again: the box stays ticked, on a
// page changed since too, and the file isn't written, nor the page
// committed. A tick that doesn't say the state (a view from before it was
// sent) flips the box; one that says none there is is refused.
func TestATickSentAgainLeavesTheBoxTicked(t *testing.T) {
	t.Parallel()
	wk, path := saveChangedTickWiki(t)
	sv := web(wk)
	key := render.TaskLineKeys(suiteStoreText(t, wk, path), true, t.Logf)[0]
	tick := func(on ...string) int {
		form := url.Values{"idx": {"0"}, "key": {key}}
		if len(on) > 0 {
			form["on"] = on
		}
		return saveChangedPost(wk, "alice", "/api/toggle-checkbox/main/p", form, underPagesLock(sv, sv.apiToggleCheckbox)).Code
	}
	if code := tick("true"); code != 200 || !strings.Contains(suiteStoreText(t, wk, path), "- [x] one") {
		t.Fatalf("ticked: %d, p holds %q", code, suiteStoreText(t, wk, path))
	}
	moved := strings.Replace(suiteStoreText(t, wk, path), "- [x] one", "- [ ] new\n- [x] one", 1)
	for what, text := range map[string]string{"as it was": suiteStoreText(t, wk, path), "an item above": moved} {
		suiteByHand(t, wk, path, text)
		head := storetest.HeadSHA(t, wk.Store, "main")
		if code := tick("true"); code != 200 || suiteStoreText(t, wk, path) != text {
			t.Errorf("%s, ticked again: %d, p holds %q", what, code, suiteStoreText(t, wk, path))
		}
		if now := storetest.HeadSHA(t, wk.Store, "main"); now != head {
			t.Errorf("%s, ticked again: committed %s after %s", what, now, head)
		}
	}
	suiteByHand(t, wk, path, moved)
	for _, bad := range []string{"", "maybe", "1", "TRUE"} {
		if code := tick(bad); code != 400 || suiteStoreText(t, wk, path) != moved {
			t.Errorf("on=%q: %d, p holds %q", bad, code, suiteStoreText(t, wk, path))
		}
	}
	if code := tick(); code != 200 || !strings.Contains(suiteStoreText(t, wk, path), "- [ ] new\n- [ ] one\n") {
		t.Errorf("no state said: %d, p holds %q", code, suiteStoreText(t, wk, path))
	}
	if code := tick("false"); code != 200 || !strings.Contains(suiteStoreText(t, wk, path), "- [ ] one\n") {
		t.Errorf("unticked again: %d, p holds %q", code, suiteStoreText(t, wk, path))
	}
}

// A box the page doesn't have, asked for by its place alone, is no box that
// is so already: 409 page_changed, whatever state is asked for. An empty or
// unknown key takes no place.
func TestATickOfABoxThatIsntThereIsPageChanged(t *testing.T) {
	t.Parallel()
	wk, path := saveChangedTickWiki(t)
	sv, was := web(wk), suiteStoreText(t, wk, path)
	for _, form := range []url.Values{{"idx": {"1"}}, {"idx": {"1"}, "on": {"true"}}, {"idx": {"1"}, "on": {"false"}},
		{"idx": {"0"}, "key": {""}}, {"idx": {"0"}, "key": {"nonsense"}, "on": {"true"}}} {
		w := saveChangedPost(wk, "alice", "/api/toggle-checkbox/main/p", form, underPagesLock(sv, sv.apiToggleCheckbox))
		if w.Code != 409 || !strings.Contains(w.Body.String(), `"page_changed"`) || suiteStoreText(t, wk, path) != was {
			t.Errorf("%v: %d %s, p holds %q", form, w.Code, w.Body, suiteStoreText(t, wk, path))
		}
	}
}

// saveChangedTickWiki: a wiki with git, user alice, the page p committed
// with a checkbox.
func saveChangedTickWiki(t *testing.T) (*wiki.Wiki, string) {
	t.Helper()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	storetest.GitOn(t, wk.Store)
	p := "# P\n\n- [ ] one\n"
	wikitest.LandTexts(t, wk, "", "Add p", map[string]*string{"main/p.md": &p})
	return wk, filepath.Join(wk.Store.Cfg.Data, "main/p.md")
}
