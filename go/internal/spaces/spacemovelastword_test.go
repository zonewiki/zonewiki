package spaces

// An open Share… goes by its user's last word and by who the people it
// names are now: the private space isn't removed under it, one removed by
// hand isn't shared, and a user or group that comes or goes meanwhile is
// carried in its list as in a space's own, on git and on SQLite.

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// spaceMoveLastWordShare: spaceMoveHeldWiki with alice's Share… of garden
// with bob and @crew open, nothing of it moved, crew a group of bob's.
func spaceMoveLastWordShare(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := spaceMoveHeldWiki(t)
	spaceMoveLastWordSet(t, wk, func(f *settingsfile.File) { f.Set("bob", "groups", "crew") })
	f, err := json.Marshal(spaceMoveFile{Name: "garden", Title: "Garden", PrivateTitle: "Garden", Lists: []string{"todo"}, Entries: []people.SpaceEntry{
		{Who: "bob", Role: people.SpaceWrites}, {Who: "@crew", Role: people.SpaceWrites}, {Who: "alice", Role: people.SpaceOwns}}})
	if err == nil {
		_, err = wk.WriteSpaceIntent(store.SpaceIntent{User: "alice", Old: "~/alice/garden", New: "garden", Direction: store.SpaceShare, File: f})
	}
	if err != nil {
		t.Fatal(err)
	}
	return wk
}

// spaceMoveLastWordSet: the settings changed, as a command does it.
func spaceMoveLastWordSet(t *testing.T, wk *spacesTestWiki, edit func(f *settingsfile.File)) {
	t.Helper()
	if err := wk.ChangeSettings("", func(f *settingsfile.File) error { edit(f); return nil }); err != nil {
		t.Fatal(err)
	}
	wk.TakeSpacesNow()
}

// spaceMoveLastWordStays: a start moves nothing of garden, says why, and
// bob sees no page of it.
func spaceMoveLastWordStays(t *testing.T, wk *spacesTestWiki, why string) {
	t.Helper()
	said := spacesStderrOf(t, func() { wk.WithPagesLocked(wk.FinishSpaceMove) })
	if !strings.Contains(said, why) || !strings.Contains(said, "An admin can") {
		t.Errorf("the log: %q, want %q", said, why)
	}
	if !spaceMoveHeldAt(t, wk, "~/alice/garden") || spaceMoveHeldAt(t, wk, "garden") {
		t.Error("the space was moved")
	}
	if wk.CanSee(spaceMoveHeldAsker(wk, "bob"), "garden/plan") {
		t.Error("bob sees the page")
	}
}

// alice's Remove of the private space is refused while its Share… is open,
// as the next start would share it all the same.
func TestSpaceMoveRemoveRefusedWhileShared(t *testing.T) {
	wk := spaceMoveLastWordShare(t)
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		alice := spaceMoveHeldAsker(wk, "alice")
		err := wk.RemovePrivateSpaceOp(ph, alice, "garden", "")
		var ask *shared.AskError
		if errors.As(err, &ask) {
			err = wk.RemovePrivateSpaceOp(ph, alice, "garden", ask.Digest())
		}
		if !errors.Is(err, storage.ErrSpaceMoving) {
			t.Errorf("Remove: %v, want the move", err)
		}
	})
	if there, err := wk.SpaceFileThere("~alice/garden"); !there || err != nil {
		t.Errorf("the private file: %v, %v", there, err)
	}
}

// A private space whose file is gone before anything moved isn't shared;
// one whose file the Share… itself took away, stopped before its next
// stage, is finished.
func TestSpaceMoveShareOfARemovedSpaceStays(t *testing.T) {
	wk := spaceMoveLastWordShare(t)
	private := wk.StatePath(people.SpaceFilesDir, "~alice", "garden")
	if err := os.Remove(private); err != nil {
		t.Fatal(err)
	}
	wk.TakeSpacesNow()
	spaceMoveLastWordStays(t, wk, "is gone")
	spaceMoveGuardFile(t, wk, "garden", "members = bob:writes, @crew:writes, alice:owns\ntitle = Garden\n")
	wk.WithPagesLocked(wk.FinishSpaceMove)
	if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 || !spaceMoveHeldAt(t, wk, "garden") {
		t.Errorf("not finished once its files are written: %+v, %v", open, err)
	}
}
