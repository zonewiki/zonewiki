package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"zonewiki/internal/wiki/wikitest"
)

// A search whose pages couldn't be listed as a whole (here the request's
// context ended before) is an error, not an empty result: the search
// modal's answer and the search page alike.
func TestASearchWhosePagesCantBeListedFails(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n\nalpha\n"})
	sv := web(wk)
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	for _, c := range []struct {
		url    string
		handle func(http.ResponseWriter, *http.Request)
	}{{"/api/search?q=alpha", sv.apiSearch}, {"/search?q=alpha", sv.searchPage}} {
		w := httptest.NewRecorder()
		c.handle(w, httptest.NewRequest("GET", c.url, nil).WithContext(ended))
		if w.Code != http.StatusInternalServerError {
			t.Errorf("%s: %d %.200s", c.url, w.Code, w.Body.String())
		}
	}
}
