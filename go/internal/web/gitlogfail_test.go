package web

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/wiki/wikitest"
)

// A history git can't give is an error, not a page without versions or a
// wiki without changes: the history, a version, its diff and Changes
// answer 500, with nothing of what git said.
func TestAHistoryGitCantGiveAnswers500(t *testing.T) {
	wikitest.OnDiskOnly(t, "git's commands failing")
	wk := wikitest.New(t, nil)
	wk.Store.Cfg.Caps.History = true
	if err := wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	wikitest.WritePage(t, wk, "p.md")
	wikitest.LandFiles(wk, "", "Add p", filepath.Join(wk.Store.Cfg.Data, "p.md"))
	sha := wikitest.HeadSHA(t, wk, "main")
	h := gateSignedIn(t, wk)
	wikitest.FailingGit(t, "")
	for _, path := range []string{"/history/p", "/revision/p/" + sha, "/diff/p/" + sha, "/changes"} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", path, nil)
		req.Host = "localhost:5000"
		h.ServeHTTP(w, req)
		if w.Code != 500 || strings.Contains(w.Body.String(), "purpose") {
			t.Errorf("%s: %d %.200s", path, w.Code, w.Body.String())
		}
	}
}
