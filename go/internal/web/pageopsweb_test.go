package web

import (
	"net/http"
	"net/url"
	"testing"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// underPagesLock: a handler that writes pages (as writesPages registers
// one) called by a test as its route calls it, under sv's page lock with
// the lock's value, but with the body left as the test made it.
func underPagesLock(sv *Server, h func(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sv.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { h(ph, w, r) })
	}
}

// A page deleted leads on to next, but home where next is the page itself
// (its view or its editor, a query or a heading after it): a page whose
// name only begins as its, or one below it, is another page.
func TestADeletedPageLeadsOnToAnotherWhoseNameBeginsAsIts(t *testing.T) {
	t.Parallel()
	const home = "/page/main/index"
	for next, want := range map[string]string{
		"/page/main/plan":         home,
		"/edit/main/plan":         home,
		"/page/main/plan?x=1#top": home,
		"/page/main/pl%61n":       home,
		"/page/main/plan/":        home,
		"/page/main/plan/?x=1":    home,
		"/edit/main/plan/":        home,
		"/page/main/plan%2F":      home,
		"/page/main/plan.md":      home,
		"/page//main/plan":        home,
		"/page/main/./plan":       home,
		"/page/main/x/../plan":    home,
		"/page/main/plan-b":       "/page/main/plan-b",
		"/edit/main/plans":        "/edit/main/plans",
		"/page/main/plan/part":    "/page/main/plan/part",
		"/history/main/other":     "/history/main/other",
		"/%":                      home, // can't be read
	} {
		wk := wikitest.New(t, map[string]string{"main/index": "# Home\n", "main/plan": "# Plan\n", "main/plan-b": "# B\n"})
		wikitest.WithGroups(t, wk, nil, "alice")
		header := http.Header{"Cookie": {gateSession(t, wk, "alice").String()}}
		w := gatesDo(t, web(wk).NewHandler(), "POST", "localhost", "/delete/main/plan", header, url.Values{"next": {next}})
		if got := w.Header().Get("Location"); w.Code != http.StatusFound || got != want {
			t.Errorf("next %s: %d %q, want %q", next, w.Code, got, want)
		}
	}
}

// Delete's next never leads off the site, however a host is written in it.
func TestADeletedPageNeverLeadsOffTheSite(t *testing.T) {
	t.Parallel()
	for _, next := range []string{
		"//evil.example", "https://evil.example/", "/\\evil.example", "/\t/evil.example", "/.//evil.example",
		"/x/..//evil.example", "/..//evil.example/", "/%2Fevil.example", "/%5Cevil.example",
		"/page/..%2F..%2F/evil.example", "/@evil.example", "evil.example", "",
	} {
		wk := wikitest.New(t, map[string]string{"main/index": "# Home\n", "main/plan": "# Plan\n"})
		wikitest.WithGroups(t, wk, nil, "alice")
		header := http.Header{"Cookie": {gateSession(t, wk, "alice").String()}}
		w := gatesDo(t, web(wk).NewHandler(), "POST", "localhost", "/delete/main/plan", header, url.Values{"next": {next}})
		if got := w.Header().Get("Location"); w.Code != http.StatusFound || !isLocalPath(got) {
			t.Errorf("next %q: %d %q", next, w.Code, got)
		}
	}
}
