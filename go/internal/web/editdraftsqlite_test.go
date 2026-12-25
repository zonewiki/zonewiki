package web

// The drafts a user left, as the editor's opening and its saves drop
// them, on git and, in the build with the tag sqlitestore, on SQLite
// (editSavesOnSQLiteOrGit).

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
)

const (
	editDraftText = "# Notes\n\nKept words.\n"
	editDraftB    = "# Notes\n\nTab B's words.\n"
	editDraftA    = "# Notes\n\nTab A's words.\n"
)

// editDraftLeftByB: a wiki whose page notes alice opened (its text kept
// as the editor's base) and left a draft of from a second tab, B, its
// save on leaving refused (keep_left).
func editDraftLeftByB(t *testing.T) (*wiki.Wiki, *Server) {
	t.Helper()
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": editDraftText})
	sv := web(wk)
	hash := wk.Pages.KeepGivenBase(editDraftText)
	w := editSavesSQLitePost(sv, underPagesLock(sv, sv.apiSave), "alice", "/api/save/main/notes", "main/notes", url.Values{"content": {editDraftB}, "file_hash": {hash}, "keep_left": {"1"}})
	if w.Code != http.StatusNoContent {
		t.Fatalf("tab B's draft left: %d %.300s", w.Code, w.Body.String())
	}
	editDraftKept(t, wk, editDraftB)
	return wk, sv
}

// editDraftKept: alice's draft of notes is want ("": none).
func editDraftKept(t *testing.T, wk *wiki.Wiki, want string) {
	t.Helper()
	d, ok := wk.Pages.DraftLeft("alice", "main/notes")
	switch {
	case want == "" && ok:
		t.Errorf("alice's draft still kept: %q", d.Content)
	case want != "" && (!ok || d.Content != want):
		t.Errorf("alice's draft: %v %+v, want %q", ok, d, want)
	}
}

// The editor opened on a page that holds the user's draft drops it under
// the page lock (WithPagesLocked): a draft left by a save route meanwhile is not
// removed between the read and the drop (before: the GET didn't wait).
func TestTheEditorDropsAHeldDraftUnderTheSaveDoor(t *testing.T) {
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": editDraftText})
	sv := web(wk)
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.Pages.LeaveDraft(ph, "alice", "main/notes", editDraftText, ""); err != nil {
			t.Fatal(err)
		}
	})
	done := make(chan int)
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		go func() { done <- pageReadsGet(sv, sv.editPage, "/edit/main/notes", "main/notes").Code }()
		select {
		case code := <-done:
			t.Fatalf("the editor answered (%d) while a save held the door", code)
		case <-time.After(200 * time.Millisecond):
		}
		// A save route, holding the door, leaves a draft from another tab.
		if err := wk.Pages.LeaveDraft(ph, "alice", "main/notes", editDraftB, editDraftText); err != nil {
			t.Fatal(err)
		}
	})
	if code := <-done; code != http.StatusOK {
		t.Errorf("the editor: %d", code)
	}
	editDraftKept(t, wk, editDraftB)
}

// Tab A's auto-save leaves the draft tab B left (not offered to A, nor
// the text A saved), which the next opening offers; A's save of a draft
// it was offered (left_base) drops it (before: any save dropped it).
func TestAnAutoSaveKeepsASecondTabsDraft(t *testing.T) {
	wk, sv := editDraftLeftByB(t)
	w := editSavesSQLitePost(sv, underPagesLock(sv, sv.apiSave), "alice", "/api/save/main/notes", "main/notes", url.Values{"content": {editDraftA}, "file_hash": {mdtext.ContentHash(editDraftText)}})
	if w.Code != http.StatusOK {
		t.Fatalf("tab A's auto-save: %d %.300s", w.Code, w.Body.String())
	}
	editDraftKept(t, wk, editDraftB)
	w = pageReadsGet(sv, sv.editPage, "/edit/main/notes", "main/notes")
	base := mdtext.ContentHash(editDraftText)
	if body := w.Body.String(); !strings.Contains(body, "Tab B&#39;s words.") || !strings.Contains(body, `name="left_base" id="left-draft-base" value="`+base+`"`) {
		t.Fatalf("the editor doesn't offer tab B's draft with its base: %.2000s", body)
	}
	// Taken in by hand, then saved with other words: done.
	mine := "# Notes\n\nTab A's and B's words.\n"
	w = editSavesSQLitePost(sv, underPagesLock(sv, sv.apiSave), "alice", "/api/save/main/notes", "main/notes", url.Values{"content": {mine}, "file_hash": {mdtext.ContentHash(editDraftA)}, "left_base": {base}})
	if w.Code != http.StatusOK {
		t.Fatalf("the offered draft's save: %d %.300s", w.Code, w.Body.String())
	}
	editDraftKept(t, wk, "")
}

// Done (savePage) keeps a second tab's draft too, and drops the one whose
// text the page now holds.
func TestDoneKeepsASecondTabsDraft(t *testing.T) {
	wk, sv := editDraftLeftByB(t)
	w := editSavesSQLitePost(sv, underPagesLock(sv, sv.savePage), "alice", "/edit/main/notes", "main/notes", url.Values{"content": {editDraftA}, "file_hash": {mdtext.ContentHash(editDraftText)}})
	if w.Code != http.StatusFound {
		t.Fatalf("tab A's Done: %d %.300s", w.Code, w.Body.String())
	}
	editDraftKept(t, wk, editDraftB)
	w = editSavesSQLitePost(sv, underPagesLock(sv, sv.savePage), "alice", "/edit/main/notes", "main/notes", url.Values{"content": {editDraftB}, "file_hash": {mdtext.ContentHash(editDraftA)}})
	if w.Code != http.StatusFound {
		t.Fatalf("Done with tab B's words: %d %.300s", w.Code, w.Body.String())
	}
	editDraftKept(t, wk, "")
}

// Reload theirs (set_aside) keeps a second tab's draft, and drops the
// draft the editor was offered.
func TestASetAsideKeepsASecondTabsDraft(t *testing.T) {
	wk, sv := editDraftLeftByB(t)
	setAside := url.Values{"content": {editDraftA}, "set_aside": {"1"}}
	w := editSavesSQLitePost(sv, underPagesLock(sv, sv.apiSave), "alice", "/api/save/main/notes", "main/notes", setAside)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"set_aside":true`) {
		t.Fatalf("tab A's set aside: %d %.300s", w.Code, w.Body.String())
	}
	editDraftKept(t, wk, editDraftB)
	setAside.Set("left_base", mdtext.ContentHash(editDraftText))
	w = editSavesSQLitePost(sv, underPagesLock(sv, sv.apiSave), "alice", "/api/save/main/notes", "main/notes", setAside)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"set_aside":true`) {
		t.Fatalf("the offered draft set aside: %d %.300s", w.Code, w.Body.String())
	}
	editDraftKept(t, wk, "")
}

// A draft whose base Zonewiki no longer knew (a restart, an old base gone)
// has none: it is offered with no left_base, and a save naming the empty
// base's hash drops no draft, so a second tab's draft of no base either,
// merged into it, isn't dropped by this editor's save (before: offered
// as hash(""), which named any such draft).
func TestADraftOfNoBaseGoesOnlyWhenThePageHoldsIt(t *testing.T) {
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": editDraftText})
	sv := web(wk)
	tab1 := "# Notes\n\nTab 1.\n"
	w := editSavesSQLitePost(sv, underPagesLock(sv, sv.apiSave), "alice", "/api/save/main/notes", "main/notes", url.Values{"content": {tab1}, "file_hash": {"forgotten1"}, "keep_left": {"1"}})
	if w.Code != http.StatusNoContent {
		t.Fatalf("tab 1's draft left: %d %.300s", w.Code, w.Body.String())
	}
	if body := pageReadsGet(sv, sv.editPage, "/edit/main/notes", "main/notes").Body.String(); !strings.Contains(body, "Tab 1.") || strings.Contains(body, `name="left_base"`) {
		t.Fatalf("a draft of no base offered with a left_base, or not offered: %.2000s", body)
	}
	w = editSavesSQLitePost(sv, underPagesLock(sv, sv.apiSave), "alice", "/api/save/main/notes", "main/notes", url.Values{"content": {editDraftB}, "file_hash": {"forgotten2"}, "keep_left": {"1"}})
	if w.Code != http.StatusNoContent {
		t.Fatalf("tab 2's draft left: %d %.300s", w.Code, w.Body.String())
	}
	w = editSavesSQLitePost(sv, underPagesLock(sv, sv.apiSave), "alice", "/api/save/main/notes", "main/notes", url.Values{"content": {editDraftA}, "file_hash": {mdtext.ContentHash(editDraftText)}, "left_base": {mdtext.ContentHash("")}})
	if w.Code != http.StatusOK {
		t.Fatalf("tab A's save: %d %.300s", w.Code, w.Body.String())
	}
	if d, ok := wk.Pages.DraftLeft("alice", "main/notes"); !ok || !strings.Contains(d.Content, "Tab B's words.") {
		t.Errorf("tab 2's words gone at tab A's save: %v %+v", ok, d)
	}
}

// The time a draft was left is offered in the wiki's zone, not the
// process's: of two zones, one differs from the process's.
func TestALeftDraftsTimeIsInTheWikisZone(t *testing.T) {
	wk, sv := editDraftLeftByB(t)
	d, ok := wk.Pages.DraftLeft("alice", "main/notes")
	if !ok {
		t.Fatal("no draft left")
	}
	for _, hours := range []int{13, -11} {
		s := *wk.Store.Settings()
		s.Zone = time.FixedZone("", hours*3600)
		wk.Store.Current.Store(&s)
		want := `data-at="` + d.At.In(s.Zone).Format("2006-01-02 15:04") + `"`
		body := pageReadsGet(sv, sv.editPage, "/edit/main/notes", "main/notes").Body.String()
		if _, at, _ := strings.Cut(body, `id="left-draft" hidden `); !strings.HasPrefix(at, want) {
			t.Errorf("in the zone %+d: %.40s, want %s", hours, at, want)
		}
	}
}
