package spaces

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
)

// Only me of a name at whose place something lies that no space keeps is
// refused as taken, naming the place, before anything is written: made by
// hand or by Zonewiki, an empty folder, a file, a link, or in another case.
// Bob's own space of the name, and another name of hers, are no matter.
func TestOnlyMeRefusesWhatLiesAtItsPlace(t *testing.T) {
	spacesOnDiskOnly(t, "folders and files put beside the stores by hand")
	wk := adoptSpacedWiki(t)
	at := func(rel string) string { return filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)) }
	adoptPut(t, wk, "~/alice/hand/h.md", "# H\n")
	adoptPut(t, wk, "~/alice/left/n.md", "# N\n")
	adoptList(t, wk, "~/alice/left")
	if err := errors.Join(os.Mkdir(at("~/alice/empty"), 0o755), os.Mkdir(at("~/alice/Cased"), 0o755),
		os.WriteFile(at("~/alice/file"), []byte("x"), 0o644), os.Symlink(at("main"), at("~/alice/link"))); err != nil {
		t.Fatal(err)
	}
	ph := sharedtest.HoldPages(t, wk)
	for _, name := range []string{"hand", "left", "empty", "cased", "file", "link"} {
		_, err := wk.MakePrivateSpaceOp(ph, access.AsUser("alice"), name, "")
		if !spacesRefusedWith(err, refusal.RefusedExists) || !strings.Contains(err.Error(), "something lies at ~/alice/"+name+" that belongs to no space") {
			t.Errorf("Only me of %s: %v; want refused as taken", name, err)
		}
		if _, err := os.Lstat(wk.StatePath(people.SpaceFilesDir, "~alice", name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s has a space's file (%v)", name, err)
		}
	}
	if got := spacesFileText(t, wk, at("~/alice/left/n.md")); got != "# N\n" {
		t.Errorf("what lay there changed: %q", got)
	}
	if _, err := wk.MakePrivateSpaceOp(ph, access.AsUser("bob"), "hand", ""); err != nil {
		t.Errorf("bob's own hand: %v", err)
	}
	if _, err := wk.MakePrivateSpaceOp(ph, access.AsUser("alice"), "fresh", ""); err != nil {
		t.Errorf("a name with nothing there: %v", err)
	}
}

// The same on either store of pages it keeps at the place of a space
// without a file: Only me doesn't make the space over them.
func TestOnlyMeRefusesPagesTheStoreKeepsAtItsPlace(t *testing.T) {
	wk := spacesSpacesWiki(t)
	spacesWriteSpace(t, wk, "~alice/journal", "title = Journal\n")
	spacesByHand(t, wk, layouttest.Private("alice", "journal", "day.md"), "# Day\n")
	privateFileGone(t, wk, "journal")
	if _, err := wk.MakePrivateSpaceOp(sharedtest.HoldPages(t, wk), access.AsUser("alice"), "journal", ""); !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("Only me over the pages: %v", err)
	}
}

// An Only me that stopped is finished by asking again: before its file is
// written nothing is there, so it is made; after, the space is hers.
func TestOnlyMeStoppedIsAskedAgain(t *testing.T) {
	wk := spacesSpacesWiki(t)
	ph, alice := sharedtest.HoldPages(t, wk), access.AsUser("alice")
	onlyMe := func() error {
		_, err := wk.MakePrivateSpaceOp(ph, alice, "fresh", "Fresh")
		return err
	}
	lock := wk.StatePath(people.SpaceFilesDir, "~alice", ".fresh.lock") // a folder there: the file can't be written
	if err := os.MkdirAll(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := onlyMe(); err == nil {
		t.Fatal("not stopped")
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if err := onlyMe(); err != nil {
		t.Fatalf("asked again after a stop: %v", err)
	}
	if err := onlyMe(); err == nil || err.Error() != "You have a private space fresh." || !wk.ownPrivateSpace(alice, "fresh") {
		t.Errorf("asked again once made: %v", err)
	}
}
