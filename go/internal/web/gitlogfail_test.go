package web

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// A history git can't give is an error, not a page without versions or a
// wiki without changes: the history, a version, its diff and Changes
// answer 500, with nothing of what git said.
func TestAHistoryGitCantGiveAnswers500(t *testing.T) {
	wikitest.OnDiskOnly(t, "git's commands failing")
	wk := wikitest.New(t, nil)
	storetest.GitOn(t, wk.Store)
	wikitest.WritePage(t, wk, "main/p.md")
	storetest.Commit(t, wk.Store, "", "Add p", filepath.Join(wk.Store.Cfg.Data, "main", "p.md"))
	sha := wikitest.HeadSHA(t, wk, "main")
	h := gateSignedIn(t, wk)
	wikitest.FailingGit(t, "")
	for _, path := range []string{"/history/main/p", "/revision/main/p/" + sha, "/diff/main/p/" + sha, "/changes"} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", path, nil)
		req.Host = "localhost:5000"
		h.ServeHTTP(w, req)
		if w.Code != 500 || strings.Contains(w.Body.String(), "purpose") {
			t.Errorf("%s: %d %.200s", path, w.Code, w.Body.String())
		}
	}
}

// A diff alone git can't give (the page's log is read) is a 500, not "no
// such page"; with ?since= too, where the one save shown in the range's
// place would pass for all that changed.
func TestADiffGitCantGiveAnswers500(t *testing.T) {
	wikitest.OnDiskOnly(t, "git's commands failing")
	wk := wikitest.New(t, nil)
	storetest.GitOn(t, wk.Store)
	var shas []string
	for _, line := range []string{"one", "two", "three"} {
		text := "# P\n\n" + line + "\n"
		wikitest.LandTexts(t, wk, "", "Save "+line, map[string]*string{"main/p.md": &text})
		shas = append(shas, wikitest.HeadSHA(t, wk, "main"))
	}
	h := gateSignedIn(t, wk)
	get := func(path string) (int, string) {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", path, nil)
		req.Host = "localhost:5000"
		h.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	one := "/diff/main/p/" + shas[2]
	since := one + "?since=" + shas[0]
	for path, was := range map[string]string{one: "two", since: "one"} {
		if code, body := get(path); code != 200 || !strings.Contains(body, was) {
			t.Fatalf("%s before: %d %.300s", path, code, body)
		}
	}
	for path, sub := range map[string]string{one: "show", since: "diff"} {
		t.Run(sub, func(t *testing.T) {
			wikitest.FailingGit(t, sub)
			if code, body := get(path); code != 500 || strings.Contains(body, "purpose") {
				t.Errorf("%s: %d %.300s", path, code, body)
			}
		})
	}
}
