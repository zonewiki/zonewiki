package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/store/storetest"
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
	storetest.GitOn(t, wk.Store)
	wikitest.WritePage(t, wk, "main/p.md")
	srv := httptest.NewServer(gateSignedIn(t, wk))
	defer srv.Close()
	bin := t.TempDir()
	script := "#!/bin/sh\nfor a in \"$@\"; do [ \"$a\" = commit ] && { echo \"fatal: Unable to create '" + wk.Store.Cfg.Data +
		"/main/.git/index.lock': File exists.\" >&2; exit 128; }; done\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, url := range []string{"/api/commit-file", "/api/commit-all"} {
		req, _ := http.NewRequest("POST", srv.URL+url, strings.NewReader(`{"filepath": "main/p.md"}`))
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

// Commit All commits what the uncommitted list shows who asks, no more:
// in sharing mode neither a page of a noshare folder nor one with a
// noshare tag, whose names its answer would tell; out of it every one.
func TestCommitAllCommitsWhatTheListShows(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "files left uncommitted on disk")
	wk := wikitest.New(t, nil)
	storetest.GitOn(t, wk.Store)
	wk.Store.Settings().NoshareFolder = []string{"main/hush/"}
	wk.Store.Settings().NoshareTags = map[string]bool{"noshare": true}
	for rel, text := range map[string]string{"main/hush/a.md": "# A\n", "main/p.md": "# P\n", "main/tagged.md": "---\ntags: noshare\n---\n# T\n"} {
		file := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h := gateSignedIn(t, wk)
	ask := func(method, path, sharing string, into any) {
		t.Helper()
		r, w := httptest.NewRequest(method, path, nil), httptest.NewRecorder()
		r.Host = "localhost"
		r.AddCookie(&http.Cookie{Name: sharingCookie, Value: sharing})
		h.ServeHTTP(w, r)
		if err := json.Unmarshal(w.Body.Bytes(), into); w.Code != http.StatusOK || err != nil {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
	}
	listed := func(sharing string) (files []string) {
		var rows []struct{ Filepath string }
		ask("GET", "/api/uncommitted", sharing, &rows)
		for _, row := range rows {
			files = append(files, row.Filepath)
		}
		return files
	}
	for _, c := range []struct {
		sharing string
		want    []string
	}{
		{"1", []string{"main/p.md"}},
		{"0", []string{"main/hush/a.md", "main/tagged.md"}},
	} {
		shown := listed(c.sharing)
		var got struct{ Files []string }
		ask("POST", "/api/commit-all", c.sharing, &got)
		if !slices.Equal(shown, c.want) || !slices.Equal(got.Files, shown) {
			t.Errorf("sharing %s: the list shows %v, Commit All committed %v, want %v", c.sharing, shown, got.Files, c.want)
		}
	}
	if left := listed("0"); len(left) > 0 {
		t.Errorf("left uncommitted: %v", left)
	}
}

// A commit refused as the file's space was archived since the page with the
// button was opened, or while Commit All made its first commit (git waits
// here until it is), is refused without the space's name in sharing mode.
func TestARefusedCommitNamesNoSpaceInSharingMode(t *testing.T) {
	wikitest.OnDiskOnly(t, "files left uncommitted on disk, and a git that waits")
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	wk, _ := brokenPastWeb(t)
	wikitest.FileSettings(t, wk)
	bob := access.AsUser("bob")
	if _, err := wk.Spaces.MakeSpaceOp(bob, "secretlab", "Fruit club", nil); err != nil {
		t.Fatal(err)
	}
	storetest.GitOn(t, wk.Store, "secretlab")
	h, session := web(wk).NewHandler(), gateSession(t, wk, "bob")
	for sharing, space := range map[string]string{"0": "Fruit club", "1": "(hidden)"} {
		if err := wk.Spaces.SpaceArchiveOp(bob, "secretlab", false); err != nil {
			t.Fatal(err)
		}
		for _, rel := range []string{"main/p.md", "secretlab/plan.md"} {
			if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel)), []byte("# By hand, sharing "+sharing+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		archived := make(chan error, 1)
		commitSaidGitWaits(t, real, func() { archived <- wk.Spaces.SpaceArchiveOp(bob, "secretlab", true) })
		want := space + " is archived: nothing in it changes. Its owners unarchive it under Archived on Spaces."
		for _, c := range []struct {
			door string
			code int
		}{{"/api/commit-all", http.StatusInternalServerError}, {"/api/commit-file", http.StatusForbidden}} {
			r, w := httptest.NewRequest("POST", c.door, strings.NewReader(`{"filepath": "secretlab/plan.md"}`)), httptest.NewRecorder()
			r.Host = "localhost:5000"
			r.Header.Set("Content-Type", "application/json")
			r.AddCookie(session)
			r.AddCookie(&http.Cookie{Name: sharingCookie, Value: sharing})
			h.ServeHTTP(w, r)
			var got struct{ Error string }
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != c.code || got.Error != want {
				t.Errorf("%s, sharing %s: %d %s, want %d %q", c.door, sharing, w.Code, w.Body, c.code, want)
			}
		}
		select {
		case err := <-archived:
			if err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatal("Commit All made no commit to archive the space during")
		}
	}
}

// commitSaidGitWaits: from here on the first git commit (real's) waits until
// meanwhile, run once it has begun, is done.
func commitSaidGitWaits(t *testing.T, real string, meanwhile func()) {
	t.Helper()
	bin := t.TempDir()
	begun, done := filepath.Join(bin, "begun"), filepath.Join(bin, "done")
	script := "#!/bin/sh\nfor a in \"$@\"; do [ \"$a\" = commit ] && { : >'" + begun + "'; n=0; while [ ! -e '" + done +
		"' ] && [ $n -lt 600 ]; do sleep 0.05; n=$((n+1)); done; }; done\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+filepath.Dir(real)+string(os.PathListSeparator)+os.Getenv("PATH"))
	go func() {
		for t.Context().Err() == nil {
			if _, err := os.Stat(begun); err == nil {
				meanwhile()
				_ = os.WriteFile(done, nil, 0o644)
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
}
