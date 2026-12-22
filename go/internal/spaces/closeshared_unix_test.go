//go:build unix

package spaces

import (
	"errors"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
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
		if err := restoreLocked(wk, alice, name, ""); !errors.As(err, &ask) || !strings.HasSuffix(ask.Text(), unlisted) || strings.Contains(ask.Text(), "holds no pages") {
			t.Fatalf("asks %v", err)
		}
		if err := restoreLocked(wk, alice, name, ask.Digest()); err != nil || mustSpace(t, wk, name).Ended {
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
