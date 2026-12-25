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
// the page holds not in a version, and write nothing.)
func TestASaveGitFailsStaysItsWriters(t *testing.T) {
	wikitest.OnDiskOnly(t, "git's commands failing, and git's log")
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	storetest.GitOn(t, wk.Store)
	path := filepath.Join(wk.Store.Cfg.Data, "main/p.md")
	wikitest.WritePage(t, wk, "main/p.md")
	storetest.Commit(t, wk.Store, "", "Add p", path)
	save := func(user, text, hash string) int {
		form := url.Values{"content": {text}, "file_hash": {hash}}
		r := httptest.NewRequest("POST", "/edit/main/p", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.SetPathValue("slug", "main/p")
		w := httptest.NewRecorder()
		sv := web(wk)
		underPagesLock(sv, sv.savePage)(w, withAsker(r, access.AsUser(user), ""))
		return w.Code
	}
	added, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	realPath := os.Getenv("PATH")
	wikitest.FailingGit(t, "")
	if code := save("alice", "# P\n\nalice's line\n", mdtext.ContentHash(string(added))); code < 500 {
		t.Fatalf("a save git fails answers %d", code)
	}
	t.Setenv("PATH", realPath)
	if code := save("bob", "# P\n\nalice's line\n\nbob's line\n", ""); code != 302 {
		t.Fatalf("bob's save answers %d", code)
	}
	if got := pageLog(t, wk); got != "bob:Update main/p|alice:Save main/p|Zonewiki:Add p" {
		t.Errorf("p's log: %s", got)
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
