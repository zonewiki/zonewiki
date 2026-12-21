package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// A deleted file whose versions the history gives no one (old layout:
// one store, onestore-tests.md T01) (ſpaces/, a
// spelling of spaces/ no name check finds, though dev's on disk): carol, in
// dev, reads nothing of it in Deleted Pages nor at its address, whose
// prompt answers as for a name that never had a page (docs/spec/navigation.md,
// Deleted Pages).
func TestADeletedPageTheHistoryGivesNoOneShowsNoTitle(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "carol:dev")
	storetest.GitOn(t, wk.Store)
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	hushed := "# Hushedtitle\n\nKept from everyone.\n"
	wikitest.LandTexts(t, wk, "alice", "Create a page", map[string]*string{"ſpaces/dev/p.md": &hushed})
	wikitest.LandTexts(t, wk, "alice", "Delete a page", map[string]*string{"ſpaces/dev/p.md": nil})
	srv := httptest.NewServer(web(wk).NewHandler())
	defer srv.Close()
	get := func(path string) (int, string, string) {
		t.Helper()
		w := httptest.NewRecorder()
		web(wk).setSession(w, httptest.NewRequest("GET", "/", nil), "carol")
		req, _ := http.NewRequest("GET", srv.URL+path, nil)
		req.Host = "localhost:5000"
		req.AddCookie(w.Result().Cookies()[0])
		client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, resp.Header.Get("Location"), string(body)
	}
	if _, _, body := get("/page/_deleted"); strings.Contains(body, "Hushedtitle") || strings.Contains(body, "dev/p") {
		t.Error("carol's Deleted Pages lists the page")
	}
	code, to, body := get("/page/ſpaces/dev/p")
	never, neverTo, _ := get("/page/ſpaces/dev/q")
	if strings.Contains(body, "Hushedtitle") || code != never || strings.Replace(to, "/p", "/q", 1) != neverTo {
		t.Errorf("carol at the page's address: %d %q, at a name never had: %d %q", code, to, never, neverTo)
	}
}

// deletedTitleGet: what who is answered at path, a redirect not followed:
// the status, its Location and the body.
func deletedTitleGet(t *testing.T, wk *wiki.Wiki, srv *httptest.Server, who, path string) (int, string, string) {
	t.Helper()
	w := httptest.NewRecorder()
	web(wk).setSession(w, httptest.NewRequest("GET", "/", nil), who)
	req, _ := http.NewRequest("GET", srv.URL+path, nil)
	req.Host = "localhost:5000"
	req.AddCookie(w.Result().Cookies()[0])
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header.Get("Location"), string(body)
}

// On stores per space, a page deleted in a space carol isn't in (ops;
// she is in dev) is absent from her Deleted Pages, and its address
// answers her exactly as a name that never had a page there; alice, in
// ops, has it listed (docs/spec/navigation.md, Deleted Pages).
func TestADeletedPageOfASpaceCarolIsntInShowsHerNoTitle(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev,ops", "carol:dev")
	storetest.GitOn(t, wk.Store, "dev", "ops")
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	hushed := "# Hushedtitle\n\nKept from carol.\n"
	p := layouttest.Space("ops", "p.md")
	wikitest.LandTexts(t, wk, "alice", "Create a page", map[string]*string{p: &hushed})
	wikitest.LandTexts(t, wk, "alice", "Delete a page", map[string]*string{p: nil})
	srv := httptest.NewServer(web(wk).NewHandler())
	defer srv.Close()
	if _, _, body := deletedTitleGet(t, wk, srv, "alice", "/page/_deleted"); !strings.Contains(body, "Hushedtitle") {
		t.Fatalf("alice's Deleted Pages doesn't list the page:\n%s", body)
	}
	if _, _, body := deletedTitleGet(t, wk, srv, "carol", "/page/_deleted"); strings.Contains(body, "Hushedtitle") || strings.Contains(body, "ops/p") {
		t.Error("carol's Deleted Pages lists the page")
	}
	code, to, body := deletedTitleGet(t, wk, srv, "carol", "/page/ops/p")
	never, neverTo, neverBody := deletedTitleGet(t, wk, srv, "carol", "/page/ops/q")
	if strings.Contains(body, "Hushedtitle") || code != never || strings.Replace(to, "/p", "/q", 1) != neverTo ||
		strings.ReplaceAll(body, "ops/p", "ops/q") != neverBody {
		t.Errorf("carol at the page's address: %d %q, at a name never had: %d %q\n%s\n---\n%s", code, to, never, neverTo, body, neverBody)
	}
}
