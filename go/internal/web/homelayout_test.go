package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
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

// While nobody is in the main space an admin's private home has the panel,
// as Zonewiki made it or with its title alone; no one else's has. With
// somebody in it, or a file that says nothing (a fault), no private home
// has.
func TestHomeLayoutGettingStartedOnThePrivateHome(t *testing.T) {
	t.Parallel()
	password := "password = " + people.HashPassword("pw") + "\n"
	users := "[user alice]\nrole = admin\n" + password + "\n[user bob]\n" + password
	made := access.PrivateHomeText("Private")
	for _, c := range []struct {
		name, main, user, home, text string
		want                         bool
	}{
		{"nobody in main, as made", "members =\n", "alice", "~/alice/home/index", made, true},
		{"its title alone", "members =\n", "alice", "~/alice/home/index", "# Mine\n", true},
		{"written on", "members =\n", "alice", "~/alice/home/index", made + "- [[garden]]\n", false},
		{"another page", "members =\n", "alice", "~/alice/home/plan", "# Plan\n", false},
		{"bob, no admin", "members =\n", "bob", "~/bob/home/index", made, false},
		{"everyone in main", "members = everyone:writes, admins:owns\n", "alice", "~/alice/home/index", made, false},
		{"bob alone in main", "members = bob:owns\n", "alice", "~/alice/home/index", made, false},
		{"an empty file", "", "alice", "~/alice/home/index", made, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			wk, _ := wikitest.ConfigWikiSpaces(t, users, map[string]string{"main": c.main})
			sv := web(wk)
			rq := sv.newReq(withUser(httptest.NewRequest("GET", "/page/"+c.home, nil), c.user))
			v := sv.gettingStarted(rq, c.home, c.text)
			if (v != nil) != c.want || v != nil && !(v.Private && v.Examples) {
				t.Errorf("the panel: %+v, want one: %v", v, c.want)
			}
		})
	}
}
