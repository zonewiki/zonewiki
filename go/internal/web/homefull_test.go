package web

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"zonewiki/internal/wiki/wikitest"
)

// A first visit of a home in a wiki with no room left says the wiki is
// full (507), a made space's as a private one's, not that the home isn't
// there.
func TestAFirstVisitOfAHomeInAFullWikiSaysItIsFull(t *testing.T) {
	t.Parallel()
	wikitest.NotYetOnSQLite(t, "a group's home is made past a SafePath gate (spaces.MakeGroupHomeOp); owed b6-8b3f")
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:team")
	sv := web(wk)
	s := *wk.Settings()
	s.StorageMax = 1 // a byte: any wiki is fuller
	wk.Current.Store(&s)
	for _, c := range []struct {
		url    string
		handle func(http.ResponseWriter, *http.Request)
	}{{"/private", sv.privateRoute}, {"/groups/team", sv.groupRoute}} {
		r := withUser(httptest.NewRequest("GET", c.url, nil), "alice")
		r.SetPathValue("group", "team")
		w := httptest.NewRecorder()
		c.handle(w, r)
		if w.Code != http.StatusInsufficientStorage {
			t.Errorf("%s: %d %q", c.url, w.Code, w.Body.String())
		}
	}
}
