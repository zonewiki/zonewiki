package access

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// placeOnDiskAccess: listingsSpacedAccess with, at places no store keeps,
// a made and a private space's each: a folder holding a page, an empty
// one, a file, a link; Garden in another case, and ~/erin a link.
func placeOnDiskAccess(t *testing.T) *Access {
	t.Helper()
	ac := listingsSpacedAccess(t)
	storetest.Unmade(t, ac.Store, "~/bob/home", "~/erin/home")
	for _, at := range []string{"", "~/alice/"} {
		listingsSpacedWrite(t, ac, at+"full/page.md", "# Page\n")
		mustDo(t, os.Mkdir(filepath.Join(ac.Cfg.Data, filepath.FromSlash(at+"empty")), 0o755))
		listingsSpacedWrite(t, ac, at+"plain", "x")
		mustDo(t, os.Symlink(ac.Cfg.Data, filepath.Join(ac.Cfg.Data, filepath.FromSlash(at+"link"))))
		listingsSpacedWrite(t, ac, at+"Garden/page.md", "# Page\n")
	}
	mustDo(t, os.Symlink(ac.Cfg.Data, filepath.Join(ac.Cfg.Data, "~", "erin")))
	return ac
}

// In a store per space, what lies at a space's place that no store keeps
// is there for FolderLies (in any case) and for FolderUse: a file or a
// link as such, a folder, an empty one too, with an error, as no store
// says what is in it. A place with nothing is free, a store's own answers
// as before.
func TestPlaceOnDiskIsToldWhereNoStoreKeepsIt(t *testing.T) {
	ac := placeOnDiskAccess(t)
	for _, at := range []string{"", "~/alice/"} {
		for _, c := range []struct {
			name                          string
			lies, held, notFolder, failed bool
		}{
			{name: "loft"},
			{name: "full", lies: true, held: true, failed: true},
			{name: "empty", lies: true, held: true, failed: true},
			{name: "garden", lies: true, held: true, failed: true},
			{name: "plain", lies: true, held: true, notFolder: true},
			{name: "link", lies: true, held: true, notFolder: true},
		} {
			placeOnDiskCheck(t, ac, at+c.name, c.lies, c.held, c.notFolder, c.failed)
		}
	}
	placeOnDiskCheck(t, ac, "~/erin/journal", true, true, false, true) // a link on the way
	placeOnDiskCheck(t, ac, "~/bob/home", false, false, false, false)  // no folder of bob's
	placeOnDiskCheck(t, ac, "dev", true, true, false, false)
	placeOnDiskCheck(t, ac, "~/alice/journal", true, true, false, false)
}

// The folder a user's stores lie in (~/gone) lies there whatever is in it
// and in any case, though no store keeps any of it; a listing that fails
// takes it; one a store is kept in answers by its stores, as before.
func TestPlaceOnDiskIsToldOfAUsersFolder(t *testing.T) {
	ac := placeOnDiskAccess(t)
	listingsSpacedWrite(t, ac, "~/gone/journal/page.md", "# Page\n")
	listingsSpacedWrite(t, ac, "~/Bo/home/page.md", "# Page\n")
	listingsSpacedWrite(t, ac, "~/cy", "x")
	mustDo(t, os.Mkdir(filepath.Join(ac.Cfg.Data, "~", "empty"), 0o755))
	placeOnDiskCheck(t, ac, "~/gone", true, true, false, true)
	placeOnDiskCheck(t, ac, "~/bo", true, true, false, true)
	placeOnDiskCheck(t, ac, "~/empty", true, true, false, true)
	placeOnDiskCheck(t, ac, "~/cy", true, true, true, false)
	placeOnDiskCheck(t, ac, "~/erin", true, true, true, false) // a link
	placeOnDiskCheck(t, ac, "~/nobody", false, false, false, false)
	placeOnDiskCheck(t, ac, "~/alice", true, true, false, false) // her journal's store is kept
	listingsSpacedWrite(t, ac, "x/~/gone/page.md", "# Page\n")
	for _, folder := range []string{"x/~/gone", "~/gone/"} { // no user's folder, though named like one
		if there, notFolder, err := ac.PlaceOnDisk(folder); there || notFolder || err != nil {
			t.Errorf("%s is asked of the disk: %v, %v, %v", folder, there, notFolder, err)
		}
	}
	if !modetest.FolderModeHolds(t) {
		return
	}
	users := filepath.Join(ac.Cfg.Data, "~")
	mustDo(t, os.Chmod(users, 0o311))
	placeOnDiskCheck(t, ac, "~/nobody", true, true, false, true)
	mustDo(t, os.Chmod(users, 0o755))
}

// placeOnDiskCheck: what FolderLies and FolderUse say of folder.
func placeOnDiskCheck(t *testing.T, ac *Access, folder string, lies, held, notFolder, failed bool) {
	t.Helper()
	if got := ac.FolderLies(folder); got != lies {
		t.Errorf("%s lies: %v, want %v", folder, got, lies)
	}
	h, n, err := ac.FolderUse(folder)
	if h != held || n != notFolder || (err != nil) != failed {
		t.Errorf("%s: held %v, no folder %v, %v; want %v, %v, failing %v", folder, h, n, err, held, notFolder, failed)
	}
}

// A listing that fails takes the place, never "nothing there", and the
// log says which folder and why.
func TestPlaceOnDiskUnlistedIsTaken(t *testing.T) {
	if !modetest.FolderModeHolds(t) {
		t.Skip("this process lists a folder past its mode")
	}
	ac := placeOnDiskAccess(t)
	for folder, dir := range map[string]string{"loft": "", "~/alice/loft": "~/alice"} {
		dir = filepath.Join(ac.Cfg.Data, filepath.FromSlash(dir))
		mustDo(t, os.Chmod(dir, 0o311))
		log := plaintest.StderrOf(t, func() { placeOnDiskCheck(t, ac, folder, true, true, false, true) })
		mustDo(t, os.Chmod(dir, 0o755))
		if !strings.Contains(log, folder+" counts as taken") || !strings.Contains(log, dir+": permission denied") {
			t.Errorf("%s: the log doesn't say which folder and why: %q", folder, log)
		}
	}
}

// A git wiki whose pages can't be opened (its stores not read yet) names
// the one store "", as one kept whole does, and stays closed: every
// place is taken and FolderUse is the error, though nothing lies there.
func TestPlaceOnDiskWhereThePagesCantBeOpenedIsTaken(t *testing.T) {
	ac := listingsSpacedAccess(t)
	listingsSpacedWrite(t, ac, store.FormatFileName, "4\n")
	mustDo(t, ac.TakeFolder(ac.Cfg))
	if keys := ac.HistoryKeys(); len(keys) != 1 || keys[0] != "" {
		t.Fatalf("not the wiki it means to ask: keys %q", keys)
	}
	if marks, err := ac.HistoryMarks(); err == nil {
		t.Errorf("the stores' marks are told: %v", marks)
	}
	for _, folder := range []string{"loft", "~/alice/loft", "dev"} {
		if held, _, err := ac.FolderUse(folder); !ac.FolderLies(folder) || err == nil {
			t.Errorf("%s: lies %v, held %v, %v; want taken and the error", folder, ac.FolderLies(folder), held, err)
		}
		if _, _, err := ac.PlaceOnDisk(folder); err == nil {
			t.Errorf("%s: nothing on the disk, no error", folder)
		}
	}
}

// On a wiki kept whole on a space's paths (SQLite's) no folder on the
// disk is a space's: what the database holds alone takes a place.
func TestPlaceOnDiskIsNotAskedOnSQLite(t *testing.T) {
	if !storetest.KeptWhole() {
		t.Skip("a wiki kept whole on a space's paths is SQLite's (-tags sqlitestore)")
	}
	ac := spacesWiki(t)
	ac.SplitStores([]storage.StoreKey{""})
	for _, folder := range []string{"stray", "~/gone"} {
		mustDo(t, os.MkdirAll(filepath.Join(ac.Cfg.Data, filepath.FromSlash(folder)), 0o755))
		placeOnDiskCheck(t, ac, folder, false, false, false, false)
		if err := ac.PlaceLeftRefused(folder); err != nil {
			t.Errorf("%s, which the database holds nothing of: %v", folder, err)
		}
	}
}

// A place no store keeps, or that can't be looked at, is never "nothing
// there": it is refused (PlaceLeftRefused) and the log says why. A place
// where nothing lies is not.
func TestPlaceLeftRefusesWhatNoStoreKeeps(t *testing.T) {
	ac := placeOnDiskAccess(t)
	refused := func(folder, why string) {
		t.Helper()
		var err error
		log := plaintest.StderrOf(t, func() { err = ac.PlaceLeftRefused(folder) })
		if err == nil || err.Error() != msgPlaceFolderUnread.With(folder).String() {
			t.Errorf("%s: %v, want it refused as unread", folder, err)
		}
		if !strings.Contains(log, "what is in "+folder+" couldn't all be read") || !strings.Contains(log, why) {
			t.Errorf("%s: the log doesn't say why: %q", folder, log)
		}
	}
	for _, at := range []string{"", "~/alice/"} {
		for _, name := range []string{"full", "empty", "plain", "link"} {
			refused(at+name, filepath.Join(ac.Cfg.Data, filepath.FromSlash(at+name))+" lies there, which no store keeps")
			if _, err := os.Lstat(filepath.Join(ac.Cfg.Data, filepath.FromSlash(at+name))); err != nil {
				t.Errorf("%s%s is gone: %v", at, name, err)
			}
		}
		if !pagefiles.Exists(filepath.Join(ac.Cfg.Data, filepath.FromSlash(at+"full/page.md"))) {
			t.Errorf("%sfull's page is gone", at)
		}
		if err := ac.PlaceLeftRefused(at + "loft"); err != nil {
			t.Errorf("%sloft, where nothing lies: %v", at, err)
		}
		if _, err := os.Lstat(filepath.Join(ac.Cfg.Data, "garden")); err == nil {
			continue // a disk that ignores case: Garden is garden
		}
		if err := ac.PlaceLeftRefused(at + "garden"); err != nil {
			t.Errorf("%sgarden, beside Garden alone: %v", at, err)
		}
	}
	if modetest.FolderModeHolds(t) {
		alice := filepath.Join(ac.Cfg.Data, "~", "alice")
		mustDo(t, os.Chmod(alice, 0o600))
		refused("~/alice/loft", "permission denied")
		mustDo(t, os.Chmod(alice, 0o755))
	}
}
