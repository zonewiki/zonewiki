package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"path"
	"strings"
	"testing"
	"zonewiki/internal/wiki/wikitest"
)

// `/` leads to the wiki's home as the wiki's layout keeps it: index on a
// wiki in one repository, main/index on one with a repository per space
// (format 4), where a bare index is no page; either answers its reader.
// A page deleted with nowhere to go next leads there too.
func TestHomeLayoutRootOpensTheMainHome(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for _, c := range []struct {
		home   string
		spaced bool
	}{{"index", false}, {"main/index", true}} {
		wk := wikitest.New(t, map[string]string{c.home: "# Home\n", path.Dir(c.home) + "/a": "# A\n"})
		if c.spaced {
			wikitest.OnSpaceStores(t, wk, "main")
		}
		wikitest.WithGroups(t, wk, nil, "alice")
		h := web(wk).NewHandler()
		header := http.Header{"Cookie": {gateSession(t, wk, "alice").String()}}
		w := gatesDo(t, h, "GET", "localhost", "/", header, nil)
		if w.Code != http.StatusFound || w.Header().Get("Location") != "/page/"+c.home {
			t.Fatalf("/ on a wiki whose home is %s: %d %q", c.home, w.Code, w.Header().Get("Location"))
		}
		if w := gatesDo(t, h, "GET", "localhost", w.Header().Get("Location"), header, nil); w.Code != http.StatusOK {
			t.Errorf("the home %s it leads to: %d %.300s", c.home, w.Code, w.Body.String())
		}
		a := strings.TrimPrefix(path.Dir(c.home)+"/a", "./")
		if w := gatesDo(t, h, "POST", "localhost", "/delete/"+a, header, url.Values{}); w.Code != http.StatusFound || w.Header().Get("Location") != "/page/"+c.home {
			t.Errorf("%s deleted: %d %q, want the home %s", a, w.Code, w.Header().Get("Location"), c.home)
		}
	}
}

// The getting-started panel shows on the home as the wiki's layout keeps
// it, main/index in format 4 (a bare index is no page there), to a user
// who may write it, while it holds nothing below its title.
func TestHomeLayoutGettingStartedOnTheMainHome(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n"})
	wikitest.OnSpaceStores(t, wk, "main")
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
