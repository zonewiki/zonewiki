package web

// The editor of a page in a listed place whose store isn't made yet
// (design 6e-unmade, part 2), on the probe's wiki (wikitest.ProbeWiki).

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"zonewiki/internal/probetest"
	"zonewiki/internal/wiki/wikitest"
)

// unmadeDoorsDo: user's request of method at /edit/slug answered by h
// (sv.editPage, or sv.savePage under the pages lock), form its body.
func unmadeDoorsDo(h http.HandlerFunc, method, user, slug string, form url.Values) *httptest.ResponseRecorder {
	r := withUser(httptest.NewRequest(method, "/edit/"+slug, strings.NewReader(form.Encode())), user)
	if method == "POST" {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	r.SetPathValue("slug", slug)
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

// A member opens the editor of the first page of her listed space and
// of her private space, carol of a page in her home, none of their
// stores made, and Done saves it, making the store; Done with no text
// is no server error (check F6).
func TestUnmadeDoorsEditorSaves(t *testing.T) {
	wk, _ := wikitest.ProbeWiki(t)
	sv := web(wk)
	for _, c := range []struct{ user, slug, text string }{
		{"alice", probetest.Spaces.Unmade + "/first", "# First\n"},
		{"alice", probetest.Private.Unmade + "/first", "# First\n"},
		{"carol", probetest.Homes.Unmade + "/first", "# First\n"},
		{"alice", probetest.Spaces.Unmade + "/empty", ""},
	} {
		w := unmadeDoorsDo(sv.editPage, "GET", c.user, c.slug, nil)
		if w.Code != http.StatusOK {
			t.Errorf("%s opens the editor of %s: %d %.300s", c.user, c.slug, w.Code, w.Body.String())
			continue
		}
		form := url.Values{"content": {c.text}, "file_hash": {editNewStaleForm(w.Body.String(), "file_hash")}}
		if v := editNewStaleForm(w.Body.String(), "new"); v != "" {
			form.Set("new", v)
		}
		w = unmadeDoorsDo(underPagesLock(sv, sv.savePage), "POST", c.user, c.slug, form)
		if w.Code >= 500 || c.text != "" && w.Code != http.StatusFound {
			t.Errorf("%s's Done on %s: %d %.300s", c.user, c.slug, w.Code, w.Body.String())
			continue
		}
		if c.text == "" {
			continue
		}
		if got, err := wk.Pages.PageText(nil, c.slug); err != nil || got != c.text {
			t.Errorf("%s after Done: %q, %v", c.slug, got, err)
		}
	}
}

// bob, in none of the probe's places, gets one answer from the editor's
// open and its Done at a page of each place whether it is made or listed
// (its store not made yet): the store not made tells nothing a made one
// doesn't (check F1). Not asserted, as it isn't so yet: the same answer
// for an absent place (the editor gates on PageNamed before CanSee, 400
// there, and asks the store: the web doors aren't on NameFor yet).
func TestUnmadeDoorsEditorUnseenAlike(t *testing.T) {
	wk, _ := wikitest.ProbeWiki(t)
	sv := web(wk)
	for _, tr := range probetest.Triples {
		var opened, done [2]string
		for i, f := range []string{tr.Made, tr.Unmade} {
			w := unmadeDoorsDo(sv.editPage, "GET", "bob", f+"/x", nil)
			opened[i] = probetest.Swap(w.Result().Status + " " + w.Body.String())
			w = unmadeDoorsDo(underPagesLock(sv, sv.savePage), "POST", "bob", f+"/x", url.Values{"content": {"# X\n"}})
			done[i] = probetest.Swap(w.Result().Status + " " + w.Header().Get("Location") + " " + w.Body.String())
		}
		for what, said := range map[string][2]string{"open": opened, "Done": done} {
			if said[0] != said[1] {
				t.Errorf("%s, %v: told apart:\n%.400q", what, tr, said)
			}
		}
	}
}
