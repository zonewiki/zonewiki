package web

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// partDests: what the Fetch standard has a browser send as Sec-Fetch-Dest
// besides document and empty, and a word it doesn't have.
var partDests = strings.Fields(`audio audioworklet embed fencedframe font frame iframe image json manifest object
	paintworklet report script serviceworker sharedworker style text track video webidentity worker xslt someday`)

// partGivers: an address of each route that gives a part of a page, by the
// route. Written out here beside partRoutes, so that letting a route
// through is a change of two places.
var partGivers = map[string]string{
	"GET /public/{path...}":                    "/public/style.css",
	"GET /_assets/{path...}":                   "/_assets/pic.png",
	"GET /spaces/{space}/_assets/{file}":       "/spaces/dev/_assets/pic.png",
	"GET /spaces/{space}/{sub}/_assets/{file}": "/spaces/~/alice/_assets/pic.png",
	"GET /_tasks/files/{task}/_assets/{file}":  "/_tasks/files/f4ee/_assets/pic.png",
	"GET /uploads/main/{file}":                 "/uploads/main/pic.png",
	"GET /uploads/{path...}":                   "/uploads/dev/pic.png",
	"GET /help/screenshots/{file}":             "/help/screenshots/page.png",
	"GET /share/{token}/file/{name}":           "/share/x/file/pic.png",
}

// partWiki: a wiki with the space dev of alice and bob, and what asks it
// as one of them.
func partWiki(t *testing.T) (*wiki.Wiki, func(user, method, path string, header http.Header, form url.Values) (int, string)) {
	t.Helper()
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob:dev")
	storetest.GitOn(t, wk.Store, "dev", "~/alice/home")
	wk.Store.Cfg.ShareLinks = true // its routes are there
	h := web(wk).NewHandler()
	return wk, func(user, method, path string, header http.Header, form url.Values) (int, string) {
		t.Helper()
		hd := http.Header{"Cookie": {gateSession(t, wk, user).String()}}
		for k, v := range header {
			hd[k] = v
		}
		w := gatesDo(t, h, method, "localhost:5080", path, hd, form)
		return w.Code, w.Body.String()
	}
}

func partHeader(dest string) http.Header { return http.Header{"Sec-Fetch-Dest": {dest}} }

// Every route of the table is refused to a request for a part of a page,
// all with one answer, as is an address of no route; but those that are
// there to give one (partGivers). A page's own request (document), a
// script's (empty) and one that doesn't say reach each route as ever.
func TestAPartOfAPageComesFromItsRoutesAlone(t *testing.T) {
	t.Parallel()
	_, ask := partWiki(t)
	refusal := partRefused + "\n"
	hole := regexp.MustCompile(`\{[^}]*\}`)
	seen := 0
	for _, route := range append(spacedDoorsRoutes(t), "GET /nowhere") {
		method, path, ok := strings.Cut(route, " ")
		if !ok {
			method, path = "GET", route
		}
		path = hole.ReplaceAllString(strings.Replace(path, "{$}", "", 1), "dev")
		gives := partGivers[route] != ""
		if gives {
			path = partGivers[route]
			seen++
		}
		for _, dest := range partDests {
			code, body := ask("alice", method, path, partHeader(dest), nil)
			if refused := code == http.StatusForbidden && body == refusal; refused == gives {
				t.Errorf("%s asked for as %s: %d %.80q; let through is %v", route, dest, code, body, gives)
			}
		}
		if method != "GET" {
			continue // a write without its form: nothing to learn
		}
		for _, header := range []http.Header{nil, partHeader("document"), partHeader("empty")} {
			if code, body := ask("alice", method, path, header, nil); body == refusal {
				t.Errorf("%s asked for with %v: %d %q", route, header, code, body)
			}
		}
	}
	if seen != len(partGivers) || len(partRoutes) != len(partGivers) {
		t.Errorf("%d routes of the table give a part, partRoutes has %d; want the %d of partGivers", seen, len(partRoutes), len(partGivers))
	}
}

// Uploads at each of their addresses, the older ones too, and Zonewiki's
// own files come to an <img>, a frame, a style and a script as they do to
// a request that doesn't say; not to who doesn't see their place.
func TestThePartsOfAPageStillCome(t *testing.T) {
	t.Parallel()
	wk, ask := partWiki(t)
	for folder, text := range map[string]string{layouttest.Space("dev"): "dev's", layouttest.Main: "main's", layouttest.Own("alice"): "hers"} {
		wikitest.ByHand(t, wk, layouttest.Uploads(folder, "pic.png"), &text)
	}
	for _, dest := range []string{"image", "video", "iframe", "font", "style", "script", "manifest"} {
		for path, want := range map[string]string{
			"/_assets/pic.png": "main's", "/uploads/main/pic.png": "main's",
			"/spaces/dev/_assets/pic.png": "dev's", "/uploads/dev/pic.png": "dev's",
			"/spaces/~alice/_assets/pic.png": "hers", "/uploads/~alice/pic.png": "hers",
		} {
			if code, body := ask("alice", "GET", path, partHeader(dest), nil); code != http.StatusOK || body != want {
				t.Errorf("%s as %s: %d %.80q; want %q", path, dest, code, body, want)
			}
			if code, body := ask("bob", "GET", path, partHeader(dest), nil); want == "hers" && (code != http.StatusNotFound || body == want) {
				t.Errorf("bob: %s as %s: %d %.80q", path, dest, code, body)
			}
		}
		for _, path := range []string{publicURL("style.css"), publicURL("zonewiki.js"), publicURL("manifest.json"), publicURL("icon-192.png")} {
			code, body := ask("alice", "GET", path, partHeader(dest), nil)
			if _, plain := ask("alice", "GET", path, nil, nil); code != http.StatusOK || body == "" || body != plain {
				t.Errorf("%s as %s: %d, %d bytes", path, dest, code, len(body))
			}
		}
	}
}

// The refusal is the same for a space and a page that are there and that
// aren't, and to someone not signed in.
func TestAPartRefusedSaysNothingOfThePlace(t *testing.T) {
	t.Parallel()
	wk, ask := partWiki(t)
	h := web(wk).NewHandler()
	for _, path := range []string{"/groups/dev", "/groups/none", "/page/main/index", "/page/main/none", "/private/none", "/nowhere"} {
		code, body := ask("alice", "GET", path, partHeader("image"), nil)
		out := gatesDo(t, h, "GET", "localhost:5080", path, partHeader("image"), nil)
		if code != http.StatusForbidden || body != partRefused+"\n" || out.Code != code || out.Body.String() != body {
			t.Errorf("%s: %d %.80q; signed out %d %.80q", path, code, body, out.Code, out.Body)
		}
	}
}

// An image request for a space's address makes no home for it and commits
// nothing: a page's CSS could send one for a name it found in the reader's
// view, and the home, told as made by the reader, said so to its writer.
// Opened, the address makes the home.
func TestAnImageOfASpaceMakesNoHome(t *testing.T) {
	t.Parallel()
	_, ask := partWiki(t)
	told := func() bool { // what bob, the page's writer, reads in Changes
		t.Helper()
		code, body := ask("bob", "GET", "/changes", nil, nil)
		if code != http.StatusOK {
			t.Fatalf("Changes: %d %.200s", code, body)
		}
		return strings.Contains(body, "dev/index")
	}
	if code, _ := ask("alice", "GET", "/groups/dev", partHeader("image"), nil); code != http.StatusForbidden {
		t.Errorf("an image request of the space: %d", code)
	}
	if told() {
		t.Error("an image request made the space's home and committed it")
	}
	if code, body := ask("alice", "GET", "/groups/dev", partHeader("document"), nil); code != http.StatusFound {
		t.Errorf("the space opened: %d %s", code, body)
	}
	if !told() {
		t.Error("the space opened made no home: the test shows nothing")
	}
}

// An image request for a watched page isn't a look at it: its news stays
// on the reader's Updates until the page is opened.
func TestAnImageOfAPageLeavesItsNewsUnread(t *testing.T) {
	t.Parallel()
	wk, ask := partWiki(t)
	plans := "# Plans\n"
	wikitest.LandTexts(t, wk, "bob", "Add the plans", map[string]*string{"main/plans.md": &plans})
	wk.Shared.ChangeWatches("alice", func(w *shared.Watched) bool {
		w.Watch = map[string]int64{"main/plans": 1}
		return true
	})
	news := func() bool {
		t.Helper()
		_, body := ask("alice", "GET", "/updates", nil, nil)
		return strings.Contains(body, `href="/page/main/plans"`)
	}
	if !news() {
		t.Fatal("no news of the page to begin with")
	}
	ask("alice", "GET", "/page/main/plans", partHeader("image"), nil)
	if !news() {
		t.Error("an image request of the page marked its news read")
	}
	ask("alice", "GET", "/page/main/plans", partHeader("document"), nil)
	if news() {
		t.Error("the page opened left its news unread: the test shows nothing")
	}
}
