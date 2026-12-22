package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// brokenPastWeb: alice in zeta, bob in dev and zeta, dana an admin in
// neither; a page deleted and one changed by bob in each space. do: a request of user's ("" a visitor).
func brokenPastWeb(t *testing.T) (wk *wiki.Wiki, do func(user, method, target string, form url.Values) *httptest.ResponseRecorder) {
	t.Helper()
	wk = wikitest.New(t, map[string]string{"main/index": "# M\n", "dev/index": "# D\n", "zeta/index": "# Z\n"})
	wikitest.WithGroups(t, wk, nil, "alice:zeta", "bob:dev,zeta", "dana")
	wk.Store.Settings().Users["dana"].Role = people.RoleAdmin
	storetest.GitOn(t, wk.Store, "dev", "zeta")
	for _, folder := range []string{"main", "dev", "zeta"} {
		one, two := "# P\n", "# P\n\ntwo\n"
		wikitest.LandTexts(t, wk, "bob", "Create", map[string]*string{folder + "/gone.md": &one, folder + "/p.md": &one, folder + "/f/x.md": &one})
		wikitest.LandTexts(t, wk, "bob", "Delete", map[string]*string{folder + "/gone.md": nil})
		wikitest.LandTexts(t, wk, "bob", "Edit", map[string]*string{folder + "/p.md": &two})
	}
	cookies := map[string]*http.Cookie{}
	for _, user := range []string{"alice", "bob", "dana"} {
		cookies[user] = gateSession(t, wk, user)
	}
	h := web(wk).NewHandler()
	return wk, func(user, method, target string, form url.Values) *httptest.ResponseRecorder {
		t.Helper()
		header := http.Header{}
		if c := cookies[user]; c != nil {
			header.Set("Cookie", c.String())
		}
		return gatesDo(t, h, method, "localhost:5000", target, header, form)
	}
}

// brokenPastBreak: git's objects of dev gone.
func brokenPastBreak(t *testing.T, wk *wiki.Wiki) {
	t.Helper()
	objects := filepath.Join(wk.Store.Cfg.Data, "dev", ".git", "objects")
	if err := os.Rename(objects, objects+"-away"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(objects, 0o755); err != nil {
		t.Fatal(err)
	}
}

// brokenPastAgo: an age in a list, which a slow test sees change.
var brokenPastAgo = regexp.MustCompile(`\d+ (seconds?|minutes?) ago|just now`)

// With dev broken who doesn't see it is given the same pages, byte for
// byte; bob, who does, reads why his can't be shown, in words that name no
// place, not a bare 500 and never an empty list.
func TestThePastsPagesPastABrokenSpaceOnSQLiteToo(t *testing.T) {
	wk, do := brokenPastWeb(t)
	paths := []string{"/changes", "/changes?under=zeta", "/changes?under=dev", "/changes?under=nosuch", "/changes?user=bob", "/page/_deleted", "/uncommitted", "/api/uncommitted"}
	ask := func(user, path string) string {
		w := do(user, "GET", path, nil)
		return http.StatusText(w.Code) + w.Header().Get("Location") + brokenPastAgo.ReplaceAllString(w.Body.String(), "ago")
	}
	before := map[string]string{}
	for _, user := range []string{"alice", "dana", ""} {
		for _, path := range paths {
			before[user+path] = ask(user, path)
		}
	}
	if !strings.Contains(before["alice/page/_deleted"], "/zeta/gone") || !strings.Contains(before["alice/changes"], "/zeta/p") {
		t.Fatalf("alice's before: %s, %s", before["alice/page/_deleted"], before["alice/changes"])
	}
	wikitest.Unlisted(t, wk, "dev", "dev/index")
	for _, user := range []string{"alice", "dana", ""} {
		for _, path := range paths {
			if got := ask(user, path); got != before[user+path] {
				t.Errorf("%q, %s: %s\nwant as before: %s", user, path, got, before[user+path])
			}
		}
	}
	brokenPastRefused(t, do("bob", "GET", "/page/_deleted", nil))
}

// brokenPastRefused: the answer is a 500 with the catalog's sentence alone.
func brokenPastRefused(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	if want := wiki.MsgPartUnread.With().String(); w.Code != 500 || strings.TrimSpace(w.Body.String()) != want {
		t.Errorf("%d %.300s; want 500 %q", w.Code, w.Body, want)
	}
}

// With dev's history gone bob reads the same sentence on each page of the
// past, and still gets his other space's changes.
func TestThePastOfABrokenSpaceIsRefusedInWords(t *testing.T) {
	wikitest.OnDiskOnly(t, "git's objects gone")
	wk, do := brokenPastWeb(t)
	brokenPastBreak(t, wk)
	for _, path := range []string{"/page/_deleted", "/changes", "/changes?under=dev", "/uncommitted"} {
		brokenPastRefused(t, do("bob", "GET", path, nil))
	}
	if w := do("bob", "GET", "/api/uncommitted", nil); w.Code != 500 || strings.Contains(w.Body.String(), "dev") {
		t.Errorf("bob's /api/uncommitted: %d %s", w.Code, w.Body)
	}
	if w := do("bob", "GET", "/changes?under=zeta", nil); w.Code != 200 {
		t.Errorf("bob's changes in zeta: %d %.300s", w.Code, w.Body)
	}
}

// Commit all, with dev broken, commits what alice sees left uncommitted,
// and bob is refused, nothing committed.
func TestCommitAllPastABrokenSpace(t *testing.T) {
	wikitest.OnDiskOnly(t, "a file edited on disk, and git's objects gone")
	wk, do := brokenPastWeb(t)
	brokenPastBreak(t, wk)
	file := filepath.Join(wk.Store.Cfg.Data, "zeta", "p.md")
	if err := os.WriteFile(file, []byte("# P\n\nby hand\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if w := do("bob", "POST", "/api/commit-all", url.Values{}); w.Code != 500 || !strings.Contains(w.Body.String(), `"committed":0`) && !strings.Contains(w.Body.String(), `"committed": 0`) {
		t.Errorf("bob's commit all: %d %s", w.Code, w.Body)
	}
	if w := do("alice", "POST", "/api/commit-all", url.Values{}); w.Code != 200 || !strings.Contains(w.Body.String(), "zeta/p.md") {
		t.Errorf("alice's commit all: %d %s", w.Code, w.Body)
	}
}

// An undo in zeta with dev's history broken is made, and bob, whose
// Changes can't be shown, reads that it was, but not of alice's undo;
// alice's Changes are shown as ever.
func TestAnUndoMadePastABrokenSpaceIsSaid(t *testing.T) {
	wikitest.OnDiskOnly(t, "git's objects gone")
	for _, who := range []string{"bob", "alice"} {
		t.Run(who, func(t *testing.T) {
			wk, do := brokenPastWeb(t)
			brokenPastBreak(t, wk)
			w := do(who, "POST", "/changes/undo", url.Values{"sha": {storage.VersionAt{Store: "zeta", ID: storage.Version(wikitest.HeadSHA(t, wk, "zeta"))}.String()}})
			back := w.Header().Get("Location")
			if w.Code != http.StatusSeeOther || !strings.Contains(back, "undone=") {
				t.Fatalf("the undo: %d %s %s", w.Code, back, w.Body)
			}
			w = do(who, "GET", back, nil)
			said := strings.HasPrefix(w.Body.String(), "Undone: zeta/p as before.")
			if who == "alice" && (w.Code != 200 || !strings.Contains(w.Body.String(), "/zeta/p")) {
				t.Errorf("alice's Changes after it: %d %.400s", w.Code, w.Body)
			}
			if who == "bob" && (w.Code != 500 || !said || !strings.Contains(w.Body.String(), wiki.MsgPartUnread.With().String())) {
				t.Errorf("bob's Changes after it: %d %.400s", w.Code, w.Body)
			}
			if w := do("bob", "GET", back, nil); who == "alice" && strings.TrimSpace(w.Body.String()) != wiki.MsgPartUnread.With().String() {
				t.Errorf("bob is told of alice's undo: %.400s", w.Body)
			}
		})
	}
}

// A rename and a folder's move that a broken space of bob's refuses say
// that nothing was changed, in words that name no place.
func TestAMoveABrokenSpaceRefusesSaysSo(t *testing.T) {
	wikitest.OnDiskOnly(t, "git's objects gone")
	wk, do := brokenPastWeb(t)
	if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, "dev", "index.md"), []byte("# D\n\nby hand [[/main/p]] [[/main/f/x]]\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	brokenPastBreak(t, wk)
	for target, form := range map[string]url.Values{"/rename/main/p": {"new_name": {"main/q"}}, "/move-folder/main/f": {"space": {"main"}, "path": {"g"}}} {
		if w := do("bob", "POST", target, form); w.Code != 500 || strings.TrimSpace(w.Body.String()) != wiki.MsgNothingChanged.With().String() {
			t.Errorf("%s: %d %s %.300s", target, w.Code, w.Header().Get("Location"), w.Body)
		}
	}
	for _, rel := range []string{"main/p.md", "main/f/x.md"} {
		if _, err := os.Stat(filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))); err != nil {
			t.Error(err)
		}
	}
}
