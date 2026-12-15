package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/wiki/wikitest"
)

// A commit of the Uncommitted list that failed says why without the
// server's path to the wiki (withoutDataPath): git's words name the
// wiki's folder (a lock left in its .git), and the answer goes to
// whoever may commit, not only an admin.
func TestCommitSaidFailingNamesNoServerPath(t *testing.T) {
	wikitest.OnDiskOnly(t, "git's commit failing, of a file left uncommitted on disk")
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	wk.Store.Cfg.Caps.History = true
	if err := wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	wikitest.WritePage(t, wk, "p.md")
	srv := httptest.NewServer(gateSignedIn(t, wk))
	defer srv.Close()
	bin := t.TempDir()
	script := "#!/bin/sh\nfor a in \"$@\"; do [ \"$a\" = commit ] && { echo \"fatal: Unable to create '" + wk.Store.Cfg.Data +
		"/.git/index.lock': File exists.\" >&2; exit 128; }; done\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, url := range []string{"/api/commit-file", "/api/commit-all"} {
		req, _ := http.NewRequest("POST", srv.URL+url, strings.NewReader(`{"filepath": "p.md"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", srv.URL)
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 500 || strings.Contains(string(body), wk.Store.Cfg.Data) || !strings.Contains(string(body), ".git/index.lock") {
			t.Errorf("%s: %d %s", url, resp.StatusCode, body)
		}
	}
}
