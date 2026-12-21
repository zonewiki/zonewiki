package spaces

import (
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// A private space's history goes with it to its new members, but what
// Zonewiki wrote in it before Share… names its old address, alice's, to
// none of them: bob reads "a private page" for it. The commits are
// Zonewiki's for alice, so being in the space doesn't make them as written.
func TestSharePrivateKeepsItsOldAddressFromNewMembers(t *testing.T) {
	if store.OpenerInUse() != nil {
		t.Skip("a repository per space, renamed with its history: only a wiki kept as files on disk has it")
	}
	wk := spacesImportOpWiki(t)
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.MakePrivateSpaceOp(ph, access.AsUser("alice"), "journal", "Journal"); err != nil {
			t.Fatal(err)
		}
	})
	day := layouttest.Private("alice", "journal", "day.md")
	writeFiles(t, wk, map[string]string{day: "# Day\n"})
	if err := spacesCommitAs(t, wk, "alice", "Save ~/alice/journal/day", filepath.Join(wk.Cfg.Data, day)); err != nil {
		t.Fatal(err)
	}
	var ask *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) { ask = askShare(t, ph, wk) })
	if err := shareYes(wk, ask.Digest()); err != nil {
		t.Fatal(err)
	}
	said := spacesChangesSay(wk, "bob")
	if !strings.Contains(said, "Save a private page") || strings.Contains(said, "alice/journal") {
		t.Errorf("bob's Changes:\n%s", said)
	}
	log, err := wk.PageLog(access.AsUser("bob"), false, filepath.Join(wk.Cfg.Data, "journal", "day.md"))
	if err != nil || len(log) == 0 {
		t.Fatalf("bob's history of journal/day: %d rows, %v", len(log), err)
	}
	for _, e := range log {
		if strings.Contains(e.Msg, "alice/journal") {
			t.Errorf("bob reads journal/day's %q", e.Msg)
		}
	}
}
