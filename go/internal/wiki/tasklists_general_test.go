package wiki

import (
	"os"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasks"
	"zonewiki/internal/tasksyntax"
)

// generalNameRefusal: err is generalNameRefused's refusal of the name
// given to a list of owner's place.
func generalNameRefusal(err error, name string, owner access.Owner) bool {
	return refusedWith(err, refusal.RefusedInvalid) && err.Error() == tasks.MsgListGeneralNotOwner.With(name, tasksyntax.PlaceWords(owner)).String()
}

// The main space's general is its owners' to make (dana, the admin, by
// admins:owns), not alice's, who writes there; a user's own list may be
// called general by them. Where who owns the space can't be read (its
// file broken), the name is refused to its owner too.
func TestAGeneralIsMadeByItsPlacesOwnersAlone(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	alice := access.AsUser("alice")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Tasks.CreateListOp(ph, alice, tasksyntax.GeneralListName, false, false, "", ""); !generalNameRefusal(err, tasksyntax.GeneralListName, taskmodel.SharedOwner()) {
			t.Errorf("alice made the main space's general: %v", err)
		}
	})
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Tasks.CreateListOp(ph, access.AsUser("dana"), tasksyntax.GeneralListName, false, false, "", ""); err != nil {
			t.Errorf("dana's general in the main space: %v", err)
		}
	})
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Tasks.CreateListOp(ph, access.AsUser("bob"), tasksyntax.GeneralListName, true, false, "", ""); err != nil {
			t.Errorf("bob's own list called general: %v", err)
		}
	})
	garden := taskmodel.SpaceOwner("garden")
	if err := wk.Tasks.GeneralNameRefused(alice, tasksyntax.GeneralListName, garden, false); err != nil {
		t.Fatalf("alice, garden's owner: %v", err)
	}
	if err := os.WriteFile(wk.Store.StatePath(people.SpaceFilesDir, "garden"), []byte("not a setting\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.Spaces.ReloadSettings()
	if err := wk.Tasks.GeneralNameRefused(alice, tasksyntax.GeneralListName, garden, false); !generalNameRefusal(err, tasksyntax.GeneralListName, garden) {
		t.Errorf("garden's file broken, alice gives a list its name: %v", err)
	}
}
