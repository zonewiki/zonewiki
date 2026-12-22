//go:build unix

package spaces

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
)

// Reopen's question says a space holds no pages only where they could be
// listed: past an entry the listing skipped, or a folder no store keeps, it
// says that they couldn't, and the yes reopens the space.
func TestReopenSaysWhereThePagesCantBeListed(t *testing.T) {
	spacesOnDiskOnly(t, "entries a listing of a disk skips, and a folder no store keeps")
	const unlisted = " Its pages couldn't all be listed: ask whoever runs this wiki to look at its folder."
	reopen := func(t *testing.T, wk *spacesTestWiki, name string) {
		t.Helper()
		alice := access.AsUser("alice")
		var ask *shared.AskError
		if err := wk.RestoreSpaceOp(alice, name, ""); !errors.As(err, &ask) || !strings.HasSuffix(ask.Text(), unlisted) || strings.Contains(ask.Text(), "holds no pages") {
			t.Fatalf("asks %v", err)
		}
		if err := wk.RestoreSpaceOp(alice, name, ask.Digest()); err != nil || mustSpace(t, wk, name).Ended {
			t.Errorf("the yes: %v", err)
		}
	}
	spacesS3Each(t, func(t *testing.T, skip func(*testing.T, *spacesTestWiki, string)) {
		wk := spacesOpsWiki(t)
		skip(t, wk, layouttest.Space("garden", "deep/odd.md"))
		spacesWriteSpace(t, wk, "garden", "title = The garden\nended = yes\nmembers = alice:owns\n")
		reopen(t, wk, "garden")
	})
	t.Run("no store's folder", func(t *testing.T) {
		wk := placeLeftWiki(t, false)
		placeLeftPlants(t, wk, "folder")
		spaceFileAlone(t, wk, "barn", "title = Barn\nended = yes\nmembers = alice:owns\n")
		reopen(t, wk, "barn")
	})
}

// Make private's end, where a page of the space can't be listed once its
// pages moved, deletes nothing and doesn't end it: endEmptyMadePrivate
// refuses, and so does the plan by itself (planSpaceEnd), naming the
// space's folder and not the entry.
func TestMakePrivatesEndStopsWhereAPageCantBeListed(t *testing.T) {
	spacesOnDiskOnly(t, "entries a listing of a disk skips")
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	spacesS3Each(t, func(t *testing.T, skip func(*testing.T, *spacesTestWiki, string)) {
		wk := endUnkeptWiki(t, true, true, "notes.txt")
		alice := access.AsUser("alice")
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			mk, err := wk.planMakePrivate(alice, "solo", true)
			mustDo(t, err)
			skip(t, wk, layouttest.Space("solo", "deep/odd.md"))
			path, unlock, err := wk.LockSpaceFile("solo")
			mustDo(t, err)
			defer unlock()
			left, err := wk.endEmptyMadePrivate(ph, alice, mk, path, nil)
			if said := fmt.Sprint(left, err); left == nil && err == nil || strings.Contains(said, "odd") || strings.Contains(said, wk.Cfg.Data) {
				t.Errorf("the end: %v, %v", left, err)
			}
			_, err = wk.planSpaceEnd(alice, "solo")
			if want := pages.MsgFolderDeleteUnread.With(layouttest.Space("solo")).String(); !spacesRefusedWith(err, refusal.RefusedInvalid) || err.Error() != want {
				t.Errorf("the plan: %v, want %q", err, want)
			}
		})
		for _, rel := range []string{"a.md", "notes.txt"} {
			spacesS3Still(t, wk, layouttest.Space("solo", rel))
		}
		if mustSpace(t, wk, "solo").Ended {
			t.Error("solo is ended")
		}
	})
}
