package web

import (
	"fmt"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// noSuchPageSaid: what noSuchPage says in the frame, as the template writes it.
const noSuchPageSaid = "There is no such page, or you can't see it."

// bareNotFound: http.NotFound's words.
const bareNotFound = "404 page not found\n"

// noSuchPageAsk: a wiki, public to edit, with the space orchard of alice
// alone, the space pantry of the viewer carol, which has no home yet, a
// private page and a noshare folder of the main space, and what asks it as
// "alice", "bob" (the main space alone), either ", sharing", "carol", or ""
// (a visitor), with a header's name and value besides.
func noSuchPageAsk(t *testing.T) (*wiki.Wiki, func(who, method, target string, header ...string) *httptest.ResponseRecorder) {
	t.Helper()
	wk := wikitest.New(t, map[string]string{"main/index": "# M\n", "main/secret/pear": "# Pear\n", "main/open/plum": "# Plum\n",
		"orchard/beds/quince": "# Quince\n", "~/alice/home/beds/quince": "# Diary\n"})
	wikitest.WithGroups(t, wk, nil, "alice:orchard", "bob", "carol:pantry")
	wk.Store.Settings().Users["carol"].Role = people.RoleViewer
	storetest.GitOn(t, wk.Store, "main", "orchard", "~/alice/home")
	wk.Store.Cfg.Public = store.PublicEdit
	h := web(wk).NewHandler()
	cookies := map[string]string{}
	for _, name := range []string{"alice", "bob", "carol"} {
		cookies[name] = gateSession(t, wk, name).String()
		cookies[name+", sharing"] = cookies[name] + "; zone-sharing=1"
	}
	return wk, func(who, method, target string, header ...string) *httptest.ResponseRecorder {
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

// noSuchPageAs: the answer w to who's GET of address, whole, with ASKED for
// the address in a visitor's Sign in, which must come back to it, and
// nowhere else.
func noSuchPageAs(t *testing.T, who, address string, w *httptest.ResponseRecorder) string {
	t.Helper()
	said, signIn := fmt.Sprint(w.Code, w.Header(), w.Body), `href="/login?next=`+url.QueryEscape(address)+`"`
	if strings.Contains(said, signIn) != (who == "") {
		t.Errorf("%q, %s: a Sign in that comes back is %v", who, address, who != "")
	}
	return strings.ReplaceAll(said, signIn, `href="ASKED"`)
}

// A page, a folder and a space someone may not see answer, at each address
// the browser opens, byte for byte as ones that never were, in the frame
// of their own pages, and as any other of these addresses does: nothing in
// the answer goes by the address but where a visitor's Sign in comes back
// to (noSuchPageAs).
func TestNoSuchPageIsOneAnswer(t *testing.T) {
	t.Parallel()
	_, ask := noSuchPageAsk(t)
	const quince, never = "orchard/beds/quince", "orcharx/beds/quincx"
	pageDoors := func(slug string) []string {
		return []string{"/page/" + slug, "/page/" + slug + ".md", "/page/" + slug + "?on=main/index", "/edit/" + slug, "/edit/" + slug + "?section=1",
			"/history/" + slug, "/revision/" + slug + "/1234567", "/diff/" + slug + "/1234567"}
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
		"alice": {"/folder/orchard/none", "/folder/~/alice/home/none", "/folder/main/none", "/page/nowhere/x", "/history/orchard/none",
			// An address without a version, versions her page doesn't have,
			// and a name no page may have.
			"/revision/orchard", "/diff/orchard", "/revision/" + quince + "/1234567", "/diff/" + quince + "/1234567", "/diff-uncommitted/orchard/_drafts/x"},
		"carol":          {"/groups/pantry", "/groups/orchard", "/private", "/page/nowhere/x"},
		"alice, sharing": {"/folder/orchard/none", "/folder/main/none", "/folder/main/secret", "/page/nowhere/x", "/history/orchard/none"},
	} {
		first := ask(who, "GET", addresses[0])
		want := noSuchPageAs(t, who, addresses[0], first)
		body := want
		if first.Code != http.StatusNotFound || !strings.Contains(body, noSuchPageSaid) || !strings.Contains(body, `<a href="/">`) {
			t.Errorf("%q, %s: %d %.300q", who, addresses[0], first.Code, body)
		}
		if signedIn := strings.Contains(body, `href="/notes"`); signedIn != (who != "" && who != "carol") {
			t.Errorf("%q: the sidebar of who writes is %v", who, signedIn)
		}
		if spaces := strings.Contains(body, "orchard"); spaces != strings.HasPrefix(who, "alice") {
			t.Errorf("%q: orchard named is %v", who, spaces)
		}
		for _, address := range addresses {
			for _, header := range [][]string{nil, {"Sec-Fetch-Dest", "document"}} {
				w := ask(who, "GET", address, header...)
				if got := noSuchPageAs(t, who, address, w); got != want {
					t.Errorf("%q, %s, %v answers\n%.2000s\nnot as %s\n%.2000s", who, address, header, got, addresses[0], want)
				}
			}
		}
	}
}

// Whoever reads the answer's text gets the bare one: a script's fetch, the
// API and a change.
func TestNoSuchPageIsBareToAScript(t *testing.T) {
	t.Parallel()
	_, ask := noSuchPageAsk(t)
	for _, slug := range []string{"orchard/beds/quince", "orcharx/beds/quince"} {
		for _, door := range []string{"GET /page/", "GET /edit/", "GET /history/", "GET /folder/", "GET /api/page-preview/", "POST /api/page-hash/", "POST /api/save/", "POST /rename/", "POST /delete/"} {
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

// On a wiki without a history the addresses of a page's past answer so too,
// for a page that is there as for none.
func TestNoSuchPageWithoutAHistory(t *testing.T) {
	t.Parallel()
	wk, ask := noSuchPageAsk(t)
	wk.Store.Cfg.Caps.History = false
	want := ask("alice", "GET", "/page/nowhere/x").Body.String()
	for _, slug := range []string{"orchard/beds/quince", "orchard/none", "nowhere/x"} {
		for _, address := range []string{"/history/" + slug, "/revision/" + slug + "/1234567", "/diff/" + slug + "/1234567", "/diff-uncommitted/" + slug} {
			if w := ask("alice", "GET", address); w.Code != http.StatusNotFound || w.Body.String() != want || !strings.Contains(want, noSuchPageSaid) {
				t.Errorf("%s: %d %.300q", address, w.Code, w.Body)
			}
		}
	}
}

// Where the frame can't be drawn no such page is the bare 404, for a page
// there and for none, never the 500 of any other view. Not parallel: it
// breaks the template all share.
func TestNoSuchPageUndrawnIsBare(t *testing.T) {
	wk, ask := noSuchPageAsk(t)
	kept := templates
	t.Cleanup(func() { templates = kept })
	templates = template.Must(template.New("").Parse(
		`{{define "layout"}}top{{.Shell.Part "body" .}}{{end}}{{define "nosuchpage.html/body"}}half{{.NoSuchField}}{{end}}`))
	for _, address := range []string{"/page/orchard/beds/quince", "/page/orcharx/beds/quince", "/folder/orchard", "/groups/orcharx"} {
		if w := ask("bob", "GET", address); w.Code != http.StatusNotFound || w.Body.String() != bareNotFound {
			t.Errorf("%s undrawn: %d %q", address, w.Code, w.Body)
		}
	}
	sv, w := web(wk), httptest.NewRecorder()
	sv.page(w, sv.newReq(httptest.NewRequest("GET", "/", nil)), http.StatusOK, "nosuchpage.html", "x", shell{}, &hiddenView{})
	if w.Code != http.StatusInternalServerError {
		t.Errorf("another view undrawn: %d", w.Code)
	}
}
