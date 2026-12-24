package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// noSuchPageSaid: what noSuchPage says in the frame, as the template writes it.
const noSuchPageSaid = "There is no such page, or you can't see it."

// bareNotFound: http.NotFound's words.
const bareNotFound = "404 page not found\n"

// noSuchPageAsk: a wiki, public to edit, with the space orchard of alice
// alone, a private page and a noshare folder of the main space, and what
// asks it as "alice", "bob" (the main space alone), either ", sharing",
// or "" (a visitor), with a header's name and value besides.
func noSuchPageAsk(t *testing.T) func(who, method, target string, header ...string) *httptest.ResponseRecorder {
	t.Helper()
	wk := wikitest.New(t, map[string]string{"main/index": "# M\n", "main/secret/pear": "# Pear\n", "main/open/plum": "# Plum\n",
		"orchard/beds/quince": "# Quince\n", "~/alice/home/beds/quince": "# Diary\n"})
	wikitest.WithGroups(t, wk, nil, "alice:orchard", "bob")
	storetest.GitOn(t, wk.Store, "main", "orchard", "~/alice/home")
	wk.Store.Cfg.Public = store.PublicEdit
	h := web(wk).NewHandler()
	cookies := map[string]string{}
	for _, name := range []string{"alice", "bob"} {
		cookies[name] = gateSession(t, wk, name).String()
		cookies[name+", sharing"] = cookies[name] + "; zone-sharing=1"
	}
	return func(who, method, target string, header ...string) *httptest.ResponseRecorder {
		t.Helper()
		hd := http.Header{}
		if c := cookies[who]; c != "" {
			hd.Set("Cookie", c)
		}
		for i := 0; i+1 < len(header); i += 2 {
			hd.Set(header[i], header[i+1])
		}
		var form url.Values
		if method == "POST" {
			form = url.Values{"content": {"# X\n"}, "new_name": {"y"}}
		}
		return gatesDo(t, h, method, "localhost:5000", target, hd, form)
	}
}

// A page, a folder and a space someone may not see answer, at each address
// the browser opens, byte for byte as ones that never were, in the frame
// of their own pages, and as any other of these addresses does: nothing in
// the answer goes by the address.
func TestNoSuchPageIsOneAnswer(t *testing.T) {
	ask := noSuchPageAsk(t)
	const quince, never = "orchard/beds/quince", "orcharx/beds/quincx"
	pageDoors := func(slug string) []string {
		return []string{"/page/" + slug, "/page/" + slug + ".md", "/page/" + slug + "?on=main/index", "/edit/" + slug, "/edit/" + slug + "?section=1",
			"/history/" + slug, "/revision/" + slug + "/1a2b3c4", "/diff/" + slug + "/1a2b3c4"}
	}
	folders := []string{"/folder/orchard/beds", "/folder/orchard", "/folder/orcharx/beds", "/folder/orcharx", "/folder/main/none", "/folder/~/alice/home/beds", "/folder/~/alicx/home/beds"}
	visitors := append(append(append(pageDoors(quince), pageDoors(never)...), pageDoors("~/alice/home/beds/quince")...), folders...)
	users := append([]string{"/diff-uncommitted/" + quince, "/diff-uncommitted/" + never, "/diff-uncommitted/main/none",
		"/groups/orchard", "/groups/orcharx", "/private/orchard", "/private/orcharx"}, visitors...)
	for who, addresses := range map[string][]string{
		"bob": users, "": visitors,
		"bob, sharing": append([]string{"/folder/main/secret"}, users...),
		// alice's own places: her sidebar opens none of them for a folder
		// that isn't there, nor tells of one that sharing mode hides.
		"alice":          {"/folder/orchard/none", "/folder/~/alice/home/none", "/folder/main/none", "/page/nowhere/x", "/history/orchard/none"},
		"alice, sharing": {"/folder/orchard/none", "/folder/main/none", "/folder/main/secret", "/page/nowhere/x", "/history/orchard/none"},
	} {
		first := ask(who, "GET", addresses[0])
		body, want := first.Body.String(), fmt.Sprint(first.Code, first.Header(), first.Body)
		if first.Code != http.StatusNotFound || !strings.Contains(body, noSuchPageSaid) || !strings.Contains(body, `<a href="/">`) {
			t.Errorf("%q, %s: %d %.300q", who, addresses[0], first.Code, body)
		}
		if signedIn := strings.Contains(body, `href="/notes"`); signedIn != (who != "") {
			t.Errorf("%q: the sidebar of a user is %v", who, signedIn)
		}
		if spaces := strings.Contains(body, "orchard"); spaces != (who == "alice") {
			t.Errorf("%q: orchard named is %v", who, spaces)
		}
		for _, address := range addresses {
			for _, header := range [][]string{nil, {"Sec-Fetch-Dest", "document"}} {
				w := ask(who, "GET", address, header...)
				if got := fmt.Sprint(w.Code, w.Header(), w.Body); got != want {
					t.Errorf("%q, %s, %v answers\n%.2000s\nnot as %s\n%.2000s", who, address, header, got, addresses[0], want)
				}
			}
		}
	}
}

// Whoever reads the answer's text gets the bare one: a script's fetch, the
// API and a change.
func TestNoSuchPageIsBareToAScript(t *testing.T) {
	ask := noSuchPageAsk(t)
	for _, slug := range []string{"orchard/beds/quince", "orcharx/beds/quince"} {
		for _, door := range []string{"GET /page/", "GET /edit/", "GET /history/", "GET /folder/", "GET /api/page-preview/", "POST /api/page-hash/", "POST /edit/", "POST /rename/", "POST /delete/"} {
			method, path, _ := strings.Cut(door, " ")
			w := ask("bob", method, path+slug, "Sec-Fetch-Dest", "empty")
			if w.Code != http.StatusNotFound || w.Body.String() != bareNotFound {
				t.Errorf("%s%s to a script: %d %.200q", door, slug, w.Code, w.Body)
			}
			if method == "GET" && !strings.HasPrefix(path, "/api/") {
				continue
			}
			if w := ask("bob", method, path+slug); w.Code != http.StatusNotFound || w.Body.String() != bareNotFound {
				t.Errorf("%s%s: %d %.200q", door, slug, w.Code, w.Body)
			}
		}
	}
}

// undrawnView: a view whose template fails, as its shell is missing.
type undrawnView struct{ hiddenView }

func (*undrawnView) setShell(*pageShell) {}

// A frame that can't be drawn answers as its caller says, not with a 500.
func TestAFrameUndrawnIsTheBareAnswer(t *testing.T) {
	sv, w := web(wikitest.New(t, nil)), httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/page/main/x", nil)
	rq := sv.newReq(r)
	sv.page(w, rq, http.StatusNotFound, "nosuchpage.html", "x", shell{undrawn: func() { http.NotFound(w, r) }}, &undrawnView{})
	if w.Code != http.StatusNotFound || w.Body.String() != bareNotFound {
		t.Errorf("undrawn: %d %q", w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	if sv.page(w, rq, http.StatusOK, "hidden.html", "x", shell{}, &undrawnView{}); w.Code != http.StatusInternalServerError {
		t.Errorf("another view undrawn: %d", w.Code)
	}
}
