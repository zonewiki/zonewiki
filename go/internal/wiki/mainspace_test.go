package wiki

import (
	"os"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
)

// narrowedMain: spacesWiki with the main space narrowed to the group dev
// (alice) and its owners the admins (dana): bob, frank and vera are
// outside it, and every page outside spaces/ is no page to them.
func narrowedMain(t *testing.T) *Wiki {
	t.Helper()
	wk := spacesWiki(t)
	writeSpace(t, wk, place.MainSpaceFile, "members = @dev, admins:owns\n")
	return wk
}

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

// The start's warnings of what lies in spaces/ (SpacesStartLines) before
// naming too: a wiki not named yet lists what lies there, which no one
// sees then or after, but says nothing of the main space's file, which the
// naming writes; a fresh one says nothing at all. Once named, a main space
// with no file is said.
func TestSpacesStartLinesBeforeNaming(t *testing.T) {
	t.Parallel()
	old := testWiki(t, map[string]string{"spaces/x/p": "# P\n", "notes/a": "# A\n"})
	_ = os.Remove(old.Store.StatePath(people.SpaceFilesDir, place.MainSpaceFile))
	old.Access.TakeSpacesNow()
	lines := strings.Join(old.Spaces.SpacesStartLines(), "\n")
	if !strings.Contains(lines, "spaces/x") || strings.Contains(lines, "isn't there") {
		t.Errorf("not named yet, with spaces/x: %q", lines)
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
