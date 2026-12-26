package web

import (
	"net/http"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// deletedTitleGet: what who is answered at path: the status, its Location
// and the body.
func deletedTitleGet(t *testing.T, wk *wiki.Wiki, h http.Handler, who, path string) (int, string, string) {
	t.Helper()
	w := sessionDo(h, gateSession(t, wk, who), "GET", path, "", nil)
	return w.Code, w.Header().Get("Location"), w.Body.String()
}

// On stores per space, a page deleted in a space carol isn't in (ops;
// she is in dev) is absent from her Deleted Pages, and its address
// answers her exactly as a name that never had a page there; alice, in
// ops, has it listed (docs/spec/navigation.md, Deleted Pages).
func TestADeletedPageOfASpaceCarolIsntInShowsHerNoTitle(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev,ops", "carol:dev")
	storetest.GitOn(t, wk.Store, "dev", "ops")
	hushed := "# Hushedtitle\n\nKept from carol.\n"
	p := layouttest.Space("ops", "p.md")
	wikitest.LandTexts(t, wk, "alice", "Create a page", map[string]*string{p: &hushed})
	wikitest.LandTexts(t, wk, "alice", "Delete a page", map[string]*string{p: nil})
	h := web(wk).NewHandler()
	if _, _, body := deletedTitleGet(t, wk, h, "alice", "/page/_deleted"); !strings.Contains(body, "Hushedtitle") {
		t.Fatalf("alice's Deleted Pages doesn't list the page:\n%s", body)
	}
	if _, _, body := deletedTitleGet(t, wk, h, "carol", "/page/_deleted"); strings.Contains(body, "Hushedtitle") || strings.Contains(body, "ops/p") {
		t.Error("carol's Deleted Pages lists the page")
	}
	code, to, body := deletedTitleGet(t, wk, h, "carol", "/page/ops/p")
	never, neverTo, neverBody := deletedTitleGet(t, wk, h, "carol", "/page/ops/q")
	if strings.Contains(body, "Hushedtitle") || code != never || strings.Replace(to, "/p", "/q", 1) != neverTo ||
		strings.ReplaceAll(body, "ops/p", "ops/q") != neverBody {
		t.Errorf("carol at the page's address: %d %q, at a name never had: %d %q\n%s\n---\n%s", code, to, never, neverTo, body, neverBody)
	}
}
