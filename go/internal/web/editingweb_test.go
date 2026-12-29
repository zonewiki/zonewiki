package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/asker"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// editingWebOthers: the others the poll's answer a names as editing.
func editingWebOthers(a map[string]any) []any {
	others, _ := a["editing"].([]any)
	return others
}

// An editor's poll notes its user as editing the page, on the section its
// h heads, and answers who else is; a save on leaving, Done and a poll on
// leaving drop the asker. Who is noted and told is Pages.SeenEditing's and EditingAt's
// (TestEditingNowIsToldWhoSeesThePage).
func TestAnEditorsPollSaysWhoElseIsEditing(t *testing.T) {
	t.Parallel()
	p := "# P\n\none\n\n## Setup\n\ntwo\n"
	wk, sv := draftNoteWiki(t, map[string]string{"main/p": p})
	at := wikitest.Clock(t, wk, time.Unix(2_000_000, 0))
	if _, a := pageHashAsk(t, wk, "bob", "main/p", url.Values{"h": {"## Setup"}}); a["editing"] != nil || a["file_hash"] != mdtext.ContentHash(p) {
		t.Fatalf("bob alone: %v", a)
	}
	_, a := pageHashAsk(t, wk, "alice", "main/p", url.Values{"hash": {mdtext.ContentHash(p)}})
	if want := []any{map[string]any{"name": "bob", "section": "Setup"}}; !reflect.DeepEqual(editingWebOthers(a), want) {
		t.Errorf("to alice: %v, want %v", a, want)
	}
	if _, a = pageHashAsk(t, wk, "bob", "main/p", nil); !reflect.DeepEqual(editingWebOthers(a), []any{map[string]any{"name": "alice"}}) {
		t.Errorf("to bob: %v", a)
	}
	mine := "# P\n\none, bob's\n\n## Setup\n\ntwo\n"
	leave := url.Values{"content": {mine}, "file_hash": {mdtext.ContentHash(p)}, "leaving": {"1"}}
	if w := postForm(underPagesLock(sv, sv.apiSave), "bob", "/api/save/main/p", "main/p", leave); w.Code != 200 {
		t.Fatalf("bob's save on leaving: %d %s", w.Code, w.Body)
	}
	if _, a = pageHashAsk(t, wk, "alice", "main/p", nil); a["editing"] != nil {
		t.Errorf("after bob's save on leaving: %v", a)
	}
	pageHashAsk(t, wk, "bob", "main/p", nil)
	done := url.Values{"done": {"1"}, "content": {mine}, "file_hash": {mdtext.ContentHash(mine)}}
	if w := postForm(underPagesLock(sv, sv.apiSave), "bob", "/api/save/main/p", "main/p", done); w.Code != 200 {
		t.Fatalf("bob's Done: %d %s", w.Code, w.Body)
	}
	if _, a = pageHashAsk(t, wk, "alice", "main/p", nil); a["editing"] != nil {
		t.Errorf("after bob's Done: %v", a)
	}
	pageHashAsk(t, wk, "bob", "main/p", nil)
	done.Set("done", "1")
	if w := postForm(underPagesLock(sv, sv.apiSave), "bob", "/api/save/main/p", "main/p", done); w.Code != 200 {
		t.Fatalf("bob's Done by the save API: %d %s", w.Code, w.Body)
	}
	if _, a = pageHashAsk(t, wk, "alice", "main/p", nil); a["editing"] != nil {
		t.Errorf("after bob's Done by the save API: %v", a)
	}
	pageHashAsk(t, wk, "bob", "main/p", nil)
	if _, a = pageHashAsk(t, wk, "bob", "main/p", url.Values{"leaving": {"1"}}); a["file_hash"] == nil {
		t.Errorf("bob's poll on leaving: %v", a)
	}
	if _, a = pageHashAsk(t, wk, "alice", "main/p", nil); a["editing"] != nil {
		t.Errorf("after bob's poll on leaving: %v", a)
	}
	pageHashAsk(t, wk, "bob", "main/p", nil)
	*at = at.Add(31 * time.Second)
	if _, a = pageHashAsk(t, wk, "alice", "main/p", nil); a["editing"] != nil {
		t.Errorf("31 s after bob's last poll: %v", a)
	}
}

// A page whose draft's writer has its editor open says "bob is editing
// now" in place of "bob's edits, not saved yet", until 30 s after his
// editor's last poll; never to the writer himself.
func TestDraftNoteSaysWhoIsEditingNow(t *testing.T) {
	t.Parallel()
	wk, sv := draftNoteWiki(t, map[string]string{"main/p": "# P\n"})
	at := wikitest.Clock(t, wk, time.Unix(2_000_000, 0))
	draftNoteAutoSave(t, sv, "bob", "main/p", "# P\n\nbob typed\n")
	alice, bob := &shared.Req{User: asker.User("alice")}, &shared.Req{User: asker.User("bob")}
	if d := draftNoteRow(sv, alice, "main/p", true).Draft; d == nil || d.Now != "" {
		t.Fatalf("before bob's poll: %+v", d)
	}
	pageHashAsk(t, wk, "bob", "main/p", nil)
	if d := draftNoteRow(sv, alice, "main/p", true).Draft; d == nil || d.Words != "bob is editing now" || d.Now != "" {
		t.Errorf("while bob edits: %+v", d)
	}
	row := string(macro("page_changed", draftNoteRow(sv, alice, "main/p", true)))
	if !strings.Contains(row, "bob is editing now · <a") || strings.Contains(row, "not saved yet") {
		t.Errorf("the row while bob edits: %s", row)
	}
	if d := draftNoteRow(sv, bob, "main/p", true).Draft; d == nil || d.Now != "" || !d.Own {
		t.Errorf("to bob himself: %+v", d)
	}
	*at = at.Add(31 * time.Second)
	if d := draftNoteRow(sv, alice, "main/p", true).Draft; d == nil || d.Now != "" || d.Words != "bob's edits, not saved yet" {
		t.Errorf("31 s on: %+v", d)
	}
}

// In sharing mode a page not for sharing is refused before whose edits it
// has not saved yet, who is editing it and on which section are asked: its
// view, its editor and an open editor's poll tell nothing of it, though
// the poll holds an older text. With sharing off each does.
func TestAPageNotForSharingTellsNoEditorOrEdits(t *testing.T) {
	t.Parallel()
	p := "---\ntags: noshare\n---\n# Quince\n\n## Walnut\n\nold\n"
	wk, sv := draftNoteWiki(t, map[string]string{"main/p": p})
	wk.Store.Settings().NoshareTags = map[string]bool{"noshare": true}
	wikitest.Clock(t, wk, time.Unix(2_000_000, 0))
	draftNoteAutoSave(t, sv, "bob", "main/p", p+"\nbob typed\n")
	pageHashAsk(t, wk, "bob", "main/p", url.Values{"h": {"## Walnut"}})
	h, session := sv.NewHandler(), gateSession(t, wk, "alice")
	for _, c := range []struct {
		method, target string
		tells          []string
	}{
		{"GET", "/page/main/p", []string{"Walnut", "bob typed", "bob is editing now"}},
		{"GET", "/edit/main/p", []string{"Walnut", "bob typed"}},
		{"POST", "/api/page-hash/main/p?hash=x", []string{"Walnut", "bob typed", `"name":"bob"`, `"section":"Walnut"`}},
	} {
		off := sessionDo(h, session, c.method, c.target, "", nil).Body.String()
		for _, word := range c.tells {
			if !strings.Contains(off, word) {
				t.Errorf("%s %s, sharing off, doesn't tell %q: %.300s", c.method, c.target, word, off)
			}
		}
		on := sessionDo(h, session, c.method, c.target, "", nil, "Cookie", "zone-sharing=1").Body.String()
		if !strings.Contains(on, "Hidden page") {
			t.Errorf("%s %s, sharing, isn't refused: %.300s", c.method, c.target, on)
		}
		for _, word := range []string{"Quince", "Walnut", "bob"} {
			if strings.Contains(on, word) {
				t.Errorf("%s %s, sharing, tells %q", c.method, c.target, word)
			}
		}
	}
}

// The section told is a heading of the page as it stands, by its text
// without marks, a setext one too; a heading line the page hasn't (made
// up, or gone) tells the page alone.
func TestAnEditorsSectionIsAHeadingOfThePage(t *testing.T) {
	t.Parallel()
	p := "# P\n\nSetup\n-----\n\nBeds.\n\n## **Plan** it\n\nx\n"
	wk, _ := draftNoteWiki(t, map[string]string{"main/p": p})
	wikitest.Clock(t, wk, time.Unix(2_000_000, 0))
	for h, want := range map[string]any{"Setup": "Setup", "## **Plan** it": "Plan it", "# alice is deleting this page": nil} {
		pageHashAsk(t, wk, "bob", "main/p", url.Values{"h": {h}})
		others := editingWebOthers(pageHashAskAnswer(t, wk, "alice", "main/p"))
		if len(others) != 1 || others[0].(map[string]any)["section"] != want {
			t.Errorf("h %q: %v, want the section %v", h, others, want)
		}
	}
}

// pageHashAskAnswer: user's poll of slug without hash, its answer.
func pageHashAskAnswer(t *testing.T, wk *wiki.Wiki, user, slug string) map[string]any {
	t.Helper()
	_, a := pageHashAsk(t, wk, user, slug, nil)
	return a
}

// The poll notes and drops only as a write does, behind the Origin
// check: a link to it followed from another site (a GET, which carries
// the session's cookie) and a post from another site note no one, and
// no line.
func TestAnEditorsPollFromAnotherSiteNotesNoOne(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	text := "# P\n"
	wikitest.ByHand(t, wk, "main/p.md", &text)
	at := wikitest.Clock(t, wk, time.Unix(2_000_000, 0))
	h := gateSignedIn(t, wk)
	wk.Store.Settings().Users["bob"] = &wiki.User{Name: "bob"}
	bob := &shared.Req{User: asker.User("bob")}
	query := "h=%23%20made%20up"
	ask := func(method, origin string) int {
		r := httptest.NewRequest(method, "http://localhost/api/page-hash/main/p?"+query, nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if code := ask("GET", ""); wk.Pages.IsEditingNow(bob, "main/p", "alice", *at) {
		t.Errorf("a link followed (GET, %d) noted alice", code)
	}
	if code := ask("POST", "https://elsewhere.test"); code != http.StatusForbidden || wk.Pages.IsEditingNow(bob, "main/p", "alice", *at) {
		t.Errorf("a post from another site: %d, noted %v", code, wk.Pages.IsEditingNow(bob, "main/p", "alice", *at))
	}
	if code := ask("POST", "http://localhost"); code != http.StatusOK || !wk.Pages.IsEditingNow(bob, "main/p", "alice", *at) {
		t.Errorf("the editor's own poll: %d, not noted", code)
	}
	alicesLine := func() *int {
		others := wk.Pages.EditingAt(bob, "main/p", "# P\n", "", false, *at)
		if len(others) != 1 {
			t.Fatalf("alice not noted: %v", others)
		}
		return others[0].Line
	}
	query = "hash=" + mdtext.ContentHash("# P\n") + "&at=1"
	if code := ask("POST", "https://elsewhere.test"); code != http.StatusForbidden || alicesLine() != nil {
		t.Errorf("a line posted from another site: %d, noted %v", code, alicesLine())
	}
	if code := ask("POST", "http://localhost"); code != http.StatusOK || alicesLine() == nil || *alicesLine() != 1 {
		t.Errorf("a line in the editor's own poll: %d, noted %v", code, alicesLine())
	}
}

// The line alice's caret is in comes to bob in his poll's answer, in his
// frame: the page's line, his section's, none outside his section, 0
// told; none to an h sent empty (a section's editor whose heading line
// was blanked holds a section, not the page), nor is his own line noted
// then; whatever hash he holds (the answer's file_hash says which text).
// Which lines are noted and told is Pages.SeenEditing's and EditingAt's
// (TestAnEditorsPlaceIsALineOfThePage).
func TestAnEditorsPlaceComesToTheOthers(t *testing.T) {
	t.Parallel()
	p := "# P\n\none\n\n## Setup\n\ntwo\n"
	wk, _ := draftNoteWiki(t, map[string]string{"main/p": p})
	wikitest.Clock(t, wk, time.Unix(2_000_000, 0))
	held := mdtext.ContentHash(p)
	pageHashAsk(t, wk, "alice", "main/p", url.Values{"hash": {held}, "h": {"## Setup"}, "at": {"2"}})
	for _, c := range []struct {
		q    url.Values
		want map[string]any
	}{
		{nil, map[string]any{"name": "alice", "section": "Setup", "line": 6.0}},
		{url.Values{"h": {"## Setup"}, "hash": {held}}, map[string]any{"name": "alice", "section": "Setup", "line": 2.0}},
		{url.Values{"h": {"# P"}}, map[string]any{"name": "alice", "section": "Setup"}},
		{url.Values{"h": {""}}, map[string]any{"name": "alice", "section": "Setup"}},                 // a section's editor whose heading line was blanked
		{url.Values{"h": {""}, "hash": {held}}, map[string]any{"name": "alice", "section": "Setup"}}, // with its hash too
		{url.Values{"hash": {mdtext.ContentHash("# P\n")}}, map[string]any{"name": "alice", "section": "Setup", "line": 6.0}},
	} {
		if _, a := pageHashAsk(t, wk, "bob", "main/p", c.q); !reflect.DeepEqual(editingWebOthers(a), []any{c.want}) {
			t.Errorf("bob asking %v: %v, want %v", c.q, a, c.want)
		}
	}
	pageHashAsk(t, wk, "bob", "main/p", url.Values{"h": {""}, "hash": {held}, "at": {"0"}})
	if _, a := pageHashAsk(t, wk, "alice", "main/p", nil); !reflect.DeepEqual(editingWebOthers(a), []any{map[string]any{"name": "bob"}}) {
		t.Errorf("bob's line with an empty h, noted as the page's: %v", a)
	}
	pageHashAsk(t, wk, "alice", "main/p", url.Values{"hash": {held}, "at": {"0"}})
	if _, a := pageHashAsk(t, wk, "bob", "main/p", nil); !reflect.DeepEqual(editingWebOthers(a), []any{map[string]any{"name": "alice", "line": 0.0}}) {
		t.Errorf("alice on the first line: %v", a)
	}
	pageHashAsk(t, wk, "alice", "main/p", url.Values{"hash": {held}, "at": {"0"}, "leaving": {"1"}})
	if _, a := pageHashAsk(t, wk, "bob", "main/p", nil); a["editing"] != nil {
		t.Errorf("after alice left: %v", a)
	}
}
