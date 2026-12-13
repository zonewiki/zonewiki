package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/wiki/wikitest"
)

// A deleted file whose versions the history gives no one (ſpaces/, a
// spelling of spaces/ no name check finds, though dev's on disk): carol, in
// dev, reads nothing of it in Deleted Pages nor at its address, whose
// prompt answers as for a name that never had a page (docs/spec/navigation.md,
// Deleted Pages).
func TestADeletedPageTheHistoryGivesNoOneShowsNoTitle(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "carol:dev")
	wk.Cfg.Caps.History = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	p := filepath.Join(wk.Cfg.Data, "ſpaces", "dev", "p.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("# Hushedtitle\n\nKept from everyone.\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := wikitest.LandFiles(wk, "alice", "Create a page", p); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := wikitest.LandFiles(wk, "alice", "Delete a page", p); err != nil {
		t.Fatal(err)
	}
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
