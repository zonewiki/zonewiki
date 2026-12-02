package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
	wk := testWiki(t, map[string]string{
		"index": "# Home\n", "a": "# A\n\n[[b]] [[missing]]\n\n[[tasks: list=work]]\n",
		"b": "# B\n\n[[a]]\n", "todo": "# Todo\n\n[[tasks: pin=1]]\n",
	})
	srv := httptest.NewServer(web(wk).newHandler())
	defer srv.Close()
	before := wk.pageWalks.Load()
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
	if n := wk.pageWalks.Load() - before; n != 1 {
		t.Errorf("%d walks for one page view", n)
	}
}

// A search walks the wiki's folders once, though both its indexes (pages,
// sections) and its results' task lists list the pages: the browser's and
// search_wiki's alike.
func TestSearchWalksOnce(t *testing.T) {
	wk := testWiki(t, map[string]string{
		"index": "# Home\n", "a": "# A\n\nApples here.\n\n## More\n\nApples there.\n\n[[tasks: list=work]]\n",
		"b": "# B\n\nPears and apples.\n",
	})
	srv := httptest.NewServer(web(wk).newHandler())
	defer srv.Close()
	before := wk.pageWalks.Load()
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
	if n := wk.pageWalks.Load() - before; n != 1 {
		t.Errorf("%d walks for one search", n)
	}
	before = wk.pageWalks.Load()
	if hits := wk.retrieve(&Req{}, "apples", 8, "", false); len(hits) == 0 {
		t.Error("search_wiki found nothing")
	}
	if n := wk.pageWalks.Load() - before; n != 1 {
		t.Errorf("%d walks for one search_wiki", n)
	}
}

// A Req holds nothing of HTTP: newReq reads the request's host and path
// when it is made, and asks whether its session holds, and a cookie, when
// a view asks, each time anew; a Req made without a request asks nothing.
func TestAReqAsksItsRequestWhenAViewAsks(t *testing.T) {
	wk := testWiki(t, nil)
	wk.sessionKey = []byte(strings.Repeat("k", 64))
	w := httptest.NewRecorder()
	web(wk).setSession(w, httptest.NewRequest("GET", "/", nil), "")
	r := httptest.NewRequest("GET", "http://wiki.example/updates", nil)
	r.AddCookie(w.Result().Cookies()[0])
	r.AddCookie(&http.Cookie{Name: tasksPlaceCookie, Value: "inbox"})
	rq := web(wk).newReq(r)
	if rq.asked == nil || rq.asked.host != "wiki.example" || rq.asked.path != "/updates" || requestHost(rq) != "wiki.example" {
		t.Fatalf("what newReq read of the request: %+v", rq.asked)
	}
	if value, ok := rq.asked.cookie(tasksPlaceCookie); !ok || value != "inbox" {
		t.Errorf("the Tasks links' cookie: %q, %v", value, ok)
	}
	if _, ok := rq.asked.cookie("nosuch"); ok {
		t.Error("a cookie the request doesn't have")
	}
	if !rq.signedIn() {
		t.Error("not signed in with the session's cookie")
	}
	wk.sessionKey = []byte(strings.Repeat("o", 64)) // the session no longer holds
	if rq.signedIn() {
		t.Error("signed in with a session that no longer holds: asked when the Req was made, not when a view asks")
	}
	none := &Req{user: asUser("alice")}
	if none.signedIn() || requestHost(none) != "" || web(wk).currentModule(none) != "" || web(wk).seesUsage(none) {
		t.Error("a Req made without a request answers as if it had one")
	}
}
