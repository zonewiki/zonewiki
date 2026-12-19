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
// or from no one's page, is its label alone. Under OneStore [[???]] keeps
// its missing link to /page/, as before.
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
		{renderFrom(place.SpaceStores, "spaces/x.md"), "[[x]]", `<span class="wikilink-refused">x</span>`},
		{place.FromNowhere(place.OneStore), "[[???]]", `<a href="/page/" class="wikilink wikilink-missing">???</a>`},
	}
	for _, c := range cases {
		got := sv.markdown(render.EscapeWikilinkPipes(c.in), &render.Env{Wikilink: sv.wikilinker(rq, slugs, c.f, "")}, true)
		if got != c.want {
			t.Errorf("%s from %+v:\n got %s\nwant %s", c.in, c.f, got, c.want)
		}
	}
}

// A missing link's page offered in the page's own folder is the link's
// name inside its space (M5): "x" for main/x, not main/x. Here the From
// (main's, handed in) and the marking page (alice's own) are of two
// layouts on purpose: only the name offered is asked.
func TestRenderLinksMissingLinkOffersTheNameInsideItsSpace(t *testing.T) {
	sv, rq := renderLinksWiki(t, nil)
	mine := layouttest.Own("alice", "x")
	got := sv.markdown("[[x]]", &render.Env{Wikilink: sv.wikilinker(rq, map[string]bool{mine: true}, renderLinksFrom(t, "main/p.md"), layouttest.Own("alice", "p"))}, true)
	if !strings.Contains(got, "wikilink-shared-new") || !strings.Contains(got, `href="/page/main/x?from=`) {
		t.Errorf("a missing main/x beside her own x: %s", got)
	}
}

// A page's sources resolve from the page (its space's x), and nothing in
// them is marked or carries the page as ?on=; a refused href in them has
// no target, as in the article.
func TestRenderLinksSourcesResolveFromTheirPage(t *testing.T) {
	sv, rq := renderLinksWiki(t, map[string]string{"x": "# X\n"})
	f := renderLinksFrom(t, "dev/notes/p.md")
	env := &render.Env{Refuses: hrefRefuser(place.SpaceStores, f)}
	got := sv.renderSourcesHTML(rq, []string{"[[x]]", "[out](../../main/x.md)", "[in](../y.md)"}, "", env, f)
	for _, want := range []string{`<a href="/page/dev/x" class="wikilink wikilink-missing">x</a>`, `<li>out</li>`, `<a href="../y.md">in</a>`} {
		if !strings.Contains(got, want) {
			t.Errorf("sources: no %s in\n%s", want, got)
		}
	}
}

// Under SpaceStores an href a browser takes as a page's, relative or
// "/page/…", that ResolveHref refuses from the page is refused; every
// other href stays (a scheme, an anchor, another of Zonewiki's paths, a
// page that names its space). Under OneStore nothing is refused.
func TestRenderLinksHrefRefuser(t *testing.T) {
	dev := hrefRefuser(place.SpaceStores, renderLinksFrom(t, "dev/notes/p.md"))
	for _, href := range []string{"../../main/x.md", "../../x", "./../../x?y#z", `..\..\main\x`, "%2e%2e/%2e%2e/x", "/page/nospace", "/page/dev/../main/x", "/page/spaces/x", ` ../../x`} {
		if !dev(href) {
			t.Errorf("%q from dev/notes/p: not refused", href)
		}
	}
	for _, href := range []string{"x.md", "../x.md", "./y", "x.md#a", "../x?y", "https://e.org/../../x", "mailto:a@b", "#s", "?q=1", "", "/uploads/dev/x.png", "//e.org/x", "/page/main/x", "/search?q=x", "\thttps://e.org"} {
		if dev(href) {
			t.Errorf("%q from dev/notes/p: refused", href)
		}
	}
	nowhere := hrefRefuser(place.SpaceStores, place.FromNowhere(place.SpaceStores))
	if !nowhere("x.md") || nowhere("/page/main/x") {
		t.Errorf("from no space: x.md %v, /page/main/x %v", nowhere("x.md"), nowhere("/page/main/x"))
	}
	if noOne := hrefRefuser(place.SpaceStores, renderFrom(place.SpaceStores, "spaces/x.md")); !noOne("x.md") {
		t.Errorf("from no one's page: x.md not refused")
	}
	if hrefRefuser(place.OneStore, place.FromNowhere(place.OneStore)) != nil {
		t.Errorf("OneStore: a refuser")
	}
}

// The page's frame says the layout to the client code only where it is
// SpaceStores: data-layout="spaces" on the body (nothing under OneStore:
// TestRenderLinksDecodedClimbIsRefusedAtTheDoors' page).
func TestRenderLinksLayoutInTheFrame(t *testing.T) {
	var b bytes.Buffer
	v := &hiddenView{}
	v.setShell(&pageShell{SpaceStores: true})
	if err := views["hidden.html"].ExecuteTemplate(&b, "layout", v); err != nil || !strings.Contains(b.String(), ` data-layout="spaces"`) {
		t.Errorf("SpaceStores: %v, data-layout %v", err, strings.Contains(b.String(), `data-layout="spaces"`))
	}
}

// A ".." the server decodes from "%2f" ("..%2f..%2fmain%2fx", one name
// to the browser and to ResolveHref) is refused at every door by a page's
// name (dotSegments: 400), never resolved to the page it would climb to.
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
	if code, body := do("GET", "/page/main/x"); code != http.StatusOK || strings.Contains(body, "data-layout") {
		t.Fatalf("GET /page/main/x: %d, data-layout under OneStore %v", code, strings.Contains(body, "data-layout"))
	}
	climb := layouttest.Space("dev", "notes") + "/..%2f..%2f..%2fmain%2fx"
	for _, door := range []string{"GET /page/", "GET /api/page-preview/", "GET /edit/", "GET /history/", "POST /edit/", "POST /api/save/",
		"POST /api/page-hash/", "POST /rename/", "POST /delete/", "POST /append/", "POST /api/toggle-checkbox/", "POST /tell/"} {
		method, prefix, _ := strings.Cut(door, " ")
		if code, _ := do(method, prefix+climb); code != http.StatusBadRequest {
			t.Errorf("%s%s: %d, want 400", door, climb, code)
		}
	}
}
