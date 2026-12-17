package web

import (
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/asker"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// editingWebOthers: the others the poll's answer a names as editing.
func editingWebOthers(a map[string]any) []any {
	others, _ := a["editing"].([]any)
	return others
}

// An editor's poll notes its user as editing the page, on the section its
// h heads, and answers who else is; a save on leaving, Done and a poll on
// leaving drop the asker. Who is noted and told is Pages.SeenEditing's and EditingNow's
// (TestEditingNowIsToldWhoSeesThePage).
func TestAnEditorsPollSaysWhoElseIsEditing(t *testing.T) {
	p := "# P\n\none\n\n## Setup\n\ntwo\n"
	wk, sv := draftNoteWiki(t, map[string]string{"p": p})
	at := wikitest.Clock(t, wk, time.Unix(2_000_000, 0))
	if _, a := pageHashAsk(t, wk, "bob", "p", url.Values{"h": {"## Setup"}}); a["editing"] != nil || a["file_hash"] != mdtext.ContentHash(p) {
		t.Fatalf("bob alone: %v", a)
	}
	_, a := pageHashAsk(t, wk, "alice", "p", url.Values{"hash": {mdtext.ContentHash(p)}})
	if want := []any{map[string]any{"name": "bob", "section": "Setup"}}; !reflect.DeepEqual(editingWebOthers(a), want) {
		t.Errorf("to alice: %v, want %v", a, want)
	}
	if _, a = pageHashAsk(t, wk, "bob", "p", nil); !reflect.DeepEqual(editingWebOthers(a), []any{map[string]any{"name": "alice"}}) {
		t.Errorf("to bob: %v", a)
	}
	mine := "# P\n\none, bob's\n\n## Setup\n\ntwo\n"
	leave := url.Values{"content": {mine}, "file_hash": {mdtext.ContentHash(p)}, "leaving": {"1"}}
	if w := saveChangedPost(wk, "bob", "/api/save/p", leave, underPagesLock(sv, sv.apiSave)); w.Code != 200 {
		t.Fatalf("bob's save on leaving: %d %s", w.Code, w.Body)
	}
	if _, a = pageHashAsk(t, wk, "alice", "p", nil); a["editing"] != nil {
		t.Errorf("after bob's save on leaving: %v", a)
	}
	pageHashAsk(t, wk, "bob", "p", nil)
	done := url.Values{"content": {mine}, "file_hash": {mdtext.ContentHash(mine)}}
	if w := saveChangedPost(wk, "bob", "/edit/p", done, underPagesLock(sv, sv.savePage)); w.Code >= 400 {
		t.Fatalf("bob's Done: %d %s", w.Code, w.Body)
	}
	if _, a = pageHashAsk(t, wk, "alice", "p", nil); a["editing"] != nil {
		t.Errorf("after bob's Done: %v", a)
	}
	pageHashAsk(t, wk, "bob", "p", nil)
	if _, a = pageHashAsk(t, wk, "bob", "p", url.Values{"leaving": {"1"}}); a["file_hash"] == nil {
		t.Errorf("bob's poll on leaving: %v", a)
	}
	if _, a = pageHashAsk(t, wk, "alice", "p", nil); a["editing"] != nil {
		t.Errorf("after bob's poll on leaving: %v", a)
	}
	pageHashAsk(t, wk, "bob", "p", nil)
	*at = at.Add(31 * time.Second)
	if _, a = pageHashAsk(t, wk, "alice", "p", nil); a["editing"] != nil {
		t.Errorf("31 s after bob's last poll: %v", a)
	}
}

// A page whose draft's writer has its editor open says "bob is editing
// now" in place of "bob's edits, not saved yet", until 30 s after his
// editor's last poll; never to the writer himself.
func TestDraftNoteSaysWhoIsEditingNow(t *testing.T) {
	wk, sv := draftNoteWiki(t, map[string]string{"p": "# P\n"})
	at := wikitest.Clock(t, wk, time.Unix(2_000_000, 0))
	draftNoteAutoSave(t, sv, "bob", "p", "# P\n\nbob typed\n")
	alice, bob := &shared.Req{User: asker.User("alice")}, &shared.Req{User: asker.User("bob")}
	if d := draftNoteRow(sv, alice, "p", true).Draft; d == nil || d.Now {
		t.Fatalf("before bob's poll: %+v", d)
	}
	pageHashAsk(t, wk, "bob", "p", nil)
	if d := draftNoteRow(sv, alice, "p", true).Draft; d == nil || !d.Now || d.By != "bob" {
		t.Errorf("while bob edits: %+v", d)
	}
	row := string(macro("file_row", draftNoteRow(sv, alice, "p", true)))
	if !strings.Contains(row, "bob is editing now · <a") || strings.Contains(row, "not saved yet") {
		t.Errorf("the row while bob edits: %s", row)
	}
	if d := draftNoteRow(sv, bob, "p", true).Draft; d == nil || d.Now || !d.Own {
		t.Errorf("to bob himself: %+v", d)
	}
	*at = at.Add(31 * time.Second)
	if d := draftNoteRow(sv, alice, "p", true).Draft; d == nil || d.Now {
		t.Errorf("31 s on: %+v", d)
	}
}
