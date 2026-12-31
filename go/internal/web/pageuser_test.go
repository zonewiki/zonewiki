package web

import (
	"bytes"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki/wikitest"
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

// pageUserAsked: how r, which names its page's user, is refused under user.
func pageUserAsked(t *testing.T, r *http.Request, user string, in bool) (why string, status int) {
	t.Helper()
	named, ok, err := pageNamed(r)
	if !ok || err != nil {
		t.Fatalf("names no one: %v", err)
	}
	return otherUsersPage(r, named, user, in)
}

// pageUserForm: a form with these names and values, multipart or urlencoded,
// and its Content-Type.
func pageUserForm(t *testing.T, parts bool, pairs ...string) (body, kind string) {
	t.Helper()
	if !parts {
		var all []string
		for i := 0; i < len(pairs); i += 2 {
			all = append(all, url.QueryEscape(pairs[i])+"="+url.QueryEscape(pairs[i+1]))
		}
		return strings.Join(all, "&"), "application/x-www-form-urlencoded"
	}
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	for i := 0; i < len(pairs); i += 2 {
		if err := m.WriteField(pairs[i], pairs[i+1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String(), m.FormDataContentType()
}

// pageUserWrites: every route of this package that isn't a GET, as it is
// registered ("POST /api/tasks/{id}"), but those that ask no session
// (authExempt).
func pageUserWrites(t *testing.T) (patterns []string) {
	t.Helper()
	sv := web(wikitest.New(t, nil))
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
		if plain := regexp.MustCompile(`\.Body = (io\.|struct|&).*`).Find(src); plain != nil {
			t.Errorf("%s: %s: a form is read to 10 MB of it, not to bodyMax (bodyAgain)", f, plain)
		}
		for _, m := range route.FindAllStringSubmatch(string(src), -1) {
			method, target := pageUserAsks(m[1])
			if method != "GET" && !sv.authExempt(httptest.NewRequest(method, target, nil)) {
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
		w := sessionDo(h, cookie, method, target, "", pageUserUnread{t}, pageUserHeader, "alice")
		pageUserSaid(t, pattern, w, http.StatusForbidden, "alice")
		if method != "POST" {
			continue // a form posts
		}
		for _, parts := range []bool{false, true} {
			body, kind := pageUserForm(t, parts, pageUserField, "alice", "title", "Hers")
			first := body[:strings.Index(body, "title")] // up to the next field's name
			w := sessionDo(h, cookie, method, target, kind, io.MultiReader(strings.NewReader(first), pageUserUnread{t}))
			pageUserSaid(t, pattern+" by a form, "+kind, w, http.StatusForbidden, "alice")
		}
	}
}

// sessionDo: what h answers to one request of a browser at localhost with a
// session's cookie (nil: none), a body of the Content-Type kind ("": none
// said) and header, each a name and its value.
func sessionDo(h http.Handler, cookie *http.Cookie, method, target, kind string, body io.Reader, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://localhost"+target, body)
	if kind != "" {
		r.Header.Set("Content-Type", kind)
	}
	for i := 0; i < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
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
		return sessionDo(h, cookie, "POST", "/api/tasks", "application/json", strings.NewReader(`{"title": "Made"}`), pageUserHeader, named)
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
	for _, parts := range []bool{false, true} {
		body, kind := pageUserForm(t, parts, pageUserField, "alice", "content", "Hers")
		w := sessionDo(h, cookie, "POST", "/api/save/main/notes", kind, strings.NewReader(body))
		pageUserSaid(t, "alice's form", w, http.StatusForbidden, "alice")
		if setupCookie(w) != nil || active() != "" {
			t.Errorf("after alice's form (%s): cookie %v, bob active %q", kind, setupCookie(w), active())
		}
	}
	if got := otherEditorTasks(t, wk, "bob"); got != "" {
		t.Errorf("bob's tasks: %s", got)
	}
	// Reading his tasks counted him; his own write renews the session.
	if w := post("bob"); w.Code != http.StatusCreated || setupCookie(w) == nil || active() == "" {
		t.Errorf("bob's own page: %d %.300s, cookie %v, active %q", w.Code, w.Body, setupCookie(w), active())
	}
}

// Who asks is settled once a form's first field is there, however long its
// sender holds it back: a session signed out meanwhile isn't renewed, and who
// was a viewer isn't let through as someone the settings don't know.
func TestASessionEndedWhileTheFirstFieldComesWritesNothing(t *testing.T) {
	t.Parallel()
	password := people.HashPassword("a-password-1")
	bob := "[user bob]\npassword = " + password + "\nrole = admin\n"
	for what, end := range map[string]func(sv *Server, file string, cookie *http.Cookie){
		"signed out": func(sv *Server, _ string, cookie *http.Cookie) {
			r := httptest.NewRequest("POST", "http://localhost/logout", nil)
			r.AddCookie(cookie)
			sv.NewHandler().ServeHTTP(httptest.NewRecorder(), r)
		},
		"removed": func(sv *Server, _ string, _ *http.Cookie) {
			change(t, sv.wk, func(f *settingsfile.File) { f.RemoveUser("carl") })()
		},
		"disabled": func(sv *Server, _ string, _ *http.Cookie) {
			change(t, sv.wk, func(f *settingsfile.File) { f.Set("carl", "disabled", "yes") })()
		},
		"removed in the file, no other request since": func(_ *Server, file string, _ *http.Cookie) {
			if err := settingsfile.Write(file, bob); err != nil {
				t.Error(err)
			}
		},
	} {
		for first, status := range map[string]int{pageUserField + "=carl": http.StatusUnauthorized, "content=Hers": http.StatusFound} {
			wk, file := wikitest.ConfigWiki(t, bob+"[user carl]\npassword = "+password+"\nrole = viewer\n")
			now := wk.Store.Now()
			wk.Store.Clock = func() time.Time { return now }
			cookie := gateSession(t, wk, "carl")
			now = now.Add(2 * 24 * time.Hour) // due to be renewed
			sv := web(wk)
			body := &swapBody{r: strings.NewReader(first), swap: func() { end(sv, file, cookie) }}
			w := sessionDo(sv.NewHandler(), cookie, "POST", "/api/save/main/made", "application/x-www-form-urlencoded", body)
			if w.Code != status || setupCookie(w) != nil {
				t.Errorf("%s, %s: %d to %q, want %d, session %v", what, first, w.Code, w.Header().Get("Location"), status, setupCookie(w) != nil)
			}
		}
	}
}

// pageUserCase: a page's write in a session, and what comes of it.
type pageUserCase struct {
	what    string
	public  bool
	user    string // the session's, "" for none
	named   *string
	method  string
	status  int // 0: goes on to the route, whatever that answers
	loginTo bool
}

func (c pageUserCase) check(t *testing.T, what string, w *httptest.ResponseRecorder) {
	t.Helper()
	switch {
	case c.loginTo:
		if to := w.Header().Get("Location"); w.Code != http.StatusFound || !strings.HasPrefix(to, "/login") {
			t.Errorf("%s: %d to %q", what, w.Code, to)
		}
	case c.status != 0:
		pageUserSaid(t, what, w, c.status, *c.named)
	case w.Code != http.StatusOK:
		t.Errorf("%s: %d %.300s", what, w.Code, w.Body)
	}
}

// Which user's page may write in whose session, by one route that needs no
// more than being let in.
func TestWhosePageMayWrite(t *testing.T) {
	alice, bob, none := "alice", "bob", ""
	for _, c := range []pageUserCase{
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
		h, answers := web(wk).NewHandler(), map[string]*httptest.ResponseRecorder{"header": httptest.NewRecorder()}
		h.ServeHTTP(answers["header"], r)
		if c.named != nil && c.method == "POST" {
			cookie := session
			if c.user == "" {
				cookie = nil
			}
			for by, parts := range map[string]bool{"field": false, "part": true} {
				body, kind := pageUserForm(t, parts, pageUserField, *c.named, "title", "x")
				answers[by] = sessionDo(h, cookie, "POST", target, kind, strings.NewReader(body))
			}
		}
		for by, w := range answers {
			c.check(t, c.what+", by "+by, w)
		}
	}
}

// The same words come with the 403 and the 401, so they claim neither that
// someone is signed in now nor that no one is; of a page that names no one,
// nor how it was opened. They never tell anyone to reload a page that may hold
// text without copying it first: an editor's copies go as the next user's page
// loads.
func TestTheRefusalsWordsAreTrueWhoeverIsSignedIn(t *testing.T) {
	t.Parallel()
	for named, want := range map[string]string{
		"alice": "Not saved: you’re no longer signed in as alice in this browser. Sign in as alice in another tab, then try again here.",
		"<b>":   "Not saved: you’re no longer signed in in this browser. Sign in in another tab, then try again here.",
		"":      "Not saved: nothing can be saved from this page as it was opened. Copy anything you typed, then reload the page.",
	} {
		why := otherPageRefused(named)
		for _, claim := range []string{"signed in now", "has signed in", "someone", "without signing in"} {
			if strings.Contains(why, claim) {
				t.Errorf("for %q: %q in %s", named, claim, why)
			}
		}
		if why != want {
			t.Errorf("for %q: %s", named, why)
		}
	}
}

// An assistant's upload comes with its token, not from a page: no user of
// a page is asked.
func TestATokensUploadNamesNoPagesUser(t *testing.T) {
	t.Parallel()
	_, h, _ := editorChoiceWiki(t, "")
	w := gatesDo(t, h, "POST", "localhost", "/api/upload", http.Header{"Authorization": {"Bearer alices-token"}}, url.Values{})
	if strings.Contains(w.Body.String(), "in this browser") || w.Code == http.StatusUnauthorized || w.Code == http.StatusFound {
		t.Errorf("%d %.300s", w.Code, w.Body)
	}
}

// The header is the request's to make up: what is no user's name isn't
// said back.
func TestTheRefusalRepeatsOnlyAUsersName(t *testing.T) {
	t.Parallel()
	r := httptest.NewRequest("POST", "/api/tasks", nil)
	for named, repeated := range map[string]bool{"alice": true, "<b>alice</b>": false, "Alice Smith": false, "a\"b": false} {
		r.Header[pageUserHeader] = []string{named}
		why, status := pageUserAsked(t, r, "bob", true)
		if status != http.StatusForbidden || strings.Contains(why, named) != repeated ||
			!strings.HasPrefix(why, "Not saved: you’re no longer signed in") || strings.Contains(why, "bob") {
			t.Errorf("for %q: %d %s", named, status, why)
		}
	}
}

// The header is asked before the form, whose body it leaves alone; in a form
// only the first field names the page's user, and the first of two.
func TestWhereAWriteNamesItsPagesUser(t *testing.T) {
	t.Parallel()
	const pairs = "application/x-www-form-urlencoded"
	unread := httptest.NewRequest("POST", "/api/tasks", pageUserUnread{t})
	unread.Header.Set("Content-Type", pairs)
	unread.Header.Set(pageUserHeader, "bob")
	if named, ok, err := pageNamed(unread); named != "bob" || !ok || err != nil {
		t.Errorf("by header: %q %v %v", named, ok, err)
	}
	long := strings.Repeat("a", 2*peekMax)
	for _, c := range []struct {
		what   string
		fields []string
		named  string
		ok     bool
	}{
		{"first", []string{pageUserField, "alice", "title", "x"}, "alice", true},
		{"alone", []string{pageUserField, "alice"}, "alice", true},
		{"a visitor's", []string{pageUserField, "", "title", "x"}, "", true},
		{"a made-up name", []string{pageUserField, "a & <b>", "title", "x"}, "a & <b>", true},
		{"twice", []string{pageUserField, "alice", pageUserField, "bob"}, "alice", true},
		{"second", []string{"title", "x", pageUserField, "alice"}, "", false},
		{"a longer first field", []string{"title", long, pageUserField, "alice"}, "", false},
		{"a longer name of a field", []string{pageUserField + "s", "alice"}, "", false},
		{"none", nil, "", false},
	} {
		for _, parts := range []bool{false, true} {
			body, kind := pageUserForm(t, parts, c.fields...)
			r := httptest.NewRequest("POST", "/api/tasks", strings.NewReader(body))
			r.Header.Set("Content-Type", kind)
			if named, ok, err := pageNamed(r); named != c.named || ok != c.ok || err != nil {
				t.Errorf("%s, %s: %q %v %v", c.what, kind, named, ok, err)
			}
		}
	}
	// A name too long to be one is refused, not passed over.
	for _, parts := range []bool{false, true} {
		body, kind := pageUserForm(t, parts, pageUserField, long)
		r := httptest.NewRequest("POST", "/api/tasks", strings.NewReader(body))
		r.Header.Set("Content-Type", kind)
		if why, status := pageUserAsked(t, r, "bob", true); status != http.StatusForbidden || len(why) > 3*peekMax {
			t.Errorf("an endless name, %s: %d, %d bytes", kind, status, len(why))
		}
	}
	// A file under the name is a file.
	body, kind := pageUserForm(t, true, pageUserField, "alice")
	body = strings.Replace(body, `name="page_user"`, `name="page_user"; filename="a.txt"`, 1)
	r := httptest.NewRequest("POST", "/api/tasks", strings.NewReader(body))
	r.Header.Set("Content-Type", kind)
	if named, ok, err := pageNamed(r); ok || err != nil {
		t.Errorf("a file: %q %v %v", named, ok, err)
	}
}

// A route reads what was sent, byte for byte, whatever its start was asked
// for, and no more than peekMax was read before it.
func TestARouteReadsTheWholeFormAfterTheName(t *testing.T) {
	t.Parallel()
	const pairs = "application/x-www-form-urlencoded"
	long := strings.Repeat("Long text. ", peekMax)
	form := func(parts bool, fields ...string) [2]string {
		body, kind := pageUserForm(t, parts, fields...)
		return [2]string{body, kind}
	}
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	_ = m.WriteField(pageUserField, "alice")
	f, _ := m.CreateFormFile("file", "notes.zip")
	_, _ = f.Write([]byte("\x00\r\n--\xff" + long))
	_ = m.Close()
	for what, sent := range map[string][2]string{
		"named":              form(false, pageUserField, "alice", "a", "1", "a", "2", "text", "x\r\ny é"),
		"named, parts":       form(true, pageUserField, "alice", "a", "1", "a", "2", "text", "x\r\ny é"),
		"named, long":        form(false, pageUserField, "alice", "text", long),
		"with a file":        {b.String(), m.FormDataContentType()},
		"unnamed":            form(false, "a", "1", "text", long),
		"unnamed, parts":     form(true, "a", "1", "text", long),
		"a long first":       form(false, "text", long, "a", "1"),
		"a long first, part": form(true, "text", long, "a", "1"),
		"empty":              {"", pairs},
		"no form at all":     {"\x00%zz&&;=\n", pairs},
		"no parts at all":    {"no boundary in it", "multipart/form-data; boundary=x"},
		"JSON":               {`{"page_user": "alice"}`, "application/json"},
	} {
		for _, slowly := range []bool{false, true} {
			rest := strings.NewReader(sent[0])
			var body io.Reader = rest
			if slowly {
				body = iotest.OneByteReader(rest)
			}
			r := httptest.NewRequest("POST", "/import", body)
			r.Header.Set("Content-Type", sent[1])
			if _, _, err := pageNamed(r); err != nil {
				t.Errorf("%s: %v", what, err)
			}
			if n := len(sent[0]) - rest.Len(); n > peekMax {
				t.Errorf("%s: %d bytes read for the name", what, n)
			}
			if got, err := io.ReadAll(r.Body); err != nil || string(got) != sent[0] {
				t.Errorf("%s (byte by byte: %v): %d bytes of %d, %v", what, slowly, len(got), len(sent[0]), err)
			}
		}
	}
}

// What a refused form shows stands in place of the page, so it says how to
// send the form again; a script gets the words of a script's write. Neither
// says who is signed in, nor whether anyone is.
func TestARefusedFormSaysHowToSendItAgain(t *testing.T) {
	t.Parallel()
	const page = "text/html,application/xhtml+xml,*/*;q=0.8"
	for _, c := range []struct {
		what, accept, dest string
		form               bool
	}{
		{"a browser", page, "document", true},
		{"a browser over plain http", page, "", true},
		{"a script", "*/*", "empty", false},
		{"a script that takes a page", page, "empty", false},
		{"a script over plain http", "*/*", "", false},
	} {
		for _, named := range []string{"alice", "", "<b>"} {
			var before string
			for _, in := range []bool{true, false} {
				body, kind := pageUserForm(t, false, pageUserField, named, "title", "x")
				r := httptest.NewRequest("POST", "/api/tasks", strings.NewReader(body))
				r.Header.Set("Content-Type", kind)
				r.Header.Set("Accept", c.accept)
				if c.dest != "" {
					r.Header.Set("Sec-Fetch-Dest", c.dest)
				}
				why, _ := pageUserAsked(t, r, "bob", in)
				if form := strings.Contains(why, "then reload this page and confirm"); form != c.form ||
					!strings.HasPrefix(why, "Not saved: ") || strings.Contains(why, "bob") || strings.Contains(why, "<b>") ||
					strings.Contains(why, "alice") != (named == "alice") {
					t.Errorf("%s, for %q: %s", c.what, named, why)
				}
				if before != "" && before != why {
					t.Errorf("%s, for %q: the words tell whether someone is signed in: %s / %s", c.what, named, before, why)
				}
				before = why
			}
		}
	}
}
