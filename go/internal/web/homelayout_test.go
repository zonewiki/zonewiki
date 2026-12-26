package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"testing"
	"zonewiki/internal/wiki/wikitest"
)

// `/` leads to the wiki's home, main/index with a repository per space,
// where a bare index is no page; it answers its reader.
// A page deleted with nowhere to go next leads there too.
func TestHomeLayoutRootOpensTheMainHome(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	const home = "main/index"
	wk := wikitest.New(t, map[string]string{home: "# Home\n", "main/a": "# A\n"})
	wikitest.OnStores(t, wk, "main")
	wikitest.WithGroups(t, wk, nil, "alice")
	h := web(wk).NewHandler()
	header := http.Header{"Cookie": {gateSession(t, wk, "alice").String()}}
	w := gatesDo(t, h, "GET", "localhost", "/", header, nil)
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/page/"+home {
		t.Fatalf("/: %d %q, want the home %s", w.Code, w.Header().Get("Location"), home)
	}
	if w := gatesDo(t, h, "GET", "localhost", w.Header().Get("Location"), header, nil); w.Code != http.StatusOK {
		t.Errorf("the home it leads to: %d %.300s", w.Code, w.Body.String())
	}
	if w := gatesDo(t, h, "POST", "localhost", "/delete/main/a", header, url.Values{}); w.Code != http.StatusFound || w.Header().Get("Location") != "/page/"+home {
		t.Errorf("main/a deleted: %d %q, want the home %s", w.Code, w.Header().Get("Location"), home)
	}
}

// The getting-started panel shows on the home as the wiki's layout keeps
// it, main/index in format 4 (a bare index is no page there), to a user
// who may write it, while it holds nothing below its title.
func TestHomeLayoutGettingStartedOnTheMainHome(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n"})
	wikitest.OnStores(t, wk, "main")
	wikitest.WithGroups(t, wk, nil, "alice")
	sv := web(wk)
	rq := sv.newReq(withUser(httptest.NewRequest("GET", "/page/main/index", nil), "alice"))
	if v := sv.gettingStarted(rq, "main/index", "# Home\n"); v == nil || !v.Examples {
		t.Errorf("on main/index: %+v, want the panel with the examples", v)
	}
	if v := sv.gettingStarted(rq, "main/index", "# Home\n\nMine.\n"); v != nil {
		t.Errorf("on main/index with a text: %+v, want none", v)
	}
	if v := sv.gettingStarted(rq, "index", "# Home\n"); v != nil {
		t.Errorf("on index, no page in format 4: %+v, want none", v)
	}
}
