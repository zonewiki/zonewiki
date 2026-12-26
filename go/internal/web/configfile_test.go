package web

import (
	"io"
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

// swapBody: a request body that, as its end is read, runs swap once: the
// settings change after the handler took its set, before it acts on it. A
// form for a route behind the login has pageUserField first, as a browser's:
// of one with a single field the checks would read the end themselves.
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
	t.Parallel()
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
			if user, ok, _, _ := web(wk).signedIn(wk.Store.Settings(), next); ok {
				t.Errorf("a session for %q made under the old set passes under the new", user)
			}
		})
	}
}

// Two setups: the second takes its set while the wiki had no login, and
// the first sets one before the second writes. The second sets nothing.
func TestASecondSetupSetsNothing(t *testing.T) {
	t.Parallel()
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
	if wk.Store.Settings().Users["mallory"] != nil {
		t.Errorf("a second setup made an admin: %d %s", w.Code, w.Header().Get("Location"))
	}
}
