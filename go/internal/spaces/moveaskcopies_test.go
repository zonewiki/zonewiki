package spaces

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
)

// moveAskCopiesTarget: Move to space…'s target shed/beds for alice's
// garden/beds, which links the garden's a.png; the test fails where it
// isn't offered.
func moveAskCopiesTarget(t *testing.T, wk *spacesTestWiki) ShareTarget {
	t.Helper()
	for _, st := range wk.ShareTargets(access.AsUser("alice"), layouttest.Space("garden", "beds")) {
		if st.Slug == layouttest.Space("shed", "beds") {
			return st
		}
	}
	t.Fatal("shed isn't offered")
	return ShareTarget{}
}

// moveAskCopiesWiki: spacesOpsWiki with garden/beds linking the garden's
// a.png, which is there, and the space shed (alice and frank).
func moveAskCopiesWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := spacesOpsWiki(t)
	spacesWriteSpace(t, wk, "shed", "members = alice:owns, frank\n")
	spacesByHand(t, wk, layouttest.Space("garden", "beds.md"), "![a](_assets/a.png)\n")
	spacesByHand(t, wk, layouttest.Uploads(layouttest.Space("garden"), "a.png"), "a")
	return wk
}

// The dialog's question names the file the move copies, and its yes
// (Confirm) moves the page and copies the file.
func TestMoveAskCopiesTheDialogsYesMovesAndCopies(t *testing.T) {
	wk := moveAskCopiesWiki(t)
	st := moveAskCopiesTarget(t, wk)
	if !strings.Contains(st.Ask, "copied to") || !strings.Contains(st.Ask, "“a.png”") || st.Refused != "" {
		t.Fatalf("the target: %+v", st)
	}
	var err error
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		_, _, err = wk.RenamePageOp(ph, access.AsUser("alice"), layouttest.Space("garden", "beds"), st.Slug, "", shared.ConfirmedDigest(st.Confirm, st.Slug))
	})
	if err != nil {
		t.Fatalf("the dialog's yes: %v", err)
	}
	if got := spacesTextOf(t, wk, layouttest.Uploads(layouttest.Space("shed"), "a.png")); got != "a" {
		t.Errorf("the copy holds %q", got)
	}
}

// Where the copies can't be worked out (a file where shed's uploads'
// folder goes), the dialog says why for shed and asks nothing: no question
// that names no file.
func TestMoveAskCopiesTheDialogSaysWhyItCantCopy(t *testing.T) {
	wk := moveAskCopiesWiki(t)
	spacesByHand(t, wk, layouttest.Uploads(layouttest.Space("shed")), "in the way")
	st := moveAskCopiesTarget(t, wk)
	if st.Ask != "" || !strings.Contains(st.Refused, layouttest.Uploads(layouttest.Space("shed"))) {
		t.Errorf("the target: %+v", st)
	}
}
