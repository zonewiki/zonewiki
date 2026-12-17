package web

import (
	"os/exec"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// A draft typed back to its version stays noted on git; a later hand
// edit is no one's draft, so the page names no writer for it.
func TestDraftNoteNamesNoOneForAHandEditAfterATypedBackDraft(t *testing.T) {
	wk, sv := draftNoteWiki(t, map[string]string{"p": "# P\n"})
	draftNoteAutoSave(t, sv, "bob", "p", "# P\n\nbob typed\n")
	draftNoteAutoSave(t, sv, "bob", "p", "# P\n")
	wikitest.WritePageNow(t, wk, "p", "# P\n\nalice by hand\n")
	if row := draftNoteRow(sv, &shared.Req{User: asker.User("alice")}, "p", true); row.Draft != nil {
		t.Errorf("a hand edit after a typed-back draft named: %+v", *row.Draft)
	}
}

// A draft committed outside Zonewiki (git commit in a terminal) leaves
// its note; the next hand edit is still no one's draft.
func TestDraftNoteNamesNoOneForAHandEditAfterATerminalCommit(t *testing.T) {
	wk, sv := draftNoteWiki(t, map[string]string{"p": "# P\n"})
	draftNoteAutoSave(t, sv, "bob", "p", "# P\n\nbob typed\n")
	cmd := exec.Command("git", "-c", "user.name=owner", "-c", "user.email=o@x", "commit", "-qam", "by hand")
	cmd.Dir = wk.Store.Cfg.Data
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	wikitest.WritePageNow(t, wk, "p", "# P\n\nbob typed\n\nowner by hand\n")
	if row := draftNoteRow(sv, &shared.Req{User: asker.User("alice")}, "p", true); row.Draft != nil {
		t.Errorf("a hand edit after a terminal commit named: %+v", *row.Draft)
	}
}
