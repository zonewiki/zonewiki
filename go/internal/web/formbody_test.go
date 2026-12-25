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
