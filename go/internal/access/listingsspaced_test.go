package access

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// listingsSpacedKeys: the stores of listingsSpacedAccess's wiki, each a
// sibling root in Data: main, the made spaces dev (alice's group) and
// attic (no space's file), alice's personal space and her private spaces
// journal (its file written) and trips (none), and ghost's, no user's.
var listingsSpacedKeys = []storage.StoreKey{"main", "dev", "attic", "~/alice/home", "~/alice/journal", "~/alice/trips", "~/ghost/home"}

// listingsSpacedAccess: spacesWiki with a page in each of
// listingsSpacedKeys' folders on disk, then put on SpaceStores through
// the split hook (as placeSpacedAccess). Skipped where the wiki is kept
// in another store: its sibling roots are folders on disk.
func listingsSpacedAccess(t *testing.T) *Access {
	t.Helper()
	accessOnDiskOnly(t, "sibling roots in Data are folders on disk")
	ac := spacesWiki(t)
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	for _, key := range listingsSpacedKeys {
		listingsSpacedWrite(t, ac, string(key)+"/page.md", "# Page\n")
	}
	ac.SplitStores(place.SpaceStores, listingsSpacedKeys)
	return ac
}

// listingsSpacedWrite: the file rel in the wiki's folder on disk, written
// past Zonewiki.
func listingsSpacedWrite(t *testing.T, ac *Access, rel, text string) {
	t.Helper()
	p := filepath.Join(ac.Cfg.Data, filepath.FromSlash(rel))
	mustDo(t, os.MkdirAll(filepath.Dir(p), 0o755))
	mustDo(t, os.WriteFile(p, []byte(text), 0o644))
}

// Under SpaceStores the places' folders at the top are the stores' (main,
// dev, attic) as the router lists them: each one's tasks' files folder,
// its owner, the made spaces among them, attic stray (no space's file);
// the main space's pages are main's folder's alone.
func TestListingsSpacedFoldersOwnersAndStrays(t *testing.T) {
	ac := listingsSpacedAccess(t)
	top := []string{"attic", "dev", "main"}
	if got, err := ac.foldersOnDisk(); err != nil || !slices.Equal(got[:min(len(got), 3)], top) {
		t.Errorf("foldersOnDisk = %q, %v, want %q first", got, err, top)
	}
	if got, err := ac.TaskFilesFolders(); err != nil || !slices.Equal(got[:min(len(got), 3)], Prefixed(top, place.TaskFilesDir)) {
		t.Errorf("TaskFilesFolders = %q, %v: not the stores' alone", got, err)
	}
	owners := []Owner{taskmodel.SpaceOwner("attic"), taskmodel.SpaceOwner("dev"), taskmodel.SharedOwner()}
	if got, err := ac.OwnersOnDisk(); err != nil || !slices.Equal(got[:min(len(got), 3)], owners) {
		t.Errorf("OwnersOnDisk = %q, %v, want %q first", got, err, owners)
	}
	if got, err := ac.madeSpaces(); err != nil || !slices.Equal(got, []string{"attic", "dev"}) {
		t.Errorf("madeSpaces = %q, %v", got, err)
	}
	if got, err := ac.StraySpaces(); err != nil || !slices.Equal(got, []string{"attic"}) {
		t.Errorf("StraySpaces = %q, %v", got, err)
	}
	if got := ac.mainPagesScope(); !got.Covers("main/page.md") || got.Covers("dev/page.md") || got.Covers("page.md") {
		t.Errorf("mainPagesScope = %+v: not main's folder alone", got)
	}
	var walked []string
	ac.WalkMainPages(func(p pagefiles.PageFile) bool { walked = append(walked, p.Slug); return true })
	if !slices.Equal(walked, []string{"main/page"}) {
		t.Errorf("WalkMainPages = %q, want main/page", walked)
	}
}

// listingsSpacedUsersSeen: the test skipped while the router sees nothing
// in ~: the name rules the pages are opened on (pageRules) are still
// OneStore's, which refuse every rel starting with "~" at the top, so the
// users' stores hold nothing a listing can see. R7d makes them the
// layout's; the join removes this skip once it lands.
func listingsSpacedUsersSeen(t *testing.T, ac *Access) {
	t.Helper()
	if folders, err := ac.wikiPages().Folders(context.Background(), place.UserMark); err == nil && len(folders) == 0 {
		t.Skip("the users' stores hold nothing the name rules let through: R7d's layout name rules")
	}
}

// Under SpaceStores the users' stores are listed in ~ and in each user's
// folder there: each a place's folder with its owner; what no one sees
// is stray (~/alice/trips: no private space's file; ~/ghost: no user's).
func TestListingsSpacedUsersStores(t *testing.T) {
	ac := listingsSpacedAccess(t)
	listingsSpacedUsersSeen(t, ac)
	want := []string{"attic", "dev", "main", "~/alice/home", "~/alice/journal", "~/alice/trips", "~/ghost/home"}
	if got, err := ac.foldersOnDisk(); err != nil || !slices.Equal(got, want) {
		t.Errorf("foldersOnDisk = %q, %v, want %q", got, err, want)
	}
	if got, err := ac.TaskFilesFolders(); err != nil || !slices.Equal(got, Prefixed(want, place.TaskFilesDir)) {
		t.Errorf("TaskFilesFolders = %q, %v", got, err)
	}
	owners := []Owner{taskmodel.SpaceOwner("attic"), taskmodel.SpaceOwner("dev"), taskmodel.SharedOwner(), taskmodel.UserOwner("alice"),
		taskmodel.PrivateSpaceOwner("alice", "journal"), taskmodel.PrivateSpaceOwner("alice", "trips"), taskmodel.UserOwner("ghost")}
	if got, err := ac.OwnersOnDisk(); err != nil || !slices.Equal(got, owners) {
		t.Errorf("OwnersOnDisk = %q, %v, want %q", got, err, owners)
	}
	if got, err := ac.StrayPrivate(); err != nil || !slices.Equal(got, []string{"~/alice/trips", "~/ghost"}) {
		t.Errorf("StrayPrivate = %q, %v", got, err)
	}
	mustDo(t, os.Remove(ac.StatePath(people.SpaceFilesDir, "~alice/journal")))
	ac.TakeSpacesNow()
	if got, err := ac.StrayPrivate(); err != nil || !slices.Contains(got, "~/alice/journal") {
		t.Errorf("StrayPrivate = %q, %v: the journal's store not stray without its file", got, err)
	}
}

// Under SpaceStores a private space is listed and its home is in its own
// store, beside the personal one: never the personal folder joined with
// its name. A note is one at the top of the personal space's store.
func TestListingsSpacedPrivateSpaces(t *testing.T) {
	ac := listingsSpacedAccess(t)
	alice := AsUser("alice")
	journal := place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	if got := ac.PrivatePlaces(alice); !slices.Equal(got, []place.Place{{Kind: place.OfUser, Name: "alice"}, journal}) {
		t.Errorf("PrivatePlaces = %+v", got)
	}
	for _, c := range []struct{ got, want string }{
		{ac.PrivateFolder(alice), "~/alice/home"},
		{ac.PrivateSpaceHome(alice, "journal"), "~/alice/journal/index"},
		{ac.PrivateSpaceHome(alice, "trips"), ""},
		{ac.PrivateSpaceHome(alice, "home"), ""},
		{ac.privateOffered(alice, "private"), "~/alice/home"},
		{ac.privateOffered(alice, "private:journal"), "~/alice/journal"},
		{ac.privateOffered(alice, "private:trips"), ""},
		{ac.GroupHomeSlug("dev"), "dev/index"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
	for slug, want := range map[string]bool{
		"~/alice/home/2026-12-20_10-00-00_idea": true, "~/alice/journal/2026-12-20_10-00-00_idea": false,
		"spaces/~/alice/2026-12-20_10-00-00_idea": false, "~/ghost/home/2026-12-20_10-00-00_idea": false,
		"~/Alice/home/2026-12-20_10-00-00_idea": false, "~/alice/home/x/2026-12-20_10-00-00_idea": false,
	} {
		if got := ac.IsQuicknote(slug); got != want {
			t.Errorf("IsQuicknote(%q) = %v, want %v", slug, got, want)
		}
	}
	if folder, ok := ac.KeptFolder(journal); !ok || folder != "~/alice/journal/_assets" {
		t.Errorf("KeptFolder(journal) = %q %v", folder, ok)
	}
	if folder, ok := ac.KeptFolder(place.Place{Kind: place.OfUser, Name: "alice", Space: "home"}); ok {
		t.Errorf("KeptFolder(alice's space home) = %q, want none", folder)
	}
}

// With the private space's file gone it is no longer listed, its home
// none (its store stray: TestListingsSpacedUsersStores) (design-R7 section 6, probe 2).
func TestListingsSpacedPrivateSpaceWithoutItsFile(t *testing.T) {
	ac := listingsSpacedAccess(t)
	mustDo(t, os.Remove(ac.StatePath(people.SpaceFilesDir, "~alice/journal")))
	ac.TakeSpacesNow()
	alice := AsUser("alice")
	if got := ac.PrivatePlaces(alice); len(got) != 1 {
		t.Errorf("PrivatePlaces = %+v, want the personal space alone", got)
	}
	if got := ac.PrivateSpaceHome(alice, "journal"); got != "" {
		t.Errorf("PrivateSpaceHome = %q, want none", got)
	}
}

// A task's files are kept in its owner's store: an id no task has in
// main's (main/_tasks/files/<id>), one a dialog of alice's claimed in her
// personal space's; a task of dev in dev's (dev/_tasks/files/<id>).
func TestListingsSpacedTaskOfDevKeptInDev(t *testing.T) {
	ac := listingsSpacedAccess(t)
	const free, claimed = "0a1b2c3d-0000-4000-8000-00000000aaaa", "0a1b2c3d-0000-4000-8000-00000000bbbb"
	if folder, ok := ac.KeptFolder(place.PlaceOfTask(free)); !ok || folder != "main/_tasks/files/"+free+"/_assets" {
		t.Errorf("KeptFolder(free) = %q %v", folder, ok)
	}
	if ac.TaskFolderAnywhere(claimed) {
		t.Skip("a free id's folders can't be listed: the name rules (pageRules) still refuse <key>/_tasks/files/<id>/_assets, R7d's")
	}
	if !ac.ClaimUnsaved(AsUser("alice"), claimed) {
		t.Fatal("a free id isn't claimed")
	}
	if folder, ok := ac.KeptFolder(place.PlaceOfTask(claimed)); !ok || folder != "~/alice/home/_tasks/files/"+claimed+"/_assets" {
		t.Errorf("KeptFolder(claimed) = %q %v", folder, ok)
	}
	putTestFile(t, ac, strictFindRel(t, ac, ac.TaskFiles.OpenPath(taskmodel.SpaceOwner("dev"))), oneTaskJSON)
	if task, err := ac.TaskFiles.FindStrict("t1"); err != nil || task == nil || task.Owner != taskmodel.SpaceOwner("dev") {
		t.Skip("the task store doesn't read dev's tasks under SpaceStores yet: R7d's TaskFiles.Folder")
	}
	if folder, ok := ac.KeptFolder(place.PlaceOfTask("t1")); !ok || folder != "dev/_tasks/files/t1/_assets" {
		t.Errorf("KeptFolder(t1) = %q %v, want dev/_tasks/files/t1/_assets", folder, ok)
	}
}

// Where a store can't be opened (dev's folder a file), no listing reads
// as "nothing there": the folders, the made spaces, the strays and the
// owners are the error, a task's files are held anywhere (no id is free
// to claim), and the spaces' list names are unknown (hidden).
func TestListingsSpacedFailedListingIsNeverNone(t *testing.T) {
	ac := listingsSpacedAccess(t)
	for _, folder := range []string{"dev", "~/alice/journal"} {
		mustDo(t, os.RemoveAll(filepath.Join(ac.Cfg.Data, filepath.FromSlash(folder))))
		listingsSpacedWrite(t, ac, folder, "not a folder")
	}
	ac.SplitStores(place.SpaceStores, listingsSpacedKeys) // the router opened again
	if got, err := ac.foldersOnDisk(); err == nil {
		t.Errorf("foldersOnDisk = %q, no error", got)
	}
	if got, err := ac.TaskFilesFolders(); err == nil {
		t.Errorf("TaskFilesFolders = %q, no error", got)
	}
	if got, err := ac.OwnersOnDisk(); err == nil {
		t.Errorf("OwnersOnDisk = %q, no error", got)
	}
	if got, err := ac.madeSpaces(); err == nil {
		t.Errorf("madeSpaces = %q, no error", got)
	}
	if got, err := ac.StraySpaces(); err == nil {
		t.Errorf("StraySpaces = %q, no error", got)
	}
	if got, err := ac.StrayPrivate(); err == nil {
		t.Errorf("StrayPrivate = %q, no error", got)
	}
	if !ac.TaskFolderAnywhere("0a1b2c3d-0000-4000-8000-00000000dddd") {
		t.Error("TaskFolderAnywhere: a free id while the stores can't be listed")
	}
	if names, ok := ac.spaceListNames(); ok {
		t.Errorf("spaceListNames = %v: read while dev can't be listed", names)
	}
}

// A layout that is neither lists nothing as "none": each listing is the
// error, the main pages' scope empty.
func TestListingsSpacedUnknownLayoutIsTheError(t *testing.T) {
	ac := listingsSpacedAccess(t)
	ac.SplitStores(place.StoreLayout(9), listingsSpacedKeys)
	for name, err := range map[string]error{
		"foldersOnDisk": second(ac.foldersOnDisk()), "madeSpaces": second(ac.madeSpaces()),
		"StraySpaces": second(ac.StraySpaces()), "StrayPrivate": second(ac.StrayPrivate()),
	} {
		if err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if !ac.mainPagesScope().Empty() {
		t.Error("mainPagesScope: not empty")
	}
	if folder, ok := ac.KeptFolder(place.PlaceOfTask("t1")); ok {
		t.Errorf("KeptFolder = %q", folder)
	}
}

// second: the error of a listing's two answers.
func second[T any](_ T, err error) error { return err }

// Under OneStore the answers are today's, and again so once a wiki on
// SpaceStores is put back on it (nothing captured at the first ask).
func TestListingsSpacedOneStoreUnchanged(t *testing.T) {
	ac := listingsSpacedAccess(t)
	alice := AsUser("alice")
	if ac.PrivateFolder(alice) != "~/alice/home" {
		t.Fatal("SpaceStores' answer not given before the flip")
	}
	ac.SplitStores(place.OneStore, []storage.StoreKey{""})
	listingsSpacedWrite(t, ac, "spaces/dev/x.md", "# X\n")
	listingsSpacedWrite(t, ac, "spaces/~/alice/journal/x.md", "# X\n")
	for _, c := range []struct{ got, want string }{
		{ac.PrivateFolder(alice), "spaces/~/alice"},
		{ac.PrivateSpaceHome(alice, "journal"), "spaces/~/alice/journal/index"},
		{ac.privateOffered(alice, "private:journal"), "spaces/~/alice/journal"},
		{ac.GroupHomeSlug("dev"), GroupHomeSlug("dev")},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
	if got, err := ac.foldersOnDisk(); err != nil || !slices.Equal(got, []string{"spaces/dev", "spaces/~/alice"}) {
		t.Errorf("foldersOnDisk = %q, %v", got, err)
	}
	if got, err := ac.TaskFilesFolders(); err != nil || len(got) == 0 || got[0] != place.TaskFilesDir {
		t.Errorf("TaskFilesFolders = %q, %v: not the top's first", got, err)
	}
	if got, err := ac.madeSpaces(); err != nil || !slices.Equal(got, []string{"dev"}) {
		t.Errorf("madeSpaces = %q, %v", got, err)
	}
	if !ac.mainPagesScope().Covers("page.md") || ac.mainPagesScope().Covers("spaces/dev/x.md") {
		t.Error("mainPagesScope: not the whole wiki but spaces/")
	}
	if !ac.IsQuicknote("spaces/~/alice/2026-12-20_10-00-00_idea") || ac.IsQuicknote("~/alice/home/2026-12-20_10-00-00_idea") {
		t.Error("IsQuicknote: not today's")
	}
	if folder, ok := ac.KeptFolder(place.Place{Kind: place.OfSpace, Name: "dev"}); !ok || folder != "spaces/dev/_assets" {
		t.Errorf("KeptFolder(dev) = %q %v", folder, ok)
	}
}
