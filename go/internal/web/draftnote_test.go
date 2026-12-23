package web

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// draftNoteWiki: a git wiki of alice and bob whose pages are committed
// as given, and its server.
func draftNoteWiki(t *testing.T, pages map[string]string) (*wiki.Wiki, *Server) {
	t.Helper()
	wikitest.OnDiskOnly(t, "a hand edit on disk")
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	storetest.GitOn(t, wk.Store)
	var paths []string
	for slug, text := range pages {
		wikitest.WritePageNow(t, wk, slug, text)
		paths = append(paths, filepath.Join(wk.Store.Cfg.Data, slug+".md"))
	}
	if err := wikitest.LandFiles(wk, "", "Add the pages", paths...); err != nil {
		t.Fatal(err)
	}
	return wk, web(wk)
}

// draftNoteAutoSave: user's editor on slug opened and its text auto-saved
// as the browser does (/edit, then /api/save): a draft in user's name.
func draftNoteAutoSave(t *testing.T, sv *Server, user, slug, text string) {
	t.Helper()
	r := withUser(httptest.NewRequest("GET", "/edit/"+slug, nil), user)
	r.SetPathValue("slug", slug)
	w := httptest.NewRecorder()
	sv.editPage(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("%s's editor of %s: %d", user, slug, w.Code)
	}
	form := url.Values{"content": {text}, "file_hash": {editNewStaleForm(w.Body.String(), "file_hash")}}
	r = withUser(httptest.NewRequest("POST", "/api/save/"+slug, strings.NewReader(form.Encode())), user)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetPathValue("slug", slug)
	w = httptest.NewRecorder()
	underPagesLock(sv, sv.apiSave)(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("%s's auto-save of %s: %d %.300s", user, slug, w.Code, w.Body.String())
	}
}

// draftNoteRow: what sv says of slug's file for rq (fileRow), in the view
// (commits) or the editor.
func draftNoteRow(sv *Server, rq *shared.Req, slug string, commits bool) fileRowView {
	return sv.fileRow(rq, pageFrame{Slug: slug}, sv.wk.Access.PagePathKey(slug), "# "+slug+"\n", commits)
}

// A page's text not yet in a version says whose edits it is in place of
// "uncommitted": the reader's own with Continue editing and Save as a
// version, another's by name with the changes a link away. Nothing to a
// visitor reading, in sharing mode or in the editor, and nothing where
// the draft is ticks alone or no writer is noted (a hand edit): there the
// row says "uncommitted" as before. Who is told is Pages.DraftWriters'
// (TestDraftWriterIsToldWhoSeesThePage, on both stores).
func TestDraftNoteSaysWhoseEdits(t *testing.T) {
	wk, sv := draftNoteWiki(t, map[string]string{"main/p": "# P\n", "main/t": "# T\n\n- [ ] one\n", "main/h": "# H\n"})
	draftNoteAutoSave(t, sv, "bob", "main/p", "# P\n\nbob typed\n")
	draftNoteAutoSave(t, sv, "bob", "main/t", "# T\n\n- [x] one <!--d:2026-12-17T09:00:00-->\n")
	wikitest.WritePageNow(t, wk, "main/h", "# H\n\nby hand\n")
	alice, bob := &shared.Req{User: asker.User("alice")}, &shared.Req{User: asker.User("bob")}
	for _, c := range []struct {
		name    string
		rq      *shared.Req
		slug    string
		commits bool
		want    *draftView
	}{
		{"own", bob, "main/p", true, &draftView{Own: true, Words: "Your edits, not saved yet", Slug: "main/p", Edit: true}},
		{"another's", alice, "main/p", true, &draftView{Words: "bob's edits, not saved yet", Slug: "main/p"}},
		{"a visitor reading", &shared.Req{User: asker.User(store.Visitor)}, "main/p", true, nil},
		{"sharing mode", &shared.Req{User: asker.User("alice"), Sharing: true}, "main/p", true, nil},
		{"in the editor", alice, "main/p", false, nil},
		{"ticks alone", alice, "main/t", true, nil},
		{"no writer noted", alice, "main/h", true, nil},
	} {
		row := draftNoteRow(sv, c.rq, c.slug, c.commits)
		if (row.Draft == nil) != (c.want == nil) || row.Draft != nil && *row.Draft != *c.want {
			t.Errorf("%s: %+v, want %+v", c.name, row.Draft, c.want)
		}
		if c.commits && c.rq.User.Name != store.Visitor && row.Commit == nil {
			t.Errorf("%s: no Commit for a page not committed", c.name)
		}
	}
	other := html.UnescapeString(string(macro("page_changed", draftNoteRow(sv, alice, "main/p", true))))
	if !strings.Contains(other, "bob's edits, not saved yet") || !strings.Contains(other, `href="/diff-uncommitted/main/p"`) || strings.Contains(other, "uncommitted</") {
		t.Errorf("another's draft's row: %s", other)
	}
	own := string(macro("page_changed", draftNoteRow(sv, bob, "main/p", true)))
	if !strings.Contains(own, "Your edits, not saved yet") || !strings.Contains(own, `href="/edit/main/p"`) ||
		!strings.Contains(own, ` data-version>`) || !strings.Contains(own, ">Save as a version</button>") {
		t.Errorf("one's own draft's row: %s", own)
	}
	if hand := string(macro("page_changed", draftNoteRow(sv, alice, "main/h", true))); !strings.Contains(hand, " — uncommitted") || strings.Contains(hand, "not saved yet") {
		t.Errorf("a hand edit's row: %s", hand)
	}
}

// A draft of several writers names them all, the last writer last: to
// one of them as "Your and bob's edits" with Continue editing and Save as
// a version, to anyone else as "alice's and bob's edits"; a public
// wiki's visitor among them as "a visitor", no name; who of the others
// has the editor open after the words, in their place where that is
// every writer; none told is no note.
func TestDraftNoteNamesEveryWriter(t *testing.T) {
	t.Parallel()
	none := func(string) bool { return false }
	only := func(names ...string) func(string) bool {
		return func(n string) bool { return slices.Contains(names, n) }
	}
	for _, c := range []struct {
		name    string
		reader  string
		writers []string
		editing func(string) bool
		want    *draftView
	}{
		{"none told", "alice", nil, none, nil},
		{"one's own alone", "alice", []string{"alice"}, none, &draftView{Own: true, Words: "Your edits, not saved yet"}},
		{"one's own and another's", "alice", []string{"alice", "bob"}, none, &draftView{Own: true, Words: "Your and bob's edits, not saved yet"}},
		{"another's and one's own", "alice", []string{"bob", "alice"}, none, &draftView{Own: true, Words: "Your and bob's edits, not saved yet"}},
		{"two others'", "carol", []string{"alice", "bob"}, none, &draftView{Words: "alice's and bob's edits, not saved yet"}},
		{"three others'", "dan", []string{"alice", "bob", "carol"}, none, &draftView{Words: "alice's, bob's and carol's edits, not saved yet"}},
		{"a visitor's", "alice", []string{store.Visitor}, none, &draftView{Words: "A visitor's edits, not saved yet"}},
		{"a visitor's and another's", "alice", []string{store.Visitor, "bob"}, none, &draftView{Words: "A visitor's and bob's edits, not saved yet"}},
		{"another's and a visitor's", "alice", []string{"bob", store.Visitor}, none, &draftView{Words: "bob's and a visitor's edits, not saved yet"}},
		{"a visitor's and one's own", "alice", []string{store.Visitor, "alice"}, none, &draftView{Own: true, Words: "Your and a visitor's edits, not saved yet"}},
		{"one other editing", "carol", []string{"alice", "bob"}, only("bob"), &draftView{Words: "alice's and bob's edits, not saved yet", Now: "bob is editing now"}},
		{"every other editing", "carol", []string{"alice", "bob"}, only("alice", "bob"), &draftView{Words: "alice and bob are editing now"}},
		{"the other editing, to a writer", "alice", []string{"alice", "bob"}, only("alice", "bob"), &draftView{Own: true, Words: "Your and bob's edits, not saved yet", Now: "bob is editing now"}},
		{"a visitor's is never editing", "carol", []string{store.Visitor, "bob"}, only(store.Visitor, "bob"), &draftView{Words: "A visitor's and bob's edits, not saved yet", Now: "bob is editing now"}},
	} {
		d := draftBy(c.reader, c.writers, c.editing)
		if (d == nil) != (c.want == nil) || d != nil && *d != *c.want {
			t.Errorf("%s: %+v, want %+v", c.name, d, c.want)
		}
	}
	row := html.UnescapeString(string(macro("page_changed", fileRowView{Changed: &changedView{Rel: "just now"}, Draft: &draftView{Words: "alice's and bob's edits, not saved yet", Now: "bob is editing now", Slug: "v"}})))
	if !strings.Contains(row, "— alice's and bob's edits, not saved yet · bob is editing now · <a href=\"/diff-uncommitted/v\">see changes</a>") {
		t.Errorf("others' draft's row: %s", row)
	}
}

// Two users' auto-saves in turn on a page are one draft whose row names
// both, to each of them as their own and to a third as others'.
func TestDraftNoteOfTwoWritersSavingInTurn(t *testing.T) {
	wk, sv := draftNoteWiki(t, map[string]string{"main/p": "# P\n"})
	wikitest.WithUsers(t, wk, "alice", "bob", "carol")
	draftNoteAutoSave(t, sv, "alice", "main/p", "# P\n\nalice typed\n")
	draftNoteAutoSave(t, sv, "bob", "main/p", "# P\n\nalice typed\n\nbob typed\n")
	for user, want := range map[string]*draftView{
		"alice": {Own: true, Words: "Your and bob's edits, not saved yet", Slug: "main/p", Edit: true},
		"bob":   {Own: true, Words: "Your and alice's edits, not saved yet", Slug: "main/p", Edit: true},
		"carol": {Words: "alice's and bob's edits, not saved yet", Slug: "main/p"},
	} {
		if d := draftNoteRow(sv, &shared.Req{User: asker.User(user)}, "main/p", true).Draft; d == nil || *d != *want {
			t.Errorf("to %s: %+v, want %+v", user, d, want)
		}
	}
	for _, rq := range []*shared.Req{{User: asker.User(store.Visitor)}, {User: asker.User("carol"), Sharing: true}} {
		if d := draftNoteRow(sv, rq, "main/p", true).Draft; d != nil {
			t.Errorf("to %+v: %+v", rq, d)
		}
	}
}

// A public wiki's visitor's draft is "A visitor's edits", unnamed, with
// the changes a link away; none told is no note.
func TestDraftNoteNamesNoVisitor(t *testing.T) {
	t.Parallel()
	d := draftBy("alice", []string{store.Visitor}, func(string) bool { return true })
	if d == nil || d.Own || d.Words != "A visitor's edits, not saved yet" || d.Now != "" {
		t.Errorf("a visitor's draft: %+v", d)
	}
	d.Slug = "v"
	row := html.UnescapeString(string(macro("page_changed", fileRowView{Changed: &changedView{Rel: "just now"}, Draft: d})))
	if !strings.Contains(row, "A visitor's edits, not saved yet") || !strings.Contains(row, `href="/diff-uncommitted/v"`) {
		t.Errorf("a visitor's draft's row: %s", row)
	}
}
