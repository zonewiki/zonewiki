package web

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// sinceSettings: settings read from text, not in effect.
func sinceSettings(t *testing.T, text string) *wiki.Settings {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings")
	if err := settingsfile.Write(path, text); err != nil {
		t.Fatal(err)
	}
	f, err := people.ReadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// sinceDoor: a way into web: ask lets one request in, or not (ok), and
// gives its asker. between: the door reads the clock between its look at
// the settings and its answer, so a swap there is tried.
type sinceDoor struct {
	ask     func(sv *Server) (user asker.Asker, ok bool)
	who     string
	between bool
}

// Every way in gives its asker the settings that let them in (Asker.Since),
// a change put in effect at any moment of it: under the settings after,
// without users, no door lets anyone in, so an asker that carried them was
// given a set read again. The swap is made at each look at the clock in
// turn, which every door takes on its way.
func TestEveryDoorCarriesTheSettingsThatLetItIn(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+
		"\nmcp-token = "+people.HashToken("alice-token")+"\nmcp-read-token = "+people.HashToken("alice-read")+"\n")
	wikitest.Set(t, &wk.Store.Cfg.Public, store.PublicView)
	before, after := wk.Store.Settings(), sinceSettings(t, "locale = de\n")
	session := gateSession(t, wk, "alice")
	tokens, grant, err := wk.Access.NewGrant("alice", "Claude", "", "claude.ai", access.Less{}, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	upload := "/" + layouttest.Uploads(layouttest.Main, "a.png")
	checked := func(cookie *http.Cookie) func(sv *Server) (asker.Asker, bool) {
		return func(sv *Server) (user asker.Asker, ok bool) {
			r := httptest.NewRequest("GET", "/x", nil)
			r.Host = "localhost:5000"
			if cookie != nil {
				r.AddCookie(cookie)
			}
			sv.checks(http.NewServeMux(), http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				user, ok = userOf(r), true
			})).ServeHTTP(httptest.NewRecorder(), r)
			return user, ok
		}
	}
	bearer := func(method, path, token string) *http.Request {
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		return r
	}
	ticket := func(handed shared.Handed) func(sv *Server) (asker.Asker, bool) {
		return func(sv *Server) (asker.Asker, bool) {
			old := access.AsUser("alice")
			old.Since = after // the call's that asked for it, never the upload's
			given := sv.wk.Shared.NewUploadTicket(shared.UploadTicket{User: old, Handed: handed, Name: "a.png"})
			r, ok := sv.tokenRequest(httptest.NewRecorder(), bearer("POST", "/api/upload", given))
			return userOf(r), ok
		}
	}
	doors := map[string]sinceDoor{
		"session":             {checked(session), "alice", true},
		"visitor":             {checked(nil), store.Visitor, false},
		"token's ticket":      {ticket(shared.Handed{Token: people.HashToken("alice-token")}), "alice", true},
		"connection's ticket": {ticket(shared.Handed{Grant: grant}), "alice", true},
	}
	for name, token := range map[string]string{"token": "alice-token", "read token": "alice-read", "connection": tokens.Access} {
		doors["/mcp, "+name] = sinceDoor{func(sv *Server) (asker.Asker, bool) {
			user, _, _, ok := sv.mcpAuthorized(bearer("POST", "/mcp", token))
			return user, ok
		}, "alice", token == tokens.Access}
		doors["file route, "+name] = sinceDoor{func(sv *Server) (asker.Asker, bool) {
			r, ok := sv.tokenRequest(httptest.NewRecorder(), bearer("GET", upload, token))
			return userOf(r), ok
		}, "alice", token == tokens.Access}
		doors["/git/, "+name] = sinceDoor{func(sv *Server) (asker.Asker, bool) {
			r := httptest.NewRequest("GET", "/git/main/info/refs?service=git-upload-pack", nil)
			r.SetBasicAuth("git", token)
			r, ok := sv.gitAsker(httptest.NewRecorder(), r)
			return userOf(r), ok
		}, "alice", token == tokens.Access}
	}
	for name, d := range doors {
		t.Run(name, func(t *testing.T) {
			const most = 50
			across := false // let in, and the change in effect as it was
			for at := 1; ; at++ {
				if at > most {
					t.Fatalf("the clock is read more than %d times", most)
				}
				wk.Store.Current.Store(before)
				looks := 0
				clock := wk.Store.Clock
				wk.Store.Clock = func() time.Time {
					if looks++; looks == at {
						wk.Store.Current.Store(after)
					}
					return time.Now()
				}
				user, ok := d.ask(web(wk))
				swapped := wk.Store.Settings() == after
				wk.Store.Clock = clock
				wk.Store.Current.Store(before)
				if ok && (user.Name != d.who || user.Since != any(before)) {
					t.Errorf("swap at look %d: %q let in, carrying the settings before: %v", at, user.Name, user.Since == any(before))
				}
				across = across || ok && swapped
				if !swapped { // no look so late: the door on its own
					if !ok {
						t.Error("not let in with no change")
					}
					break
				}
			}
			if d.between && !across {
				t.Error("no swap came between the look at the settings and the answer: the test tries nothing here")
			}
		})
	}
}
