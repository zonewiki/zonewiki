package web

import (
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// A draft typed back to its version stays noted on git; a later hand
// edit is no one's draft, so the page names no writer for it.
func TestDraftNoteNamesNoOneForAHandEditAfterATypedBackDraft(t *testing.T) {
	t.Parallel()
	wk, sv := draftNoteWiki(t, map[string]string{"main/p": "# P\n"})
	draftNoteAutoSave(t, sv, "bob", "main/p", "# P\n\nbob typed\n")
	draftNoteAutoSave(t, sv, "bob", "main/p", "# P\n")
	wikitest.WritePageNow(t, wk, "main/p", "# P\n\nalice by hand\n")
	if row := draftNoteRow(sv, &shared.Req{User: asker.User("alice")}, "main/p", true); row.Draft != nil {
		t.Errorf("a hand edit after a typed-back draft named: %+v", *row.Draft)
	}
}

// A draft committed outside Zonewiki (git commit in a terminal) leaves
// its note; the next hand edit is still no one's draft.
func TestDraftNoteNamesNoOneForAHandEditAfterATerminalCommit(t *testing.T) {
	t.Parallel()
	wk, sv := draftNoteWiki(t, map[string]string{"main/p": "# P\n"})
	draftNoteAutoSave(t, sv, "bob", "main/p", "# P\n\nbob typed\n")
	if r := storetest.GitIn(t, wk.Store, "main", "-c", "user.name=owner", "-c", "user.email=o@x", "commit", "-qam", "by hand"); r.Code != 0 {
		t.Fatalf("%d %s", r.Code, r.Stderr)
	}
	wikitest.WritePageNow(t, wk, "main/p", "# P\n\nbob typed\n\nowner by hand\n")
	if row := draftNoteRow(sv, &shared.Req{User: asker.User("alice")}, "main/p", true); row.Draft != nil {
		t.Errorf("a hand edit after a terminal commit named: %+v", *row.Draft)
	}
}
