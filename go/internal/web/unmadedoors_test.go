package web

// The editor of a page in a listed place whose store isn't made yet
// (design 6e-unmade, part 2), on the probe's wiki (wikitest.ProbeWiki).

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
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

// A member who opens the editor of a page in her listed space, her private
// space or her home, none of their stores made, and one who saves there, is
// told that a part of the wiki couldn't be read; nothing is made.
func TestUnmadeDoorsEditorIsRefused(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ProbeWiki(t)
	sv := web(wk)
	for _, c := range []struct{ user, folder string }{
		{"alice", probetest.Spaces.Unmade}, {"alice", probetest.Private.Unmade}, {"carol", probetest.Homes.Unmade},
	} {
		w := unmadeDoorsDo(sv.editPage, "GET", c.user, c.folder+"/first", nil)
		if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "couldn't be read") {
			t.Errorf("%s opens the editor in %s: %d %.300s", c.user, c.folder, w.Code, w.Body.String())
		}
		w = unmadeDoorsDo(underPagesLock(sv, sv.savePage), "POST", c.user, c.folder+"/first", url.Values{"content": {"# First\n"}})
		if w.Code != http.StatusInternalServerError || w.Header().Get("Location") != "" {
			t.Errorf("%s's Done in %s: %d %.300s", c.user, c.folder, w.Code, w.Body.String())
		}
		if _, err := os.Lstat(filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(c.folder))); err == nil {
			t.Errorf("%s: made", c.folder)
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
	t.Parallel()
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
