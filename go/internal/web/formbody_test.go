package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki/wikitest"
)

// formBodyKind: the Content-Type of a form a browser posts itself.
const formBodyKind = "application/x-www-form-urlencoded"

// formBodyPost: body posted to target through h as alice, whose page the
// header names (named) or no one does. Its length isn't sent, so that only
// its reading finds it too long.
func formBodyPost(h http.Handler, cookie *http.Cookie, target string, body io.Reader, named bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", target, io.NopCloser(body))
	r.Host = "localhost"
	r.Header.Set("Content-Type", formBodyKind)
	r.Header.Set("Cookie", cookie.String())
	if named {
		r.Header.Set(pageUserHeader, "alice")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// The editor's own form is urlencoded, where a letter may take six bytes: one
// of more than the 10 MB Go reads of a form by itself is saved, as any up to
// bodyMax; one over that is a 413, the page as it was.
func TestAnUrlencodedSaveIsReadUpToTheBodyLimit(t *testing.T) {
	t.Parallel()
	const old = "# Big\n"
	wk := wikitest.New(t, map[string]string{"main/big": old})
	wikitest.WithUsers(t, wk, "alice")
	h, cookie := web(wk).NewHandler(), gateSession(t, wk, "alice")
	line := strings.Repeat("ж", 99) + "\n"
	form := func(size int) string {
		text := strings.Repeat(line, size/len(url.QueryEscape(line)))
		return url.Values{"content": {text}, "file_hash": {mdtext.ContentHash(old)}}.Encode()
	}
	if w := formBodyPost(h, cookie, "/edit/main/big", strings.NewReader(form(17<<20)), false); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("17 MB: %d %.200s", w.Code, w.Body)
	}
	if got, err := wk.Pages.PageText(nil, "main/big"); err != nil || got != old {
		t.Errorf("after 17 MB the page is %.40q (%v)", got, err)
	}
	body := form(11 << 20)
	if w := formBodyPost(h, cookie, "/edit/main/big", strings.NewReader(body), false); w.Code >= 400 {
		t.Fatalf("11 MB: %d %.200s", w.Code, w.Body)
	}
	sent, err := url.ParseQuery(body)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := wk.Pages.PageText(nil, "main/big"); err != nil || got != sent.Get("content") {
		t.Errorf("after 11 MB the page has %d bytes (%v), want %d", len(got), err, len(sent.Get("content")))
	}
}

// A form looked into for its page's user (pageNamed) is still read up to its
// own limit, and past that fails as too large.
func TestAFormLookedIntoKeepsItsLimit(t *testing.T) {
	t.Parallel()
	for size, tooBig := range map[int]bool{11 << 20: false, 13 << 20: true} {
		r := httptest.NewRequest("POST", "/", strings.NewReader("page_user=alice&note="+strings.Repeat("x", size)))
		r.Header.Set("Content-Type", formBodyKind)
		r.Body = http.MaxBytesReader(nil, r.Body, 12<<20)
		if named, ok, err := pageNamed(r); named != "alice" || !ok || err != nil {
			t.Fatalf("%d: names %q %v (%v)", size, named, ok, err)
		}
		err := r.ParseForm()
		if tooLarge(err) != tooBig || !tooBig && (err != nil || len(r.PostForm.Get("note")) != size) {
			t.Errorf("%d: %d read, %v", size, len(r.PostForm.Get("note")), err)
		}
	}
}

// formRead reads a script's multipart form too, whose fields ParseForm alone
// leaves out.
func TestFormReadTakesBothKindsOfForm(t *testing.T) {
	t.Parallel()
	for _, parts := range []bool{false, true} {
		body, kind := pageUserForm(t, parts, "list", "#dev")
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		r.Header.Set("Content-Type", kind)
		if w := httptest.NewRecorder(); !formRead(w, r) || r.PostFormValue("list") != "#dev" {
			t.Errorf("multipart %v: %d, list %q", parts, w.Code, r.PostFormValue("list"))
		}
	}
}

// A form that broke off, or came garbled, changes nothing: a route for which
// an empty field means none, off or the default never takes it for one.
func TestAFormNotReadEmptiesNothing(t *testing.T) {
	t.Parallel()
	hash := people.HashPassword("pw")
	wk, path := wikitest.ConfigWikiSpaces(t, "timezone = Europe/Vienna\n[user alice]\npassword = "+hash+"\nrole = admin\ngroups = dev\nmcp-token = "+
		people.HashToken("alices-token")+"\n[user bob]\npassword = "+hash+"\ngroups = dev\nemail = bob@example.org\n[group dev]\nowners = alice\n",
		map[string]string{"team": "title = Team\nlisted = yes\nmembers = alice:owns\n"})
	h, cookie := web(wk).NewHandler(), gateSession(t, wk, "alice")
	kept := func() string {
		var all strings.Builder
		for _, p := range []string{path, filepath.Join(filepath.Dir(path), people.SpaceFilesDir, "team")} {
			b, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			all.Write(b)
		}
		return all.String()
	}
	was := kept()
	for _, target := range []string{
		"/admin/users/bob/groups", "/admin/users/bob/email", "/admin/wiki/timezone", "/admin/wiki/listed-spaces", "/groups/includes",
		"/groups/dev/people", "/spaces/team/members", "/spaces/team/title", "/spaces/team/listed", "/spaces/team/archive",
		"/spaces/private/diary/title", "/assistant/revoke", "/appearance", "/tasks/follow-list", "/api/editor-choice",
	} {
		for what, body := range map[string]io.Reader{
			"broken off": io.MultiReader(strings.NewReader("group=dev&x="), iotest.ErrReader(io.ErrUnexpectedEOF)),
			"garbled":    strings.NewReader("group=dev&groups=%zz&includes=%zz&kind=%zz"),
		} {
			w := formBodyPost(h, cookie, target, body, true)
			if w.Code != http.StatusBadRequest || w.Body.String() != "Bad Request\n" || w.Header().Get("Set-Cookie") != "" {
				t.Errorf("%s %s: %d %.100s", target, what, w.Code, w.Body)
			}
			if now := kept(); now != was {
				t.Errorf("%s %s changed the settings:\n%s", target, what, now)
				was = now
			}
		}
	}
}

// A garbled field beside good ones isn't one left out either: what it would
// have narrowed (only me, a section, no longer watched, what an assistant
// may do) never comes out wider. A script's JSON sent as a form is still read.
func TestAGarbledFieldIsNotLeftOut(t *testing.T) {
	t.Parallel()
	const old = "# Notes\n\n## A\n\none\n\n## B\n\ntwo\n"
	hash := people.HashPassword("pw")
	wk, path := wikitest.ConfigWiki(t, "[user alice]\npassword = "+hash+"\ngroups = dev\nmcp-token = "+people.HashToken("alices-token")+"\n[group dev]\nowners = alice\n")
	wikitest.Set(t, &wk.Store.Cfg.Mail.Spool, true) // for the mail routes
	h, cookie := web(wk).NewHandler(), gateSession(t, wk, "alice")
	if w := formBodyPost(h, cookie, "/edit/main/notes", strings.NewReader(url.Values{"content": {old}}.Encode()), true); w.Code != http.StatusFound {
		t.Fatalf("the page isn't made: %d %.200s", w.Code, w.Body)
	}
	settings, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for target, form := range map[string]string{
		"/new":              "slug=secret&private=%zz",
		"/edit/main/notes":  "content=x&file_hash=" + mdtext.ContentHash(old) + "&end_char=20&start_char=%zz",
		"/tasks/new-list":   "name=secret&private=%zz",
		"/groups":           "name=ops&people=%zz",
		"/spaces":           "name=diary&title=Mine&for=%zz",
		"/watch":            "page=main/notes&on=%zz",
		"/assistant/token":  "password=pw&kind=%zz",
		"/password":         "current=pw&password=%zz",
		"/email":            "password=pw&email=a@example.org&remove=%zz",
		"/oauth/authorize":  "answer=allow&may=%zz",
		"/updates/read":     "mention=%zz",
		"/updates/unread":   "mention=%zz",
		"/notifications":    "mail=%zz",
		"/api/commit-all":   "x=%zz",
		"/tasks/share-list": "list=mine&for=%zz",
	} {
		w := formBodyPost(h, cookie, target, strings.NewReader(form), true)
		if w.Code != http.StatusBadRequest || w.Body.String() != "Bad Request\n" {
			t.Errorf("%s: %d %.100s", target, w.Code, w.Body)
		}
	}
	if now, err := os.ReadFile(path); err != nil || string(now) != string(settings) {
		t.Errorf("the settings changed (%v):\n%s", err, now)
	}
	if got, err := wk.Pages.PageText(nil, "main/notes"); err != nil || got != old {
		t.Errorf("the page is %q (%v)", got, err)
	}
	if _, err := wk.Pages.PageText(nil, "main/secret"); err == nil {
		t.Error("a page asked for as private was made for everyone")
	}
	for _, target := range []string{"/api/tasks/lists", "/api/tasks/settings", "/api/tasks/import", "/api/commit-file"} {
		if w := formBodyPost(h, cookie, target, strings.NewReader(`{"name": "50%zz"}`), true); w.Body.String() == "Bad Request\n" {
			t.Errorf("%s: JSON sent as a form isn't read: %d", target, w.Code)
		}
	}
}

// A script's multipart form is read where none named means all or none: a
// connection's change and the mail choices take what it says.
func TestAScriptsFormIsReadWhole(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("pw")+"\nemail = alice@example.org\n")
	wikitest.Set(t, &wk.Store.Cfg.Mail.Spool, true)
	_, id, err := wk.Access.NewGrant("alice", "Claude", "", "claude.ai", access.Less{}, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	h, cookie := web(wk).NewHandler(), gateSession(t, wk, "alice")
	post := func(target string, pairs ...string) {
		body, kind := pageUserForm(t, true, pairs...)
		r := httptest.NewRequest("POST", target, strings.NewReader(body))
		r.Host = "localhost"
		r.Header.Set("Content-Type", kind)
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		if h.ServeHTTP(w, r); w.Code != http.StatusSeeOther {
			t.Errorf("%s: %d %.200s", target, w.Code, w.Body)
		}
	}
	post("/assistant/connections/"+id+"/change", "may", "read")
	if g, ok := wk.Access.UserGrant("alice", id); !ok || !g.Less.ReadOnly {
		t.Errorf("the connection still writes: %+v %v", g, ok)
	}
	post("/notifications", "mail", "assigned")
	if !wk.News.Mails(wk.Store.Settings(), "alice", "assigned") {
		t.Error("the mail chosen is off")
	}
}

// OAuth's own doors answer a form they can't read whole as JSON, and use
// nothing up: the code sent along still works, the connection stands.
func TestOAuthAnswersAFormNotReadInItsOwnWords(t *testing.T) {
	t.Parallel()
	_, sv, h, _, clientID := oauthFlowSetup(t)
	code := oauthFlowCode(sv, clientID)
	whole := oauthFlowExchange(clientID, code)
	cut := oauthFlowExchange(clientID, code)
	cut.Del("code_verifier")
	for _, c := range []struct {
		target, body string
		status       int
	}{
		{"/oauth/token", cut.Encode() + "&code_verifier=%zz", http.StatusBadRequest},
		{"/oauth/token", cut.Encode() + "&x=" + strings.Repeat("x", bodyMax), http.StatusRequestEntityTooLarge},
		{"/oauth/revoke", "token=t&client_id=%zz", http.StatusBadRequest},
	} {
		r := httptest.NewRequest("POST", c.target, io.NopCloser(strings.NewReader(c.body)))
		r.Host = oauthFlowHost
		r.Header.Set("Content-Type", formBodyKind)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if got := oauthFlowJSON(t, w); w.Code != c.status || got["error"] != "invalid_request" {
			t.Errorf("%s: %d %v, want %d", c.target, w.Code, got, c.status)
		}
	}
	if w := oauthFlowDo(h, "POST", "/oauth/token", "192.0.2.1", nil, whole); w.Code != http.StatusOK {
		t.Errorf("the code after them: %d %s", w.Code, w.Body)
	}
}
