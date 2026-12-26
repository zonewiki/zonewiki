package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// editorChoiceWiki: a wiki of alice and bob (editors, alice with an MCP
// token "alices-token") and vera (a viewer), the settings' extra lines
// first, its whole handler and its settings file.
func editorChoiceWiki(t *testing.T, extra string) (*wiki.Wiki, http.Handler, string) {
	t.Helper()
	hash := people.HashPassword("pw")
	wk, path := wikitest.ConfigWiki(t, extra+"[user alice]\npassword = "+hash+"\nmcp-token = "+people.HashToken("alices-token")+
		"\n[user bob]\npassword = "+hash+"\n[user vera]\npassword = "+hash+"\nrole = viewer\n")
	return wk, web(wk).NewHandler(), path
}

// editorChoiceDo: one request through the whole handler, with the session
// of user ("": none) and the header given.
func editorChoiceDo(t *testing.T, wk *wiki.Wiki, h http.Handler, user, method, target string, form url.Values,
	header http.Header) *httptest.ResponseRecorder {
	t.Helper()
	if header == nil {
		header = http.Header{}
	}
	if user != "" {
		header.Set("Cookie", gateSession(t, wk, user).String())
	}
	return gatesDo(t, h, method, "localhost", target, header, form)
}

// editorChoiceFile: user's watch file written as text, an hour old, and
// its path.
func editorChoiceFile(t *testing.T, wk *wiki.Wiki, user, text string) string {
	t.Helper()
	path := wk.Shared.WatchPath(user)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	return path
}

// editorChoiceSame: the file at path still has text and its hour-old time.
func editorChoiceSame(t *testing.T, path, text string) {
	t.Helper()
	b, err := os.ReadFile(path)
	st, _ := os.Stat(path)
	if err != nil || string(b) != text || time.Since(st.ModTime()) < 30*time.Minute {
		t.Errorf("%s changed: %q, %v", filepath.Base(path), b, err)
	}
}

// editorChoiceUnwritable: user's watches loaded (editorChoiceWatches),
// then their file swapped for a folder, so the next change, taken from
// memory, can't be written over it (root or not).
func editorChoiceUnwritable(t *testing.T, wk *wiki.Wiki, user string) {
	t.Helper()
	path := editorChoiceFile(t, wk, user, editorChoiceWatches)
	if !wk.Shared.ChangeWatches(user, func(*shared.Watched) bool { return false }) {
		t.Fatalf("%s's watches weren't loaded", user)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(path, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
}

// The switch pressed in alice's editor under bob's session sets no choice
// of his: refused, his file as it was.
func TestEditorChoiceOfAnotherUsersEditorIsRefused(t *testing.T) {
	t.Parallel()
	wk, h, _ := editorChoiceWiki(t, "")
	bob := editorChoiceFile(t, wk, "bob", editorChoiceWatches)
	w := editorChoiceDo(t, wk, h, "bob", "POST", "/api/editor-choice", url.Values{"editor": {"visual"}}, http.Header{pageUserHeader: {"alice"}})
	if w.Code != http.StatusForbidden {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	editorChoiceSame(t, bob, editorChoiceWatches)
}

const editorChoiceWatches = `{"watch": {"notes": 1}, "mail": ["digest"], "later": {"x": 1}}`

// A choice goes into the file of who is signed in, whatever user the form
// names: bob's file isn't touched, and alice's keeps everything else in it.
func TestEditorChoiceIsTheSessionUsersOwn(t *testing.T) {
	t.Parallel()
	wk, h, _ := editorChoiceWiki(t, "")
	alice := editorChoiceFile(t, wk, "alice", editorChoiceWatches)
	bob := editorChoiceFile(t, wk, "bob", editorChoiceWatches)
	w := editorChoiceDo(t, wk, h, "alice", "POST", "/api/editor-choice", url.Values{"editor": {"visual"}, "user": {"bob"}}, nil)
	if w.Code != http.StatusNoContent {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	editorChoiceSame(t, bob, editorChoiceWatches)
	b, _ := os.ReadFile(alice)
	for _, want := range []string{`"editor": "visual"`, `"notes": 1`, `"digest"`, `"later"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("alice's file has no %s: %s", want, b)
		}
	}
	page := editorChoiceDo(t, wk, h, "alice", "GET", "/edit/main/plans", nil, nil).Body.String()
	if !strings.Contains(page, `data-editor="visual" data-editor-remember="1"`) || !strings.Contains(page, `data-embed-kinds="`) {
		t.Errorf("alice's editor: %s", editorChoiceAttrs(page))
	}
	if page := editorChoiceDo(t, wk, h, "bob", "GET", "/edit/main/plans", nil, nil).Body.String(); !strings.Contains(page, `data-editor="markdown"`) {
		t.Errorf("bob's editor: %s", editorChoiceAttrs(page))
	}
	// Another value is refused, and nothing written.
	w = editorChoiceDo(t, wk, h, "bob", "POST", "/api/editor-choice", url.Values{"editor": {"wysiwyg"}}, nil)
	if w.Code != http.StatusBadRequest {
		t.Errorf("wysiwyg: %d", w.Code)
	}
	editorChoiceSame(t, bob, editorChoiceWatches)
}

// editorChoiceAttrs: the editor's textarea's data attributes as the page
// has them, for a message.
func editorChoiceAttrs(page string) string {
	if i := strings.Index(page, "data-editor"); i >= 0 {
		return page[i:min(len(page), i+200)]
	}
	return "(none)"
}

// Who may not keep a choice is refused before anything is written: a
// viewer (the viewer gate), who isn't signed in, an MCP token (no
// session), and a public wiki's visitor, who gets no file of their own.
func TestEditorChoiceIsRefusedToWhoKeepsNone(t *testing.T) {
	t.Parallel()
	wk, h, _ := editorChoiceWiki(t, "")
	alice := editorChoiceFile(t, wk, "alice", editorChoiceWatches)
	form := url.Values{"editor": {"visual"}, "user": {"alice"}}
	if w := editorChoiceDo(t, wk, h, "vera", "POST", "/api/editor-choice", form, nil); w.Code != http.StatusForbidden {
		t.Errorf("viewer: %d", w.Code)
	}
	if _, err := os.Stat(wk.Shared.WatchPath("vera")); !os.IsNotExist(err) {
		t.Errorf("the viewer's file: %v", err)
	}
	token := http.Header{"Authorization": {"Bearer alices-token"}}
	for _, public := range []string{"", store.PublicView, store.PublicEdit} {
		wk.Store.Cfg.Public = public
		for who, header := range map[string]http.Header{"no one": nil, "a token": token} {
			w := editorChoiceDo(t, wk, h, "", "POST", "/api/editor-choice", form, header)
			if w.Code != http.StatusFound || !strings.HasPrefix(w.Header().Get("Location"), "/login") {
				t.Errorf("%s, public %q: %d %q", who, public, w.Code, w.Header().Get("Location"))
			}
		}
	}
	editorChoiceSame(t, alice, editorChoiceWatches)
	// A visitor edits in the wiki's default and keeps nothing.
	wk.Store.Cfg.Public = store.PublicEdit
	page := editorChoiceDo(t, wk, h, "", "GET", "/edit/main/plans", nil, nil).Body.String()
	if !strings.Contains(page, `data-editor="markdown"`) || strings.Contains(page, "data-editor-remember") {
		t.Errorf("the visitor's editor: %s", editorChoiceAttrs(page))
	}
	// Past the gates too, the route itself keeps nothing for a visitor or
	// no one: "_visitor" would be a file's name.
	sv := web(wk)
	for _, who := range []string{store.Visitor, ""} {
		r := httptest.NewRequest("POST", "/api/editor-choice", strings.NewReader("editor=visual"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		sv.editorChoiceRoute(w, withUser(r, who))
		if w.Code != http.StatusNotFound {
			t.Errorf("%q: %d", who, w.Code)
		}
	}
	if _, err := os.Stat(wk.Shared.WatchPath(store.Visitor)); !os.IsNotExist(err) {
		t.Errorf("the visitor's file: %v", err)
	}
}

// The admin's default: visual sets the line, markdown takes it out, and
// another value is refused with the file as it was.
func TestEditorDefaultIsTheSettingsLine(t *testing.T) {
	t.Parallel()
	wk, _, path := editorChoiceWiki(t, "")
	change(t, wk, func(f *settingsfile.File) { f.Set("alice", "role", people.RoleAdmin) })() // in the file: the change asks it too
	sv := web(wk)
	post := func(editor string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/admin/wiki/editor", strings.NewReader(url.Values{"editor": {editor}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		sv.editorDefaultRoute(w, withUser(r, "alice"))
		return w
	}
	for _, c := range []struct {
		editor string
		line   bool
	}{{"visual", true}, {"markdown", false}} {
		w := post(c.editor)
		b, _ := os.ReadFile(path)
		if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin/wiki?done=editor" ||
			strings.Contains(string(b), "editor = visual") != c.line {
			t.Errorf("%s: %d %q, file %q", c.editor, w.Code, w.Header().Get("Location"), b)
		}
	}
	before, _ := os.ReadFile(path)
	if w := post("wysiwyg"); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "an editor: choose visual") {
		t.Errorf("wysiwyg: %d", w.Code)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Errorf("wysiwyg written: %q", after)
	}
}

// The wiki's default opens the editor for whoever hasn't chosen, a choice
// beats it; a file that can't be read refuses the choice (500, left as it
// is) and opens the default.
func TestEditorChoiceOverTheWikisDefault(t *testing.T) {
	t.Parallel()
	wk, h, _ := editorChoiceWiki(t, "editor = visual\n")
	editorChoiceFile(t, wk, "bob", `{"editor": "markdown"}`)
	alice := editorChoiceFile(t, wk, "alice", "{not json")
	for user, want := range map[string]string{"alice": "visual", "bob": "markdown"} {
		page := editorChoiceDo(t, wk, h, user, "GET", "/edit/main/plans", nil, nil).Body.String()
		if !strings.Contains(page, `data-editor="`+want+`"`) {
			t.Errorf("%s: %s, want %s", user, editorChoiceAttrs(page), want)
		}
	}
	w := editorChoiceDo(t, wk, h, "alice", "POST", "/api/editor-choice", url.Values{"editor": {"markdown"}}, nil)
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "couldn't be read") {
		t.Errorf("unreadable: %d %s", w.Code, w.Body)
	}
	editorChoiceSame(t, alice, "{not json")
}

// The page tells the switch to keep a choice only for who may post one: a
// user, not a viewer (the viewer gate refuses their POST) nor a visitor.
func TestEditorChoiceRememberedOnlyForWhoMayPost(t *testing.T) {
	t.Parallel()
	wk, _, _ := editorChoiceWiki(t, "")
	sv := web(wk)
	for who, want := range map[string]bool{"alice": true, "vera": false, store.Visitor: false} {
		if _, remember, _ := sv.editorChoiceOf(&shared.Req{User: access.AsUser(who)}); remember != want {
			t.Errorf("%s: remember %v", who, remember)
		}
	}
}

// Where the wiki requires a confirmed address, a user without one keeps no
// choice: the email gate refuses the POST, and nothing is written.
func TestEditorChoiceWaitsForAConfirmedAddress(t *testing.T) {
	t.Parallel()
	wk, h, _ := editorChoiceWiki(t, "require-email = yes\n")
	wikitest.Set(t, &wk.Store.Cfg.Mail.Spool, true)
	w := editorChoiceDo(t, wk, h, "bob", "POST", "/api/editor-choice", url.Values{"editor": {"visual"}}, nil)
	if w.Code != http.StatusForbidden {
		t.Errorf("unconfirmed: %d", w.Code)
	}
	if _, err := os.Stat(wk.Shared.WatchPath("bob")); !os.IsNotExist(err) {
		t.Errorf("bob's file: %v", err)
	}
}

// A choice whose file can't be written (a folder in its place) is refused as not saved, not as a file that can't be read.
func TestEditorChoiceNotWrittenSaysNotSaved(t *testing.T) {
	t.Parallel()
	wk, h, _ := editorChoiceWiki(t, "")
	editorChoiceUnwritable(t, wk, "alice")
	w := editorChoiceDo(t, wk, h, "alice", "POST", "/api/editor-choice", url.Values{"editor": {"markdown"}}, nil)
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "couldn't be saved") {
		t.Errorf("unwritable: %d %s", w.Code, w.Body)
	}
}
