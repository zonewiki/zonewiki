package spaces

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
)

// adminReachWiki: spacesSpacesWiki with dana, an admin, in none of its
// made spaces: garden and shed live, loft ended, attic ended by Make
// private, each alice's alone.
func adminReachWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := spacesSpacesWiki(t)
	spacesWriteSpace(t, wk, "garden", "title = The garden\nmembers = alice:owns\n")
	spacesWriteSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns\n")
	spacesWriteSpace(t, wk, "loft", "title = The loft\nmembers = alice:owns\nended = yes\n")
	spacesWriteSpace(t, wk, "attic", "title = The attic\nmembers = alice:owns\nended = private\n")
	if !wk.Settings().IsAdmin("dana") {
		t.Fatal("dana isn't an admin")
	}
	return wk
}

// An admin's connection given other spaces is told of no ended space, as
// anyone outside it: no Restore question, no title, no row under Ended
// (AdminAt; an ended space's name is in no connection's limit). The
// admin herself, through a whole connection, is told as before.
func TestANarrowedAdminConnectionIsToldNoEndedSpace(t *testing.T) {
	t.Parallel()
	wk := adminReachWiki(t)
	n := access.AsUser("dana").WithSpaces([]string{"garden"})
	for _, name := range []string{"loft", "attic"} {
		if err := wk.RestoreSpaceOp(n, name, ""); !errors.Is(err, refusal.ErrNotFound) {
			t.Errorf("restore %s: the narrowed connection is told %v", name, err)
		}
		if err := wk.SpaceTitleOp(n, name, "Mine"); !errors.Is(err, refusal.ErrNotFound) {
			t.Errorf("title of %s: the narrowed connection is told %v", name, err)
		}
	}
	if wk.RestoresSpace(n, "loft") {
		t.Error("the narrowed connection restores loft")
	}
	if got := wk.EndedSpaces(&shared.Req{User: n}); len(got) != 0 {
		t.Errorf("the narrowed connection is shown ended spaces %v", got)
	}
	dana := access.AsUser("dana")
	if err := wk.RestoreSpaceOp(dana, "loft", ""); !strings.Contains(fmt.Sprint(err), "The loft") {
		t.Errorf("dana is told %v, not loft's question", err)
	}
	if err := wk.RestoreSpaceOp(dana, "attic", ""); errors.Is(err, refusal.ErrNotFound) || !strings.Contains(fmt.Sprint(err), "The attic") {
		t.Errorf("dana is told %v, not that attic has ended", err)
	}
	if got := wk.EndedSpaces(&shared.Req{User: dana}); len(got) != 2 {
		t.Errorf("dana is shown ended spaces %v", got)
	}
}

// An admin's connection manages only the spaces it reaches, being in them
// or not: a reach test (the connection is given garden, which dana isn't
// in, a grant the Assistants page may not offer).
func TestANarrowedAdminConnectionManagesNoSpaceItDoesntReach(t *testing.T) {
	t.Parallel()
	wk := adminReachWiki(t)
	n := access.AsUser("dana").WithSpaces([]string{"garden"})
	if wk.ManagesSpace(n, "shed") || wk.ManagesSpace(n, "main") {
		t.Error("the connection given garden manages shed or the main space")
	}
	if !wk.ManagesSpace(n, "garden") {
		t.Error("the connection given garden doesn't manage it")
	}
	var err error
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		_, err = wk.EndSpaceOp(ph, n, "shed", SpacePagesDelete, "", "", "", false)
	})
	if !errors.Is(err, refusal.ErrNotFound) {
		t.Errorf("end shed: the narrowed connection is told %v", err)
	}
	if got := wk.EverySpace(&shared.Req{User: n}); len(got) != 1 || got[0].Name != "garden" {
		t.Errorf("the narrowed connection is shown spaces %v", got)
	}
	if !wk.ManagesSpace(access.AsUser("dana"), "shed") {
		t.Error("dana doesn't manage shed")
	}
}
