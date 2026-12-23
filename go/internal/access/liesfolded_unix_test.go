//go:build unix

package access

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/modetest"
)

// A name the store can't tell is free (a folder on the way it can't
// list, a name it holds none by) is taken; one that lies there in another
// case is, and one that isn't there isn't (the store's Taken).
func TestFolderLiesTakesWhatTheStoreCantTell(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, map[string]string{"~/alice/home/p": "# P\n"})
	withUsers(t, ac, "alice")
	if !ac.FolderLies("~/Alice/home") || !ac.FolderLies("~/alice/home") || ac.FolderLies("~/bob/home") {
		t.Fatal("a listed folder doesn't answer as it holds")
	}
	if !ac.FolderLies("~/bob/home", "main/.git") {
		t.Error("a name the store holds none by reads as free")
	}
}

// A ~/ or the wiki's top that can't be listed is no proof that nothing
// stray lies there: the start's warnings get the error, not an empty list.
func TestStrayFoldersCantBeListed(t *testing.T) {
	accessOnDiskOnly(t, "a folder that can't be listed (chmod) only a disk has")
	if !modetest.FolderModeHolds(t) {
		t.Skip("root lists any folder")
	}
	ac := testAccess(t, map[string]string{"~/carol/home/c": "# C\n", "main/loose": "# L\n"})
	withUsers(t, ac, "carol")
	users := filepath.Join(ac.Cfg.Data, "~")
	if err := os.Chmod(users, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(users, 0o755) })
	if got, err := ac.StrayPrivate(); err == nil {
		t.Errorf("~/ unlisted reads as %v", got)
	}
	top := filepath.Dir(users)
	if err := os.Chmod(top, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(top, 0o755) })
	if got, err := ac.StraySpaces(); err == nil {
		t.Errorf("the top unlisted reads as %v", got)
	}
	if got, err := ac.StrayPrivate(); err == nil {
		t.Errorf("the top unlisted reads as %v", got)
	}
}

// Where each space is a store, the strays are read from the stores' folders on disk:
// a user's folder there that can't be listed is the error of both, never
// "none stray".
func TestStrayFoldersSpacedCantBeListed(t *testing.T) {
	if !modetest.FolderModeHolds(t) {
		t.Skip("root lists any folder")
	}
	ac := listingsSpacedAccess(t)
	alice := filepath.Join(ac.Cfg.Data, "~", "alice")
	if err := os.Chmod(alice, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(alice, 0o755) })
	if got, err := ac.StrayPrivate(); err == nil {
		t.Errorf("~/alice unlisted reads as %v", got)
	}
	if got, err := ac.StraySpaces(); err == nil {
		t.Errorf("~/alice unlisted reads as %v", got)
	}
}
