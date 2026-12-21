package spaces

import (
	"errors"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
)

// plainLinksWiki: spacesSpacedWikiOn's wiki of pages, alice a user of it
// and the owner of dev, with history, as a move across stores needs.
func plainLinksWiki(t *testing.T, pages map[string]string) *spacesTestWiki {
	t.Helper()
	w := spacesSpacedWikiOn(t, pages, "main", "dev", "~/alice/home")
	w.Settings().Users = map[string]*people.User{"alice": {Name: "alice"}}
	w.Content.Cfg.Caps.History = true
	if err := w.Content.GitSetup(); err != nil {
		t.Fatal(err)
	}
	spacesWriteSpace(t, w, "dev", "members = alice:owns\n")
	return w
}

// A space's end whose move would write a link as its words is refused,
// nothing written and the space not ended: the yes to the end's question
// lists no plain link. dev/x's link to a page dev doesn't hold still
// names dev, which not everyone in main sees.
func TestPlainLinksEndRefused(t *testing.T) {
	t.Parallel()
	w := plainLinksWiki(t, map[string]string{"dev/x": "# X\n\n[[missing]]\n", "main/z": "# Z\n"})
	alice := access.AsUser("alice")
	var err error
	w.WithPagesLocked(func(ph shared.PagesHeld) {
		var ask *shared.AskError
		if _, err := w.EndSpaceOp(ph, alice, "dev", SpacePagesMove, place.MainSpaceFile, "old-dev", "", false); !errors.As(err, &ask) {
			t.Fatalf("not asked: %v", err)
		}
		_, err = w.EndSpaceOp(ph, alice, "dev", SpacePagesMove, place.MainSpaceFile, "old-dev", ask.Digest(), false)
	})
	if ask := (*shared.AskError)(nil); !errors.As(err, &ask) || !strings.Contains(ask.Facts, "[[missing]]") {
		t.Fatalf("ended with a link made plain: %v", err)
	}
	if got, _ := spacesPageText(t, w, "dev/x"); !strings.Contains(got, "[[missing]]") {
		t.Errorf("dev/x holds %q", got)
	}
	if got, _ := spacesPageText(t, w, "main/old-dev/x"); got != "" {
		t.Errorf("main/old-dev/x written: %q", got)
	}
	if sp, ok := w.Space("dev"); !ok || sp.Ended {
		t.Errorf("dev ended: %+v", sp)
	}
}

// Share…'s move (shareMove) that would write a link as its words is
// refused, nothing written: the yes to its question (moveYes) lists no
// plain link. The journal's link to a page it doesn't hold still names
// alice's private space, which bob, in dev, doesn't see. (Share… into a
// space made for it can't move pages under SpaceStores yet: here into
// dev, made before.)
func TestPlainLinksShareRefused(t *testing.T) {
	t.Parallel()
	w := spacesSpacedWikiOn(t, map[string]string{"~/alice/journal/j": "# J\n\n[[missing]]\n", "main/z": "# Z\n"}, "main", "dev", "~/alice/home", "~/alice/journal")
	w.Settings().Users = map[string]*people.User{"alice": {Name: "alice"}, "bob": {Name: "bob"}}
	w.Content.Cfg.Caps.History = true
	if err := w.Content.GitSetup(); err != nil {
		t.Fatal(err)
	}
	spacesWriteSpace(t, w, "dev", "members = alice:owns, bob\n")
	spacesWriteSpace(t, w, "~alice/journal", "title = Journal\n")
	const folder = "~/alice/journal"
	moves, err := w.folderMoves(folder, "dev")
	if err != nil || moves[folder+"/j"] != "dev/j" {
		t.Fatalf("moves %v, %v", moves, err)
	}
	w.WithPagesLocked(func(ph shared.PagesHeld) {
		err = w.shareMove(ph, access.AsUser("alice"), folder, "dev", moves)
	})
	if ask := (*shared.AskError)(nil); !errors.As(err, &ask) || !strings.Contains(ask.Facts, "[[missing]]") {
		t.Fatalf("shared with a link made plain: %v", err)
	}
	if got, _ := spacesPageText(t, w, folder+"/j"); !strings.Contains(got, "[[missing]]") {
		t.Errorf("the journal's j holds %q", got)
	}
	if got, _ := spacesPageText(t, w, "dev/j"); got != "" {
		t.Errorf("dev/j written: %q", got)
	}
}
