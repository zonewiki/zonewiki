package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// A change takes effect between requests, so each sees one set of users
// from its session check to its answer: while one runs, the reload returns
// at once (nothing waits for it) and the change comes when the request
// ends, before the next one begins; a newer change replaces the one waiting; a request that doesn't
// end holds it up at most DrainWait. The checks count every request.
func TestReloadBetweenRequests(t *testing.T) {
	wk, path := wikitest.ConfigWiki(t, "locale = de\n")
	locale := func(want string) bool {
		t.Helper()
		for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
			if wk.Settings().Locale == want {
				return true
			}
		}
		return false
	}
	wk.BeginRequest()
	wikitest.Rewrite(t, path, "locale = fr-CH\n")
	done := make(chan bool)
	go func() { wk.ReloadSettings(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("the reload waited for the request")
	}
	time.Sleep(50 * time.Millisecond)
	if wk.Settings().Locale != "de" {
		t.Error("changed while a request ran")
	}
	wikitest.Rewrite(t, path, "locale = pt-BR\n")
	wk.ReloadSettings()
	wk.EndRequest()
	// At once, before the next request begins: else that one would hold
	// it up again (an admin's next page still saw them admin).
	wk.BeginRequest()
	if wk.Settings().Locale != "pt-BR" {
		t.Errorf("not taken when it ended: %s", wk.Settings().Locale)
	}
	wk.EndRequest()

	oldWait := wiki.DrainWait
	wiki.DrainWait = 50 * time.Millisecond
	t.Cleanup(func() { wiki.DrainWait = oldWait })
	wk.BeginRequest()
	wikitest.Rewrite(t, path, "locale = it\n")
	wk.ReloadSettings()
	if !locale("it") {
		t.Error("a request that doesn't end held the reload up for good")
	}
	wk.EndRequest()

	running := -1
	h := web(wk).checks(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wk.FlightMu.Lock()
		running = wk.InFlight
		wk.FlightMu.Unlock()
	}))
	req := httptest.NewRequest("GET", "/x", nil)
	req.Host = "localhost:5000"
	h.ServeHTTP(httptest.NewRecorder(), req)
	wk.FlightMu.Lock()
	after := wk.InFlight
	wk.FlightMu.Unlock()
	if running != 1 || after != 0 {
		t.Errorf("counted %d while it ran, %d after", running, after)
	}
}
