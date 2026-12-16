package web

// A save of the editor with no content field at all (the visual editor
// that couldn't write its text posts none): refused, the page as it was;
// an empty content still empties the page.

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"zonewiki/internal/wiki/wikitest"
)

// saveNoContentPost: alice's form posted to the save route at target for
// the page plain.
func saveNoContentPost(sv *Server, h func(http.ResponseWriter, *http.Request), target string, form url.Values) *httptest.ResponseRecorder {
	r := withUser(httptest.NewRequest("POST", target, strings.NewReader(form.Encode())), "alice")
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetPathValue("slug", "plain")
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

func TestASaveWithoutContentIsRefusedAndAnEmptyOneEmpties(t *testing.T) {
	t.Parallel()
	const text = "# Plain\n\nKept words.\n"
	for _, route := range []struct {
		target string
		save   func(*Server) http.HandlerFunc
	}{
		{"/edit/plain", func(sv *Server) http.HandlerFunc { return underPagesLock(sv, sv.savePage) }},
		{"/api/save/plain", func(sv *Server) http.HandlerFunc { return underPagesLock(sv, sv.apiSave) }},
	} {
		wk := wikitest.New(t, map[string]string{"plain": text})
		wikitest.WithUsers(t, wk, "alice")
		sv := web(wk)
		w := saveNoContentPost(sv, route.save(sv), route.target, url.Values{"merge": {"1"}})
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "nothing was saved") {
			t.Errorf("%s without content: %d %q", route.target, w.Code, w.Body.String())
		}
		if got, err := wk.Pages.PageText(nil, "plain"); err != nil || got != text {
			t.Errorf("%s without content: the page is %q (%v)", route.target, got, err)
		}
		w = saveNoContentPost(sv, route.save(sv), route.target, url.Values{"content": {""}})
		if w.Code >= 400 {
			t.Errorf("%s with empty content: %d %q", route.target, w.Code, w.Body.String())
		}
		if got, err := wk.Pages.PageText(nil, "plain"); err != nil || got != "" {
			t.Errorf("%s with empty content: the page is %q (%v)", route.target, got, err)
		}
	}
}
