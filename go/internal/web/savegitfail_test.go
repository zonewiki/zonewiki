package web

import (
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// A save of the editor that git fails answers an error; the text it wrote
// stays its writer's: the next save, by another user and naming no hash,
// commits it in its writer's name first, not in the other's. (Alice's
// names the hash it rests on: one naming none would ask git first what
// the page holds not in a version, and write nothing.) The answer never
// says it is saved, nor Reload theirs' whose commit fails: the editor keeps
// its text (saveFailed). An auto-save makes no commit, but with done=1.
func TestASaveGitFailsStaysItsWriters(t *testing.T) {
	wikitest.OnDiskOnly(t, "git's commands failing, and git's log")
	t.Run("the form's post", func(t *testing.T) { saveGitFails(t, "/edit/main/p", 302) })
	t.Run("the save API's done=1", func(t *testing.T) { saveGitFails(t, "/api/save/main/p", 200) })
}

// saveGitFails: TestASaveGitFailsStaysItsWriters with the saves that commit
// posted to route, which answers one made with saved.
func saveGitFails(t *testing.T, route string, saved int) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	storetest.GitOn(t, wk.Store)
	path := filepath.Join(wk.Store.Cfg.Data, "main/p.md")
	wikitest.WritePage(t, wk, "main/p.md")
	storetest.Commit(t, wk.Store, "", "Add p", path)
	save := func(user, text, hash string) *httptest.ResponseRecorder {
		form := url.Values{"content": {text}, "file_hash": {hash}, "done": {"1"}}
		r := httptest.NewRequest("POST", route, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.SetPathValue("slug", "main/p")
		w := httptest.NewRecorder()
		sv := web(wk)
		h := sv.savePage
		if route == "/api/save/main/p" {
			h = sv.apiSave
		}
		underPagesLock(sv, h)(w, withAsker(r, access.AsUser(user), ""))
		return w
	}
	added, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	realPath := os.Getenv("PATH")
	wikitest.FailingGit(t, "")
	if w := save("alice", "# P\n\nalice's line\n", mdtext.ContentHash(string(added))); w.Code < 500 || strings.TrimSpace(w.Body.String()) != "Internal Server Error" {
		t.Fatalf("a save git fails answers %d %s", w.Code, w.Body)
	}
	t.Setenv("PATH", realPath)
	if w := save("bob", "# P\n\nalice's line\n\nbob's line\n", ""); w.Code != saved {
		t.Fatalf("bob's save answers %d", w.Code)
	}
	if got := pageLog(t, wk); got != "bob:Update main/p|alice:Save main/p|Zonewiki:Add p" {
		t.Errorf("p's log: %s", got)
	}
	wikitest.AtNextCommit(wk, func() {
		if err := linksDoorsLockGit(&linksDoors{wk: wk}, "main"); err != nil {
			t.Error(err)
		}
	})
	sv := web(wk)
	w := postForm(underPagesLock(sv, sv.apiSave), "alice", "/api/save/main/p", "main/p", url.Values{"content": {"# P\n\nmine\n"}, "set_aside": {"1"}})
	if text, err := os.ReadFile(path); err != nil || w.Code != 500 || strings.TrimSpace(w.Body.String()) != "Internal Server Error" || string(text) != "# P\n\nmine\n" {
		t.Errorf("a text set aside whose commit fails: %d %s, p holds %q, %v", w.Code, w.Body, text, err)
	}
}

// pageLog: main's p.md's commits, newest first, "author:subject" joined
// by "|".
func pageLog(t *testing.T, wk *wiki.Wiki) string {
	t.Helper()
	r := storetest.GitIn(t, wk.Store, "main", "log", "--format=%an:%s", "--", "p.md")
	if r.Code != 0 {
		t.Fatal(r.Code, r.Stderr)
	}
	return strings.ReplaceAll(strings.TrimSpace(r.Stdout), "\n", "|")
}
