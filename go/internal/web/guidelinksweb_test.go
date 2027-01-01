package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// A guide that can't be read, and a folder that can't be listed, are said at
// each place that leads to a guide, never taken for no guide: no Write one.
// An admin who isn't in the space is told nothing of it.
func TestAGuideThatCantBeReadIsSaidOnSQLite(t *testing.T) {
	if !storetest.KeptWhole() {
		t.Skip("a page whose read fails is a double's of the SQLite store")
	}
	sqlite := storetest.OpenerInUse().Open
	fail, wrap := storetest.Failing(t)
	storetest.WrapStores(t, func(testing.TB) func(string, storage.NameRules, bool) (storage.Store, error) { return sqlite }, "", wrap)
	user := func(n, role string) string {
		return "[user " + n + "]\npassword = " + people.HashPassword("p") + "\n" + role
	}
	wk, _ := wikitest.ConfigWiki(t, user("alice", "role = admin\n")+user("bob", ""))
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	if _, err := wk.Spaces.MakeSpaceOnHost("garden", []wiki.SpaceEntry{{Who: "bob", Role: people.SpaceOwns}}); err != nil {
		t.Fatal(err)
	}
	guide := "# Guide\n"
	wikitest.LandTexts(t, wk, "alice", "guides", map[string]*string{"main/wiki-guide.md": &guide})
	wikitest.LandTexts(t, wk, "bob", "guides", map[string]*string{layouttest.Space("garden", "AGENTS.md"): &guide})
	sv := web(wk)
	h := sv.NewHandler()
	shown := func(t *testing.T, who, path string) string {
		in := httptest.NewRecorder()
		sv.setSession(in, httptest.NewRequest("GET", "/", nil), who)
		req := httptest.NewRequest("GET", path, nil)
		req.Host = "localhost:5000" // the Host check's
		req.AddCookie(in.Result().Cookies()[0])
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("status %d", w.Code)
		}
		return w.Body.String()
	}
	const unlisted = "Whether there is a guide can't be read just now."
	for _, c := range []struct{ fail, who, path, says, not string }{
		{"", "alice", "/admin/wiki", ">Edit</a>", "Write one"},
		{"Read main/wiki-guide", "alice", "/admin/wiki", "wiki-guide is there, but can't be read just now.", "Write one"},
		{"Names", "alice", "/admin/wiki", unlisted, "Write one"},
		{"Read garden/AGENTS", "bob", "/spaces", "AGENTS is there, but can't be read just now.", "Write one"},
		{"Names", "bob", "/spaces", unlisted, "Write one"},
		{"Names", "alice", "/spaces", "Manage…", unlisted},
	} {
		t.Run(c.fail+" to "+c.who+" on "+c.path, func(t *testing.T) {
			*fail = c.fail
			if body := shown(t, c.who, c.path); !strings.Contains(body, c.says) || strings.Contains(body, c.not) {
				t.Errorf("want %q and not %q in\n%s", c.says, c.not, body)
			}
		})
	}
	*fail = "Names"
	for who, want := range map[string]bool{"bob": true, "alice": false} {
		rq := sv.newReq(withUser(httptest.NewRequest("GET", "/folder/garden", nil), who))
		if v := sv.spaceGuideOf(rq, "garden"); (v != nil && v.Unread) != want {
			t.Errorf("the line of the space's folder to %s: %+v, want it unread: %v", who, v, want)
		}
	}
	*fail = ""
}
