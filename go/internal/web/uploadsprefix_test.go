package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// uploadsPrefixWiki: alice in dev, bob in nothing but the main space,
// each with an MCP token ("alices-token", "bobs-token"), and an upload in
// the main space (of every name used, so a fallback to it shows), alice's
// personal space and dev; its handler.
func uploadsPrefixWiki(t *testing.T) (*wiki.Wiki, http.Handler) {
	t.Helper()
	// dev's store and alice's made first, so the files put there are theirs
	wk := wikitest.New(t, map[string]string{"dev/x": "# X\n", "~/alice/home/x": "# X\n"})
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	s := wk.Store.Settings()
	s.Users["alice"].MCPToken, s.Users["bob"].MCPToken = people.HashToken("alices-token"), people.HashToken("bobs-token")
	for rel, text := range map[string]string{
		layouttest.Uploads(layouttest.Main, "m.png"): "the main space's", layouttest.Uploads(layouttest.Own("alice"), "a.png"): "hers",
		// Of the names of the others' too: an address read as the main
		// space's would serve these.
		layouttest.Uploads(layouttest.Main, "a.png"): "the main space's a", layouttest.Uploads(layouttest.Main, "d.png"): "the main space's d",
		layouttest.Uploads(layouttest.Space("dev"), "d.png"): "the group's",
	} {
		wikitest.ByHand(t, wk, rel, &text)
	}
	return wk, web(wk).NewHandler()
}

// uploadsPrefixGet: GET path as user (a session; "" none) with header.
func uploadsPrefixGet(t *testing.T, wk *wiki.Wiki, h http.Handler, user, path string, header http.Header) *httptest.ResponseRecorder {
	t.Helper()
	return editorChoiceDo(t, wk, h, user, "GET", path, nil, header)
}

// The assistants' door (tokenForFiles) is the routes' own parser: every
// form of an upload's address takes the bearer token, old and new, and
// nothing that only looks like one.
func TestUploadsPrefixBearerTakesEveryFormOfAnUpload(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]bool{
		"/uploads/main/a.png": true, "/uploads/dev/a.png": true, "/uploads/~alice/a.png": true,
		"/uploads/~alice/journal/a.png": true, "/uploads/_tasks/0123abcd/a.png": true,
		"/uploads/_tasks/0123abcd@dev/a.png": true, "/uploads/_tasks/0123abcd@~/alice/home/a.png": true, "/uploads/_tasks/0123abcd/dev/a.png": false,
		"/_assets/a.png": true, "/spaces/dev/_assets/a.png": true, "/spaces/~alice/journal/_assets/a.png": true,
		"/_tasks/files/0123abcd/_assets/a.png": true,
		"/uploads/main/x/a.png":                false, "/uploads/a.png": false, "/uploads/dev/x/a.png": false,
		"/page/uploads/main/a.png": false, "/api/pages": false, "/mcp": false,
	} {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Authorization", "Bearer x")
		if got := tokenForFiles(r); got != want {
			t.Errorf("GET %s: %v", path, got)
		}
		r.Header.Del("Authorization")
		if tokenForFiles(r) {
			t.Errorf("GET %s without a token", path)
		}
	}
}

// /uploads/<space>/<file> answers an assistant's token as its user: what
// they see is served, and another's space, one that isn't there and a
// file that isn't there are the same 404.
func TestUploadsPrefixServesATokenAsItsUser(t *testing.T) {
	t.Parallel()
	wk, h := uploadsPrefixWiki(t)
	token := func(who string) http.Header { return http.Header{"Authorization": {"Bearer " + who + "-token"}} }
	for _, c := range []struct{ who, path, want string }{
		{"alices", "/uploads/~alice/a.png", "hers"},
		{"alices", "/uploads/dev/d.png", "the group's"},
		{"alices", "/uploads/main/m.png", "the main space's"},
		{"bobs", "/uploads/main/m.png", "the main space's"},
	} {
		if w := uploadsPrefixGet(t, wk, h, "", c.path, token(c.who)); w.Code != http.StatusOK || w.Body.String() != c.want {
			t.Errorf("%s GET %s: %d %q", c.who, c.path, w.Code, w.Body.String())
		}
	}
	none := uploadsPrefixGet(t, wk, h, "", "/uploads/dev/nothere.png", token("bobs"))
	for _, path := range []string{"/uploads/~alice/a.png", "/uploads/dev/d.png", "/uploads/~ghost/a.png", "/uploads/nospace/d.png"} {
		w := uploadsPrefixGet(t, wk, h, "", path, token("bobs"))
		if w.Code != http.StatusNotFound || w.Body.String() != none.Body.String() || w.Header().Get("Content-Type") != none.Header().Get("Content-Type") {
			t.Errorf("bobs GET %s: %d %q, not as for no file", path, w.Code, w.Body.String())
		}
	}
}

// A connection given fewer places than its user is answered as her
// narrowed self: alice's, given dev alone, reads dev's uploads, and the
// main space's and her own as files that aren't there.
func TestUploadsPrefixServesANarrowedConnectionItsPlacesAlone(t *testing.T) {
	t.Parallel()
	wk, h := uploadsPrefixWiki(t)
	only := []string{"dev"}
	tokens, _, err := wk.Access.NewGrant("alice", "Claude", "", "claude.ai", access.Less{NoPrivate: true, Spaces: &only}, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	bearer := http.Header{"Authorization": {"Bearer " + tokens.Access}}
	if w := uploadsPrefixGet(t, wk, h, "", "/uploads/dev/d.png", bearer); w.Code != http.StatusOK || w.Body.String() != "the group's" {
		t.Errorf("its space: %d %q", w.Code, w.Body.String())
	}
	none := uploadsPrefixGet(t, wk, h, "", "/uploads/dev/nothere.png", bearer)
	for _, path := range []string{"/uploads/main/m.png", "/uploads/~alice/a.png", "/_assets/m.png"} {
		w := uploadsPrefixGet(t, wk, h, "", path, bearer)
		if w.Code != http.StatusNotFound || w.Body.String() != none.Body.String() || w.Header().Get("Content-Type") != none.Header().Get("Content-Type") {
			t.Errorf("GET %s: %d %q, not as for no file", path, w.Code, w.Body.String())
		}
	}
}

// A signed-in outsider is answered as for a file that isn't there, and
// a space they aren't in as one there is none of. A public wiki's
// visitor reaches the main space's uploads under /uploads/main/ and no
// other space's route: those send to the login page, as without the
// setting every upload does.
func TestUploadsPrefixAnswersAnOutsiderAsForNone(t *testing.T) {
	t.Parallel()
	wk, h := uploadsPrefixWiki(t)
	none := uploadsPrefixGet(t, wk, h, "bob", "/uploads/main/nothere.png", nil)
	if none.Code != http.StatusNotFound {
		t.Fatalf("no file: %d", none.Code)
	}
	for _, path := range []string{"/uploads/~alice/a.png", "/uploads/dev/d.png", "/uploads/dev/nothere.png", "/uploads/nospace/d.png",
		"/uploads/~ghost/a.png", "/uploads/main/dev/d.png", "/uploads/_tasks/0123abcd/a.png"} {
		w := uploadsPrefixGet(t, wk, h, "bob", path, nil)
		if w.Code != none.Code || w.Body.String() != none.Body.String() {
			t.Errorf("bob GET %s: %d %q", path, w.Code, w.Body.String())
		}
	}
	if w := uploadsPrefixGet(t, wk, h, "bob", "/uploads/main/m.png", nil); w.Code != http.StatusOK || w.Body.String() != "the main space's" {
		t.Errorf("bob's main space: %d %q", w.Code, w.Body.String())
	}
	toLogin := func(w *httptest.ResponseRecorder) bool {
		return w.Code == http.StatusFound && strings.HasPrefix(w.Header().Get("Location"), "/login")
	}
	for _, public := range []string{"", store.PublicView, store.PublicEdit} {
		wk.Store.Cfg.Public = public
		w := uploadsPrefixGet(t, wk, h, "", "/uploads/main/m.png", nil)
		if public == "" && !toLogin(w) || public != "" && (w.Code != http.StatusOK || w.Body.String() != "the main space's") {
			t.Errorf("public %q, the main space's: %d %q", public, w.Code, w.Body.String())
		}
		for _, path := range []string{"/uploads/dev/d.png", "/uploads/~alice/a.png", "/uploads/main/x/m.png", "/uploads/m.png"} {
			if w := uploadsPrefixGet(t, wk, h, "", path, nil); !toLogin(w) {
				t.Errorf("public %q, a visitor GET %s: %d", public, path, w.Code)
			}
		}
	}
}
