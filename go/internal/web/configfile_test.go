package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// What needs no login (authExempt) isn't counted as running; /mcp, which
// checks its own token and then acts as its user, is, as is everything
// else. Nothing waits for the count.
func TestNoLoginIsNotCounted(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "locale = de\n[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n")
	cookie := gateSession(t, wk, "alice") // past the first-run gate and the session check
	running := -1
	h := web(wk).checks(http.NewServeMux(), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wk.Store.FlightMu.Lock()
		running = wk.Store.InFlight
		wk.Store.FlightMu.Unlock()
	}))
	for route, want := range map[string]int{
		"POST /login": 0, "GET /login": 0, "POST /logout": 0, "POST /setup": 0, "POST /signup": 0,
		"POST /password/forgot": 0,
		"POST /welcome/abc":     0, "GET /api/health": 0, "POST /oauth/token": 0, "POST /oauth/register": 0,
		"POST /oauth/revoke": 0, "GET /.well-known/oauth-authorization-server": 0, "GET /public/app.js": 0,
		"POST /mcp": 1, "GET /x": 1, "POST /api/preview": 1, "POST /oauth/authorize": 1, "POST /public/app.js": 1,
	} {
		method, path, _ := strings.Cut(route, " ")
		req := httptest.NewRequest(method, path, nil)
		req.Host = "localhost:5000"
		req.AddCookie(cookie)
		running = -1
		h.ServeHTTP(httptest.NewRecorder(), req)
		if running != want {
			t.Errorf("%s: counted %d while it ran, want %d", route, running, want)
		}
	}
}

// swapBody: a request body that, as its end is read, runs swap once: the
// settings change after the handler took its set, before it acts on it.
type swapBody struct {
	r    io.Reader
	once sync.Once
	swap func()
}

func (b *swapBody) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	if err == io.EOF {
		b.once.Do(b.swap)
	}
	return n, err
}
func (b *swapBody) Close() error { return nil }

func raceWiki(t *testing.T) *wiki.Wiki {
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+
		"\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\nrole = admin\n")
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	return wk
}

func change(t *testing.T, wk *wiki.Wiki, edit func(f *settingsfile.File)) func() {
	return func() {
		if err := wk.Spaces.ChangeSettings("bob", func(f *settingsfile.File) error { edit(f); return nil }); err != nil {
			t.Errorf("swap: %v", err)
		}
	}
}

// A login whose set changes between its check and its session: the
// session either isn't made or doesn't pass the next request.
func TestLoginUnderAChangeMakesNoSessionOfTheOldSet(t *testing.T) {
	for name, edit := range map[string]func(f *settingsfile.File){
		"removed":  func(f *settingsfile.File) { f.RemoveUser("alice") },
		"password": func(f *settingsfile.File) { f.Set("alice", "password", people.HashPassword("new-pw-1")) },
		"disabled": func(f *settingsfile.File) { f.Set("alice", "disabled", "yes") },
	} {
		t.Run(name, func(t *testing.T) {
			wk := raceWiki(t)
			h := web(wk).NewHandler()
			form := url.Values{"username": {"alice"}, "password": {"alice-pw"}}.Encode()
			req := httptest.NewRequest("POST", "/login", nil)
			req.Body = &swapBody{r: strings.NewReader(form), swap: change(t, wk, edit)}
			req.ContentLength = int64(len(form))
			req.Host = "localhost:5000"
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if u := wk.Store.Settings().Users["alice"]; name == "removed" && u != nil || name == "disabled" && (u == nil || !u.Disabled) {
				t.Fatalf("the swap didn't take effect: %+v", u)
			}
			cookies := w.Result().Cookies()
			if len(cookies) == 0 {
				t.Logf("no session (%d)", w.Code)
				return
			}
			next := httptest.NewRequest("GET", "/x", nil)
			next.AddCookie(cookies[0])
			if user, ok, _ := web(wk).signedIn(wk.Store.Settings(), next); ok {
				t.Errorf("a session for %q made under the old set passes under the new", user)
			}
		})
	}
}

// Two setups: the second takes its set while the wiki had no login, and
// the first sets one before the second writes. The second sets nothing.
func TestASecondSetupSetsNothing(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "")
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	first := people.HashPassword("first-pw")
	form := url.Values{"username": {"mallory"}, "password": {"second-pw"}, "again": {"second-pw"}}.Encode()
	req := httptest.NewRequest("POST", "/setup", nil)
	req.Body = &swapBody{r: strings.NewReader(form), swap: func() {
		if err := wk.Spaces.ChangeSettings("", func(f *settingsfile.File) error {
			f.Set("alice", "password", first)
			f.Set("alice", "role", people.RoleAdmin)
			return nil
		}); err != nil {
			t.Errorf("first setup: %v", err)
		}
	}}
	req.ContentLength = int64(len(form))
	req.Host = "localhost:5000"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	web(wk).NewHandler().ServeHTTP(w, req)
	if wk.Store.LatestSettings().Users["mallory"] != nil {
		t.Errorf("a second setup made an admin: %d %s", w.Code, w.Header().Get("Location"))
	}
}
