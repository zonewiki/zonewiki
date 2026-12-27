package pages

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// watchTakenBack: bob's watches keys once the move made by move answered
// fail, its landing's files placed and back put at main/f/a's old file: "" for
// nothing, a name in it for a folder there, so that no one can tell.
func watchTakenBack(t *testing.T, fail error, back string, keys []string, move func(ph shared.PagesHeld, pg *Pages) error) []string {
	t.Helper()
	storeOnDiskOnly(t, "a failed write taken back in part")
	pg := movedLinksSaidWiki(t, map[string]string{"main/f/a": "# A\n", "main/f/g/b": "# B\n"})
	pg.ChangeWatches("bob", func(w *shared.Watched) bool {
		w.Watch = map[string]int64{}
		for _, key := range keys {
			w.Watch[key] = 1
		}
		return true
	})
	pg.Steps = func(step store.Step, l store.Landing) error {
		if step != store.StepSync || !slices.ContainsFunc(l.Writes, func(w storage.Write) bool { return w.From == "main/f/a.md" }) {
			return nil
		}
		if back != "" {
			accesstest.PutFile(t, pg.Access, back, []byte("# A\n"))
		}
		return fail
	}
	if err := move(sharedtest.HoldPages(t, pg), pg); !errors.Is(err, fail) {
		t.Fatalf("the move answers %v, want %v", err, fail)
	}
	return slices.Sorted(maps.Keys(pg.WatchesOf("bob").Watch))
}

// The watch of a renamed page stays with its old name where the rename was
// taken back, or put back by a person's git, in part and the page is still
// there; it follows where the old name is gone, and where the rename is
// written and only not committed.
func TestARenameTakenBackInPartKeepsTheWatchWhereThePageStands(t *testing.T) {
	takeBack := fmt.Errorf("%w: denied", storage.ErrTakeBack)
	for name, c := range map[string]struct {
		fail error
		back string
		want string
	}{
		"taken back in part":         {takeBack, "main/f/a.md", "main/f/a"},
		"the old can't be told":      {takeBack, "main/f/a.md/x", "main/f/a"},
		"put back in part":           {fmt.Errorf("%w: %w", takeBack, storage.ErrPutBack), "main/f/a.md", "main/f/a"},
		"taken back but for the old": {takeBack, "", "main/f/z"},
		"only not committed":         {fmt.Errorf("%w: denied", storage.ErrNotCommitted), "", "main/f/z"},
	} {
		t.Run(name, func(t *testing.T) {
			got := watchTakenBack(t, c.fail, c.back, []string{"main/f/a"}, func(ph shared.PagesHeld, pg *Pages) error {
				alice := access.AsUser("alice")
				_, _, err := pg.RenamePageOp(ph, alice, "main/f/a", "main/f/z", "", yesTo(pg, alice, "main/f/a", "main/f/z"))
				return err
			})
			if !slices.Equal(got, []string{c.want}) {
				t.Errorf("bob watches %q, want %s", got, c.want)
			}
		})
	}
}

// Of a folder's move taken back in part, the watches of the page still at
// its old name and of the folder that holds it stay; the others follow.
func TestAFolderMoveTakenBackInPartKeepsTheWatchesOfWhatStands(t *testing.T) {
	keys := []string{"main/f/", "main/f/a", "main/f/g/", "main/f/g/b"}
	got := watchTakenBack(t, fmt.Errorf("%w: denied", storage.ErrTakeBack), "main/f/a.md", keys, func(ph shared.PagesHeld, pg *Pages) error {
		_, _, _, err := pg.MoveFolderOp(ph, access.AsUser("alice"), "main/f", "main/h", "", "")
		return err
	})
	if want := []string{"main/f/", "main/f/a", "main/h/g/", "main/h/g/b"}; !slices.Equal(got, want) {
		t.Errorf("bob watches %q, want %q", got, want)
	}
}

// Of a move whose first part isn't committed and that ended before all its
// pages were placed, a page not yet at its new name keeps its name; one
// there has moved, its old copy still there or not.
func TestNamesMovedBesideAnUncommittedPartAsksEachPage(t *testing.T) {
	pg := movedLinksSaidWiki(t, map[string]string{"main/waits": "# W\n", "main/kept": "# K\n", "dev/kept": "# K\n", "dev/gone": "# G\n"})
	moves := map[string]string{"main/waits": "dev/waits", "main/kept": "dev/kept", "main/gone": "dev/gone"}
	inPart := errors.Join(pagefiles.MadeInPart("made in part", errors.New("disk full")), pagefiles.NotCommitted(storage.ErrNotCommitted))
	want := map[string]string{"main/waits": "main/waits", "main/kept": "dev/kept", "main/gone": "dev/gone"}
	if got := pg.namesMoved(moves, inPart); !maps.Equal(got, want) {
		t.Errorf("moved %v, want %v", got, want)
	}
}
