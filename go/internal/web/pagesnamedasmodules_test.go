package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"zonewiki/internal/wiki/wikitest"
)

// A page may be called as one of Zonewiki's own views is (notes), or begin
// as a name Windows keeps for a device does (console), in whichever store
// the wiki is kept: made, read, saved, renamed and deleted as any other.
func TestPagesNamedNotesAndConsoleArePagesAsAnyOtherOnSQLiteToo(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"notes", "console"} {
		wk := wikitest.New(t, map[string]string{"main/index": "# Home\n"})
		wikitest.WithGroups(t, wk, nil, "alice")
		header := http.Header{"Cookie": {gateSession(t, wk, "alice").String()}}
		h := web(wk).NewHandler()
		post := func(target, leads string, form url.Values) {
			t.Helper()
			w := gatesDo(t, h, "POST", "localhost", target, header, form)
			if got := w.Header().Get("Location"); w.Code != http.StatusFound || got != leads {
				t.Errorf("%s: %d %q, want %q: %.200s", target, w.Code, got, leads, w.Body.String())
			}
		}
		shows := func(slug, text string) {
			t.Helper()
			if w := gatesDo(t, h, "GET", "localhost", "/page/"+slug, header, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), text) {
				t.Errorf("/page/%s: %d, want it with %q", slug, w.Code, text)
			}
		}
		slug := "main/" + name
		post("/new", "/edit/"+slug, url.Values{"slug": {name}})
		if w := gatesDo(t, h, "POST", "localhost", "/api/save/"+slug, header, url.Values{"done": {"1"}, "content": {"# T\n\nfirst words\n"}}); w.Code != http.StatusOK {
			t.Errorf("%s's save: %d %.200s", slug, w.Code, w.Body.String())
		}
		shows(slug, "first words")
		post("/rename/"+slug, "/page/main/other", url.Values{"new_name": {"main/other"}})
		post("/rename/main/other", "/page/"+slug, url.Values{"new_name": {slug}})
		shows(slug, "first words")
		post("/delete/"+slug, "/page/main/index", url.Values{})
	}
}
