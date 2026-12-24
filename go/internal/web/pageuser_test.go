package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"zonewiki/internal/store"
)

// pageUserUnread: a body that fails the test when it is read.
type pageUserUnread struct{ t *testing.T }

func (b pageUserUnread) Read([]byte) (int, error) {
	b.t.Error("the refused write's body was read")
	return 0, errors.New("not to be read")
}

func (pageUserUnread) Close() error { return nil }

// pageUserSaid: w is the refusal of a page opened for named, as plain text
// with the status.
func pageUserSaid(t *testing.T, what string, w *httptest.ResponseRecorder, status int, named string) {
	t.Helper()
	if w.Code != status || w.Body.String() != otherPageRefused(named)+"\n" ||
		!strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") {
		t.Errorf("%s: %d %s %.300s", what, w.Code, w.Header().Get("Content-Type"), w.Body)
	}
}

// pageUserWrites: every route of this package that isn't a GET, as it is
// registered ("POST /api/tasks/{id}"), but those that ask no session
// (authExempt).
func pageUserWrites(t *testing.T) (patterns []string) {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	route := regexp.MustCompile(`HandleFunc\("((?:[A-Z]+ )?/[^"]*)"`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range route.FindAllStringSubmatch(string(src), -1) {
			method, target := pageUserAsks(m[1])
			if method != "GET" && !authExempt(httptest.NewRequest(method, target, nil)) {
				patterns = append(patterns, m[1])
			}
		}
	}
	return patterns
}

// pageUserAsks: a method and an address the route pattern answers.
func pageUserAsks(pattern string) (method, target string) {
	method, target, named := strings.Cut(pattern, " ")
	if !named {
		method, target = "POST", pattern
	}
	return method, regexp.MustCompile(`\{[^}]*\}`).ReplaceAllString(target, "x")
}

// alice's session ended without Sign out and bob signed in in the same
// browser: no write route there is does anything for a page still open for
// her, a new one neither, and none reads the write.
func TestNoWriteRouteTakesAnotherUsersPage(t *testing.T) {
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": "# Notes\n"})
	h, cookie := web(wk).NewHandler(), gateSession(t, wk, "bob")
	patterns := pageUserWrites(t)
	if len(patterns) < 80 {
		t.Fatalf("only %d write routes found: %q", len(patterns), patterns)
	}
	for _, pattern := range patterns {
		method, target := pageUserAsks(pattern)
		r := httptest.NewRequest(method, "http://localhost"+target, pageUserUnread{t})
		r.Header.Set(pageUserHeader, "alice")
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		pageUserSaid(t, pattern, w, http.StatusForbidden, "alice")
	}
}

// A refused write leaves no trace of bob: his session keeps its date and he
// isn't counted as active. His own write after it does both.
func TestAnotherUsersPageNotesNothingOfTheSessionsUser(t *testing.T) {
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": "# Notes\n"})
	now := wk.Store.Now()
	wk.Store.Clock = func() time.Time { return now }
	wk.Store.StartUsage()
	h, cookie := web(wk).NewHandler(), gateSession(t, wk, "bob")
	now = now.Add(2 * 24 * time.Hour)
	post := func(named string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://localhost/api/tasks", strings.NewReader(`{"title": "Made"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(pageUserHeader, named)
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	active := func() string {
		wk.Store.UsageStats.Lock()
		defer wk.Store.UsageStats.Unlock()
		wk.Store.LoadUsage()
		return wk.Store.UsageStats.Seen["bob"]
	}
	w := post("alice")
	pageUserSaid(t, "alice's page", w, http.StatusForbidden, "alice")
	if setupCookie(w) != nil || active() != "" {
		t.Errorf("after alice's page: cookie %v, bob active %q", setupCookie(w), active())
	}
	if got := otherEditorTasks(t, wk, "bob"); got != "" {
		t.Errorf("bob's tasks: %s", got)
	}
	// Reading his tasks counted him; his own write renews the session.
	if w := post("bob"); w.Code != http.StatusCreated || setupCookie(w) == nil || active() == "" {
		t.Errorf("bob's own page: %d %.300s, cookie %v, active %q", w.Code, w.Body, setupCookie(w), active())
	}
}

// Which user's page may write in whose session, by one route that needs no
// more than being let in.
func TestWhosePageMayWrite(t *testing.T) {
	alice, bob, none := "alice", "bob", ""
	for _, c := range []struct {
		what    string
		public  bool
		user    string // the session's, "" for none
		named   *string
		method  string
		status  int // 0: goes on to the route, whatever that answers
		loginTo bool
	}{
		{what: "bob's own page", user: "bob", named: &bob},
		{what: "a write that names no one", user: "bob"},
		{what: "alice's page under bob", user: "bob", named: &alice, status: http.StatusForbidden},
		{what: "a visitor's page under bob", user: "bob", named: &none, status: http.StatusForbidden},
		{what: "another's page under bob, read", user: "bob", named: &alice, method: "GET"},
		{what: "another's page under bob, HEAD", user: "bob", named: &alice, method: "HEAD"},
		{what: "a visitor's page", public: true, named: &none},
		{what: "alice's page, now a visitor's", public: true, named: &alice, status: http.StatusForbidden},
		{what: "alice's page, her session over", named: &alice, status: http.StatusUnauthorized},
		{what: "a page of no one, no session", named: &none, status: http.StatusUnauthorized},
		{what: "a write that names no one, no session", loginTo: true},
		{what: "a read, no session", named: &alice, method: "GET", loginTo: true},
	} {
		wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": "# Notes\n"})
		if c.public {
			wk.Store.Cfg.Public = store.PublicEdit
		}
		target := "/api/page-hash/main/notes"
		if c.method == "" {
			c.method = "POST"
		} else {
			target = "/page/main/notes"
		}
		r := httptest.NewRequest(c.method, "http://localhost"+target, nil)
		if c.named != nil {
			r.Header.Set(pageUserHeader, *c.named)
		}
		session := gateSession(t, wk, "bob") // sets the wiki's key too
		if c.user != "" {
			r.AddCookie(session)
		}
		w := httptest.NewRecorder()
		web(wk).NewHandler().ServeHTTP(w, r)
		switch {
		case c.loginTo:
			if to := w.Header().Get("Location"); w.Code != http.StatusFound || !strings.HasPrefix(to, "/login") {
				t.Errorf("%s: %d to %q", c.what, w.Code, to)
			}
		case c.status != 0:
			pageUserSaid(t, c.what, w, c.status, *c.named)
		case w.Code != http.StatusOK:
			t.Errorf("%s: %d %.300s", c.what, w.Code, w.Body)
		}
	}
}

// The same words come with the 403 and the 401, so they claim neither that
// someone is signed in now nor that no one is; of a page that names no one,
// nor how it was opened.
func TestTheRefusalsWordsAreTrueWhoeverIsSignedIn(t *testing.T) {
	for _, named := range []string{"alice", "", "<b>"} {
		why := otherPageRefused(named)
		for _, claim := range []string{"signed in now", "has signed in", "someone", "without signing in"} {
			if strings.Contains(why, claim) {
				t.Errorf("for %q: %q in %s", named, claim, why)
			}
		}
		if !strings.Contains(strings.ToLower(why), "reload the page to go on") {
			t.Errorf("for %q: %s", named, why)
		}
	}
}

// An assistant's upload comes with its token, not from a page: no user of
// a page is asked.
func TestATokensUploadNamesNoPagesUser(t *testing.T) {
	_, h, _ := editorChoiceWiki(t, "")
	w := gatesDo(t, h, "POST", "localhost", "/api/upload", http.Header{"Authorization": {"Bearer alices-token"}}, url.Values{})
	if strings.Contains(w.Body.String(), "in this browser") || w.Code == http.StatusUnauthorized || w.Code == http.StatusFound {
		t.Errorf("%d %.300s", w.Code, w.Body)
	}
}

// The header is the request's to make up: what is no user's name isn't
// said back.
func TestTheRefusalRepeatsOnlyAUsersName(t *testing.T) {
	r := httptest.NewRequest("POST", "/api/tasks", nil)
	for named, repeated := range map[string]bool{"alice": true, "<b>alice</b>": false, "Alice Smith": false, "a\"b": false} {
		r.Header[pageUserHeader] = []string{named}
		why, status := otherUsersPage(r, "bob", true)
		if status != http.StatusForbidden || strings.Contains(why, named) != repeated ||
			!strings.HasPrefix(why, "Not saved: you’re no longer signed in") || strings.Contains(why, "bob") {
			t.Errorf("for %q: %d %s", named, status, why)
		}
	}
}
