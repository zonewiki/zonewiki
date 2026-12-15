package web

import (
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/wiki/wikitest"
)

// A save of the editor that git fails answers an error; the text it wrote
// stays its writer's: the next save, by another user, commits it in its
// writer's name first, not in the other's.
func TestASaveGitFailsStaysItsWriters(t *testing.T) {
	wikitest.OnDiskOnly(t, "git's commands failing, and git's log")
	wk := wikitest.New(t, nil)
	wk.Store.Cfg.Caps.History = true
	if err := wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	wikitest.WithUsers(t, wk, "alice", "bob")
	path := filepath.Join(wk.Store.Cfg.Data, "p.md")
	wikitest.WritePage(t, wk, "p.md")
	wikitest.LandFiles(wk, "", "Add p", path)
	save := func(user, text string) int {
		form := url.Values{"content": {text}}
		r := httptest.NewRequest("POST", "/edit/p", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.SetPathValue("slug", "p")
		w := httptest.NewRecorder()
		sv := web(wk)
		underPagesLock(sv, sv.savePage)(w, withAsker(r, access.AsUser(user), ""))
		return w.Code
	}
	realPath := os.Getenv("PATH")
	wikitest.FailingGit(t, "")
	if code := save("alice", "# P\n\nalice's line\n"); code < 500 {
		t.Fatalf("a save git fails answers %d", code)
	}
	t.Setenv("PATH", realPath)
	if code := save("bob", "# P\n\nalice's line\n\nbob's line\n"); code != 302 {
		t.Fatalf("bob's save answers %d", code)
	}
	if got := pageLog(t, wk.Store.Cfg.Data); got != "bob:Update p|alice:Save p|Zonewiki:Add p" {
		t.Errorf("p's log: %s", got)
	}
}

// pageLog: p.md's commits, newest first, "author:subject" joined by "|".
func pageLog(t *testing.T, data string) string {
	out, err := exec.Command("git", "-C", data, "log", "--format=%an:%s", "--", "p.md").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(strings.TrimSpace(string(out)), "\n", "|")
}
