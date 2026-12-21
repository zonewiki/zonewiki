package web

// A render's links resolve through place/links.go from a From of the
// text's page (design-6b, 6b2a): wikilinks, their missing links, the
// sources, and the hrefs a browser would take out of the space. Under
// SpaceStores only where the From is handed in: no access answer of that
// layout is asked here (6b5).

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/render"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// renderLinksFrom: FromPage of rel under SpaceStores, failing the test
// where it is no one's.
func renderLinksFrom(t *testing.T, rel string) place.From {
	t.Helper()
	f, ok := place.FromPage(place.SpaceStores, rel)
	if !ok {
		t.Fatalf("FromPage(SpaceStores, %q): no one's", rel)
	}
	return f
}

// renderLinksWiki: a wiki whose alice is in dev, and a request of hers.
func renderLinksWiki(t *testing.T, pages map[string]string) (*Server, *shared.Req) {
	t.Helper()
	wk := wikitest.New(t, pages)
	wikitest.WithGroups(t, wk, nil, "alice:dev")
	return web(wk), &shared.Req{User: asker.User("alice")}
}

// Under SpaceStores a wikilink resolves from its page's space: a bare one
// in it ([[../x]] a name there, never a climb), a "/"-led one in the
// space it names; one that names no space, or a bare one from no space
// or from no one's page, is its label alone.
func TestRenderLinksWikilinksResolveFromTheHandedFrom(t *testing.T) {
	sv, rq := renderLinksWiki(t, nil)
	slugs := map[string]bool{"dev/x": true, "main/y": true, "dev/Odd Name": true}
	dev := renderLinksFrom(t, "dev/notes/p.md")
	cases := []struct {
		f        place.From
		in, want string
	}{
		{dev, "[[x]]", `<a href="/page/dev/x" class="wikilink">x</a>`},
		{dev, "[[../x]]", `<a href="/page/dev/x" class="wikilink">../x</a>`},
		{dev, "[[Odd Name]]", `<a href="/page/dev/Odd%20Name" class="wikilink">Odd Name</a>`},
		{dev, "[[/Main/y|y]]", `<a href="/page/main/y" class="wikilink">y</a>`},
		{dev, "[[z]]", `<a href="/page/dev/z" class="wikilink wikilink-missing">z</a>`},
		{dev, "[[/spaces/y|y]]", `<span class="wikilink-refused">y</span>`},
		{dev, "[[/~/alice/y|y]]", `<span class="wikilink-refused">y</span>`},
		{dev, "[[???]]", `<span class="wikilink-refused">???</span>`},
		{place.FromNowhere(place.SpaceStores), "[[x]]", `<span class="wikilink-refused">x</span>`},
		{place.FromNowhere(place.SpaceStores), "[[/dev/x]]", `<a href="/page/dev/x" class="wikilink">/dev/x</a>`},
		{renderFrom(place.SpaceStores, RenderOpts{Rel: "spaces/x.md"}), "[[x]]", `<span class="wikilink-refused">x</span>`},
	}
	for _, c := range cases {
		got := sv.markdown(nil, render.EscapeWikilinkPipes(c.in), &render.Env{Wikilink: sv.wikilinker(rq, slugs, c.f, "")}, true)
		if got != c.want {
			t.Errorf("%s from %+v:\n got %s\nwant %s", c.in, c.f, got, c.want)
		}
	}
}

// Under OneStore [[???]] keeps its missing link to /page/, as before. Its
// subject is the wiki kept whole: not converted to a repository per space
// (onestore-tests.md), so it fails on New's split wiki.
func TestRenderLinksOneStoreMissingLinkKeepsItsPage(t *testing.T) {
	sv, rq := renderLinksWiki(t, nil)
	f := place.FromNowhere(place.OneStore)
	want := `<a href="/page/" class="wikilink wikilink-missing">???</a>`
	if got := sv.markdown(nil, "[[???]]", &render.Env{Wikilink: sv.wikilinker(rq, nil, f, "")}, true); got != want {
		t.Errorf("[[???]] from %+v:\n got %s\nwant %s", f, got, want)
	}
}

// A missing link's page offered in the page's own folder is the link's
// name inside its space (M5): "x" for main/x, not main/x. Here the From
// (main's, handed in) and the marking page (alice's own) are of two
// layouts on purpose: only the name offered is asked.
func TestRenderLinksMissingLinkOffersTheNameInsideItsSpace(t *testing.T) {
	sv, rq := renderLinksWiki(t, nil)
	mine := layouttest.Own("alice", "x")
	got := sv.markdown(nil, "[[x]]", &render.Env{Wikilink: sv.wikilinker(rq, map[string]bool{mine: true}, renderLinksFrom(t, "main/p.md"), layouttest.Own("alice", "p"))}, true)
	if !strings.Contains(got, "wikilink-shared-new") || !strings.Contains(got, `href="/page/main/x?from=`) {
		t.Errorf("a missing main/x beside her own x: %s", got)
	}
}

// A page's sources resolve from the page (its space's x), and nothing in
// them is marked or carries the page as ?on=; a refused href in them has
// no target, as in the article.
func TestRenderLinksSourcesResolveFromTheirPage(t *testing.T) {
	sv, rq := renderLinksWiki(t, map[string]string{"main/x": "# X\n"})
	f := renderLinksFrom(t, "dev/notes/p.md")
	env := &render.Env{Refuses: func(h string) bool { return place.RefusesHref(f, h) }}
	got := sv.renderSourcesHTML(rq, []string{"[[x]]", "[out](../../main/x.md)", "[in](../y.md)"}, "", env, f)
	for _, want := range []string{`<a href="/page/dev/x" class="wikilink wikilink-missing">x</a>`, `<li>out</li>`, `<a href="../y.md">in</a>`} {
		if !strings.Contains(got, want) {
			t.Errorf("sources: no %s in\n%s", want, got)
		}
	}
}

// renderFrom: the From of o's page's file (Rel) over its name (Page),
// else of Folder's space at its top, else FromNowhere; the zero From for
// a page or a folder no one's under SpaceStores.
func TestRenderLinksRenderFrom(t *testing.T) {
	t.Parallel()
	ss := place.SpaceStores
	cases := []struct {
		o    RenderOpts
		want place.From
	}{
		{RenderOpts{Rel: "dev/notes/p.md", Page: "main/q"}, renderLinksFrom(t, "dev/notes/p.md")},
		{RenderOpts{Page: "main/q"}, renderLinksFrom(t, "main/q")},
		{RenderOpts{Folder: "dev/imp"}, place.FromSpace(ss, "dev")},
		{RenderOpts{}, place.FromNowhere(ss)},
		{RenderOpts{Rel: "spaces/x.md"}, place.From{}},
		{RenderOpts{Folder: "spaces"}, place.From{}},
	}
	for _, c := range cases {
		if got := renderFrom(ss, c.o); got != c.want {
			t.Errorf("renderFrom(SpaceStores, %+v) = %+v; want %+v", c.o, got, c.want)
		}
	}
	if got, want := renderFrom(place.OneStore, RenderOpts{Folder: "dev/imp"}), place.FromNowhere(place.OneStore); got != want {
		t.Errorf("renderFrom(OneStore, Folder) = %+v; want %+v", got, want)
	}
}

// renderMd from a From handed in (renderMdFrom), under SpaceStores: the
// text's wikilinks resolve from it and refused hrefs (a markdown link's,
// a raw HTML one's) have no target; from a page no one's (the zero From)
// every page's href is refused, though the From says OneStore.
func TestRenderLinksUnderSpaceStores(t *testing.T) {
	sv, rq := renderLinksWiki(t, nil)
	text := "[[x]] [out](../../main/x.md) <a href=\"../../main/y\">raw</a> [in](../z.md)\n"
	got := sv.renderMdFrom(rq, text, RenderOpts{Page: "main/q"}, renderLinksFrom(t, "dev/notes/p.md"))
	for _, want := range []string{`href="/page/dev/x?on=main%2Fq"`, `out`, `>raw</a>`, `href="../z.md"`} {
		if !strings.Contains(got, want) {
			t.Errorf("from dev/notes/p: no %s in\n%s", want, got)
		}
	}
	if strings.Contains(got, "main/x") || strings.Contains(got, "main/y") {
		t.Errorf("from dev/notes/p: a refused href rendered:\n%s", got)
	}
	nobody := renderFrom(place.SpaceStores, RenderOpts{Rel: "spaces/x.md"})
	if got := sv.renderMdFrom(rq, "[[x]] [in](z.md)\n", RenderOpts{}, nobody); !strings.Contains(got, "wikilink-refused") || strings.Contains(got, "z.md") {
		t.Errorf("a page no one's: %s", got)
	}
}

// The page's frame says the layout to the client code only where it is
// SpaceStores: data-layout="spaces" on the body, nothing under OneStore.
func TestRenderLinksLayoutInTheFrame(t *testing.T) {
	for _, spaced := range []bool{true, false} {
		var b bytes.Buffer
		v := &hiddenView{}
		v.setShell(&pageShell{SpaceStores: spaced})
		if err := views["hidden.html"].ExecuteTemplate(&b, "layout", v); err != nil || strings.Contains(b.String(), ` data-layout="spaces"`) != spaced {
			t.Errorf("SpaceStores %v: %v, data-layout %v", spaced, err, strings.Contains(b.String(), `data-layout="spaces"`))
		}
	}
}

// A ".." the server decodes from "%2f" ("..%2f..%2fmain%2fx", one name
// to the browser and to ResolveHref) is refused before routing
// (dotSegments: 400), never resolved to the page it would climb to: here
// at the doors by a page's name, a folder's or a revision's path. The
// query's slugs (?on=, ?from=) are not checked here.
func TestRenderLinksDecodedClimbIsRefusedAtTheDoors(t *testing.T) {
	wk := wikitest.New(t, map[string]string{layouttest.Space("dev", "notes/p"): "# P\n", "main/x": "# X\n"})
	wikitest.WithGroups(t, wk, nil, "alice:dev")
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	srv := httptest.NewServer(web(wk).NewHandler())
	defer srv.Close()
	do := func(method, path string) (int, string) {
		t.Helper()
		w := httptest.NewRecorder()
		web(wk).setSession(w, httptest.NewRequest("GET", "/", nil), "alice")
		req, _ := http.NewRequest(method, srv.URL+path, nil)
		req.Host = "localhost:5000" // the Host check's
		req.Header.Set("Origin", "http://localhost:5000")
		req.AddCookie(w.Result().Cookies()[0])
		client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	if code, body := do("GET", "/page/main/x"); code != http.StatusOK || !strings.Contains(body, `data-layout="spaces"`) {
		t.Fatalf("GET /page/main/x: %d, data-layout %v", code, strings.Contains(body, `data-layout="spaces"`))
	}
	climb := layouttest.Space("dev", "notes") + "/..%2f..%2f..%2fmain%2fx"
	for _, door := range []string{"GET /page/", "GET /api/page-preview/", "GET /edit/", "GET /history/", "POST /edit/", "POST /api/save/",
		"POST /api/page-hash/", "POST /rename/", "POST /delete/", "POST /append/", "POST /api/toggle-checkbox/", "POST /tell/",
		"POST /promote/", "GET /diff-uncommitted/", "GET /folder/", "POST /move-folder/", "GET /revision/", "GET /diff/", "POST /restore/"} {
		method, prefix, _ := strings.Cut(door, " ")
		if code, body := do(method, prefix+climb); code != http.StatusBadRequest || !strings.Contains(body, "Bad Request") {
			t.Errorf("%s%s: %d, want 400", door, climb, code)
		}
	}
}
