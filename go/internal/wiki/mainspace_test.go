package wiki

import (
	"os"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
)

// The main space never ends: an ended = yes written into its file by hand
// leaves it a space like any other, managed by its owners and on the
// host, never listed under Ended with nothing that brings it back.
func TestTheMainSpaceEndsNotByHand(t *testing.T) {
	t.Parallel()
	wk := spacesWiki(t)
	writeSpace(t, wk, place.MainSpaceFile, "members = everyone:writes, admins:owns\nended = yes\n")
	dana := access.AsUser("dana")
	if !wk.Spaces.ManagesSpace(dana, place.MainSpaceFile) {
		t.Error("an admin doesn't manage the main space once its file says ended")
	}
	if err := wk.Spaces.SpaceMembersOnHost(place.MainSpaceFile, []SpaceEntry{{Who: "frank", Role: people.SpaceOwns}}, nil); err != nil {
		t.Errorf("the host can't change the main space's list: %v", err)
	}
	if got := wk.Spaces.EndedSpaces(&shared.Req{User: dana}); len(got) != 0 {
		t.Errorf("the main space is listed under Ended: %v", got)
	}
}

// The start's warnings of the folders no space keeps (SpacesStartLines) before
// naming too: a wiki not named yet lists what lies there, which no one
// sees then or after, but says nothing of the main space's file, which the
// naming writes; a fresh one says nothing at all. Once named, a main space
// with no file is said.
func TestSpacesStartLinesBeforeNaming(t *testing.T) {
	t.Parallel()
	old := testWiki(t, map[string]string{"main/notes/a": "# A\n"})
	writeTestPage(t, old, layouttest.Space("x", "p.md")) // a folder no space's file makes
	_ = os.Remove(old.Store.StatePath(people.SpaceFilesDir, place.MainSpaceFile))
	old.Access.TakeSpacesNow()
	lines := strings.Join(old.Spaces.SpacesStartLines(), "\n")
	if !strings.Contains(lines, layouttest.Space("x")) || strings.Contains(lines, "isn't there") {
		t.Errorf("not named yet, with x: %q", lines)
	}
	// What to do with x as the store can do it: on git no space is made on it.
	if takes := storetest.KeptWhole(); strings.Contains(lines, "--existing-folder") != takes || strings.Contains(lines, "zonewiki space adopt") == takes {
		t.Errorf("x, with --existing-folder working: %v: %q", takes, lines)
	}
	fresh := testWiki(t, nil)
	_ = os.Remove(fresh.Store.StatePath(people.SpaceFilesDir, place.MainSpaceFile))
	fresh.Access.TakeSpacesNow()
	if lines := fresh.Spaces.SpacesStartLines(); len(lines) != 0 {
		t.Errorf("a fresh wiki warns: %q", lines)
	}
	withUsers(t, fresh, "alice")
	if lines := strings.Join(fresh.Spaces.SpacesStartLines(), "\n"); !strings.Contains(lines, "isn't there") {
		t.Errorf("named, no main file isn't said: %q", lines)
	}
}
