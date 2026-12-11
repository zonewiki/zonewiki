package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

func TestInitialFunc(t *testing.T) {
	initial := funcs["initial"].(func(string) string)
	for in, want := range map[string]string{"alice": "A", "émile": "É", "": ""} {
		if got := initial(in); got != want {
			t.Errorf("initial(%q) = %q, want %q", in, got, want)
		}
	}
}

// A page view walks the wiki's folders once, however many of its parts
// list the pages (backlinks, task lists, the Tasks home, wikilinks …).
func TestPageViewWalksOnce(t *testing.T) {
	wk := wikitest.New(t, map[string]string{
		"index": "# Home\n", "a": "# A\n\n[[b]] [[missing]]\n\n[[tasks: list=work]]\n",
		"b": "# B\n\n[[a]]\n", "todo": "# Todo\n\n[[tasks: pin=1]]\n",
	})
	srv := httptest.NewServer(gateSignedIn(t, wk))
	defer srv.Close()
	before := wk.PageWalks.Load()
	req, _ := http.NewRequest("GET", srv.URL+"/page/a", nil)
	req.Host = "localhost:5000" // the Host check's
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if n := wk.PageWalks.Load() - before; n != 1 {
		t.Errorf("%d walks for one page view", n)
	}
}

// The editor of a page not made yet never walks the whole wiki, every
// space's folder with it, for its crumbs: in a folder that holds pages,
// in one that doesn't and at the top, and in sharing mode with no page of
// the main space to show, where asking for the top ends at none. Not
// counted: the walk of the page's own folders, and of the main space's
// pages for the top (FoundFolder), which ends at the first one found.
func TestNewPageEditorWalksNone(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"index": "---\ntags: [noshare]\n---\n# Home\n",
		"secret/soup": "# Soup\n", "spaces/dev/a": "# A\n"})
	srv := httptest.NewServer(gateSignedIn(t, wk))
	defer srv.Close()
	for _, at := range [][2]string{{"/edit/secret/new-page", ""}, {"/edit/secret/deep/new-page", ""}, {"/edit/nowhere/new-page", ""},
		{"/edit/new-page", ""}, {"/edit/nowhere/new-page", "1"}, {"/edit/new-page", "1"}} {
		path, sharing := at[0], at[1]
		before := wk.PageWalks.Load()
		req, _ := http.NewRequest("GET", srv.URL+path, nil)
		req.Host = "localhost:5000" // the Host check's
		req.AddCookie(&http.Cookie{Name: sharingCookie, Value: sharing})
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if !strings.Contains(string(body), `id="editor-textarea"`) {
			t.Fatalf("%s: no editor, status %d", path, resp.StatusCode)
		}
		if leads := strings.Contains(string(body), `<a href="/folder/">`); leads != (sharing == "") {
			t.Errorf("%s, sharing %q: the main space's crumb is a link: %v", path, sharing, leads)
		}
		if n := wk.PageWalks.Load() - before; n != 0 {
			t.Errorf("%s, sharing %q: %d walks of the wiki", path, sharing, n)
		}
	}
}

// The Spaces page walks the wiki's folders once and reads the spaces log
// once, however many spaces it lists: to an admin who sees every one as to
// a member of them all.
func TestSpacesPageReadsOnce(t *testing.T) {
	user := func(n, role string) string {
		return "[user " + n + "]\npassword = " + people.HashPassword("p") + "\n" + role
	}
	wk, _ := wikitest.ConfigWiki(t, user("alice", "role = admin\n")+user("bob", ""))
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	for _, name := range []string{"garden", "shed", "barn", "attic", "cellar"} {
		e := []wiki.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}, {Who: "bob", Role: people.SpaceWrites}}
		if _, err := wk.MakeSpaceOnHost(name, e, false); err != nil {
			t.Fatal(err)
		}
		wikitest.WritePage(t, wk, "spaces/"+name+"/notes.md")
	}
	srv := httptest.NewServer(web(wk).NewHandler())
	defer srv.Close()
	for _, who := range []string{"alice", "bob"} {
		w := httptest.NewRecorder()
		web(wk).setSession(w, httptest.NewRequest("GET", "/", nil), who)
		req, _ := http.NewRequest("GET", srv.URL+"/spaces", nil)
		req.Host = "localhost:5000" // the Host check's
		req.AddCookie(w.Result().Cookies()[0])
		walks, reads := wk.PageWalks.Load(), wk.SpacesLogReads.Load()
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d", who, resp.StatusCode)
		}
		if n, m := wk.PageWalks.Load()-walks, wk.SpacesLogReads.Load()-reads; n != 1 || m != 1 {
			t.Errorf("%s: %d walks and %d reads of the log for the Spaces page", who, n, m)
		}
	}
}

// A search walks the wiki's folders once, though both its indexes (pages,
// sections) and its results' task lists list the pages: the browser's and
// search_wiki's alike.
func TestSearchWalksOnce(t *testing.T) {
	wk := wikitest.New(t, map[string]string{
		"index": "# Home\n", "a": "# A\n\nApples here.\n\n## More\n\nApples there.\n\n[[tasks: list=work]]\n",
		"b": "# B\n\nPears and apples.\n",
	})
	srv := httptest.NewServer(gateSignedIn(t, wk))
	defer srv.Close()
	before := wk.PageWalks.Load()
	req, _ := http.NewRequest("GET", srv.URL+"/api/search?q=apples", nil)
	req.Host = "localhost:5000" // the Host check's
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if n := wk.PageWalks.Load() - before; n != 1 {
		t.Errorf("%d walks for one search", n)
	}
	before = wk.PageWalks.Load()
	if hits := wk.Retrieve(&wiki.Req{}, "apples", 8, "", false); len(hits) == 0 {
		t.Error("search_wiki found nothing")
	}
	if n := wk.PageWalks.Load() - before; n != 1 {
		t.Errorf("%d walks for one search_wiki", n)
	}
}

// A Req holds nothing of HTTP: newReq reads the request's host and path
// when it is made, and asks whether its session holds, and a cookie, when
// a view asks, each time anew; a Req made without a request asks nothing.
func TestAReqAsksItsRequestWhenAViewAsks(t *testing.T) {
	wk := wikitest.New(t, nil)
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	w := httptest.NewRecorder()
	web(wk).setSession(w, httptest.NewRequest("GET", "/", nil), "")
	r := httptest.NewRequest("GET", "http://wiki.example/updates", nil)
	r.AddCookie(w.Result().Cookies()[0])
	r.AddCookie(&http.Cookie{Name: tasksPlaceCookie, Value: "inbox"})
	rq := web(wk).newReq(r)
	if rq.Asked == nil || rq.Asked.Host != "wiki.example" || rq.Asked.Path != "/updates" || requestHost(rq) != "wiki.example" {
		t.Fatalf("what newReq read of the request: %+v", rq.Asked)
	}
	if value, ok := rq.Asked.Cookie(tasksPlaceCookie); !ok || value != "inbox" {
		t.Errorf("the Tasks links' cookie: %q, %v", value, ok)
	}
	if _, ok := rq.Asked.Cookie("nosuch"); ok {
		t.Error("a cookie the request doesn't have")
	}
	if !rq.SignedIn() {
		t.Error("not signed in with the session's cookie")
	}
	wk.SessionKey = []byte(strings.Repeat("o", 64)) // the session no longer holds
	if rq.SignedIn() {
		t.Error("signed in with a session that no longer holds: asked when the Req was made, not when a view asks")
	}
	none := &wiki.Req{User: wiki.AsUser("alice")}
	if none.SignedIn() || requestHost(none) != "" || web(wk).currentModule(none) != "" || web(wk).seesUsage(none) {
		t.Error("a Req made without a request answers as if it had one")
	}
}
