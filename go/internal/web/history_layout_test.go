package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// The browser's doors that read the past read the history from before
// spaces/ as before (docs/spec/users.md, Private pages, History and
// commits): alice's page moved to spaces/~/alice/ shows its versions from
// private/alice/, a page she deleted there before the move is in her
// Deleted Pages, with its history, versions and diffs, but no Restore
// (it would be a page no one sees); Changes names her old paths to her.
// Nobody else gets a byte or a name of it, and what lies in private/ now is
// no one's page, also for alice: not viewed, not found, not listed as
// uncommitted, and its text is not read for the history of its path.
func TestTheBrowserReadsThePastBeforeSpacesAsBefore(t *testing.T) {
	wk := wikitest.OldLayout(t)
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	if err := os.WriteFile(filepath.Join(wk.Cfg.Data, "Private", "Alice", "caps.md"), []byte("# Livetitle\n\nsecretlivewords\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(web(wk).NewHandler())
	defer srv.Close()
	get := func(user, path string) (int, string) {
		t.Helper()
		w := httptest.NewRecorder()
		web(wk).setSession(w, httptest.NewRequest("GET", "/", nil), user)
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
		return resp.StatusCode, string(body)
	}
	alice := wiki.AsUser("alice")
	at := func(rel string) string { return filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)) }
	diary := wikitest.Must(wk.PageLog(alice, at("spaces/~/alice/diary.md")))
	old := wikitest.Must(wk.PageLog(alice, at("private/alice/old.md")))
	plan := wikitest.Must(wk.PageLog(alice, at("spaces/dev/plan.md")))
	if len(diary) != 3 || len(old) != 2 || len(plan) != 3 {
		t.Fatalf("versions: %d %d %d", len(diary), len(old), len(plan))
	}
	for _, c := range []struct {
		users, path string // users: who gets it (a 200 holding want), the rest a 404 without it
		want        string
	}{
		{"alice", "/history/spaces/~/alice/diary", diary[2].Sha[:7]},
		{"alice", "/revision/spaces/~/alice/diary/" + diary[2].Sha, "first"},
		{"alice", "/diff/spaces/~/alice/diary/" + diary[1].Sha, "second"},
		{"alice", "/history/private/alice/old", old[1].Sha[:7]},
		{"alice", "/revision/private/alice/old/" + old[1].Sha, "her old words"},
		{"alice", "/revision/private/alice/old/" + old[0].Sha, "her old words"}, // the deletion: its parent's text
		{"alice", "/diff/private/alice/old/" + old[1].Sha, "her old words"},
		{"alice vera", "/history/spaces/dev/plan", plan[2].Sha[:7]},
		{"alice vera", "/revision/spaces/dev/plan/" + plan[2].Sha, "one"},
		{"alice vera", "/history/groups/dev/gone", "Gone"},
		{"alice vera", "/diff/groups/dev/plan/" + plan[1].Sha, "two"},
		{"alice", "/history/Private/Alice/caps", "Caps"},
		{"", "/history/groups/apollo/a", "A"}, // a name artemis went by: no group's, as before
		{"", "/history/private/ghost/g", "G"},
		{"", "/history/private/alice", "Alice"},
		{"", "/page/private/alice/old", "her old words"},
		{"", "/page/Private/Alice/caps", "secretlivewords"},
		{"", "/page/groups/apollo/a", "A"},
	} {
		for _, user := range []string{"alice", "bob", "carol", "vera"} {
			code, body := get(user, c.path)
			if strings.Contains(" "+c.users+" ", " "+user+" ") {
				if code != http.StatusOK || !strings.Contains(body, c.want) {
					t.Errorf("%s GET %s: %d, want %q in it", user, c.path, code, c.want)
				}
			} else if code != http.StatusNotFound || len(c.want) > 6 && strings.Contains(body, c.want) {
				t.Errorf("%s GET %s: %d", user, c.path, code)
			}
		}
	}
	// The old page's history is read as a page that isn't there: no title,
	// text or state of the file lying at its path.
	if _, body := get("alice", "/history/Private/Alice/caps"); strings.Contains(body, "Livetitle") || strings.Contains(body, "secretlivewords") {
		t.Error("the history of an old path reads the file there now")
	}
	if _, body := get("alice", "/revision/private/alice/old/"+old[1].Sha); strings.Contains(body, `action="/restore/`) {
		t.Error("a page deleted before spaces/ offers Restore")
	}
	if _, body := get("alice", "/revision/spaces/~/alice/diary/"+diary[2].Sha); !strings.Contains(body, `action="/restore/`) {
		t.Error("her page's version from before the move offers no Restore")
	}
	// Deleted Pages: hers and her group's from before the move, no Restore.
	for user, want := range map[string][]string{"alice": {"private/alice/old", "groups/dev/gone"}, "vera": {"groups/dev/gone"}, "bob": nil, "carol": nil} {
		_, body := get(user, "/page/_deleted")
		for _, slug := range []string{"private/alice/old", "groups/dev/gone"} {
			if listed := strings.Contains(body, slug); listed != strings.Contains(strings.Join(want, " "), slug) {
				t.Errorf("%s's Deleted Pages lists %s: %v", user, slug, listed)
			}
		}
		if strings.Contains(body, `action="/restore/private`) || strings.Contains(body, `action="/restore/groups`) {
			t.Errorf("%s is offered to restore a page from before spaces/", user)
		}
	}
	// Changes: the old paths to who reads them, hidden from the rest.
	for user, c := range map[string]struct{ in, out []string }{
		"alice": {[]string{"Create private/alice/diary", "Rename private/alice/moved to notes/moved", "Rename groups/dev/out to notes/out", "Create Private/Alice/caps"}, nil},
		"vera":  {[]string{"Rename groups/dev/out to notes/out", "Moved in from another space"}, []string{"private/alice"}},
		"bob":   {[]string{"Moved in from another space", "Create private/bob/b"}, []string{"private/alice", "groups/dev"}},
		"carol": {[]string{"Moved in from another space"}, []string{"private/alice", "private/bob", "groups/dev", "Private/Alice"}},
	} {
		_, body := get(user, "/changes?n=100")
		for _, s := range c.in {
			if !strings.Contains(body, s) {
				t.Errorf("%s's Changes: no %q", user, s)
			}
		}
		for _, s := range c.out {
			if strings.Contains(body, s) {
				t.Errorf("%s's Changes: %q", user, s)
			}
		}
	}
	// What lies there now: no search hit, nothing uncommitted listed.
	for _, path := range []string{"/search?q=secretlivewords", "/uncommitted", "/api/uncommitted"} {
		if _, body := get("alice", path); strings.Contains(body, "Livetitle") || strings.Contains(body, "Private/Alice") {
			t.Errorf("alice GET %s shows the file lying in Private/Alice/", path)
		}
	}
	// Restore: her page to a version from before the move, yes; the page
	// deleted before it, back where no one sees it, no.
	restore := func(slug, sha string) int {
		r := httptest.NewRequest("POST", "/restore/"+slug+"/"+sha, nil)
		r.SetPathValue("rest", slug+"/"+sha)
		w := httptest.NewRecorder()
		web(wk).restoreRevision(w, withUser(r, "alice"))
		return w.Code
	}
	if code := restore("private/alice/old", old[1].Sha); code != http.StatusNotFound || pagefiles.Exists(at("private/alice/old.md")) {
		t.Errorf("restored where no one sees it: %d", code)
	}
	if code := restore("spaces/~/alice/diary", diary[2].Sha); code != http.StatusFound || wikitest.FileText(t, at("spaces/~/alice/diary.md")) != "# Diary\n\nfirst\n" {
		t.Errorf("her page back to a version from before the move: %d", code)
	}
}
