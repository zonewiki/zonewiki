package access

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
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

// Under SpaceStores the users' stores are listed in ~ and in each user's
// folder there: each a place's folder with its owner; the folder of no
// user is stray (~/ghost), a private space's store never, with its file
// or without (~/alice/trips), as OneStore tells admins no private space
// names (round 1, M3).
func TestListingsSpacedUsersStores(t *testing.T) {
	ac := listingsSpacedAccess(t)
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
	if got, err := ac.StrayPrivate(); err != nil || !slices.Equal(got, []string{"~/ghost"}) {
		t.Errorf("StrayPrivate = %q, %v, want ~/ghost alone", got, err)
	}
	mustDo(t, os.Remove(ac.StatePath(people.SpaceFilesDir, "~alice/journal")))
	ac.TakeSpacesNow()
	if got, err := ac.StrayPrivate(); err != nil || !slices.Equal(got, []string{"~/ghost"}) {
		t.Errorf("StrayPrivate = %q, %v: a private space's name told without its file", got, err)
	}
	if got, err := ac.StraySpaces(); err != nil || !slices.Equal(got, []string{"attic"}) {
		t.Errorf("StraySpaces = %q, %v: attic, no space's, left out once the stores are read again", got, err)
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

// While the task store's folders are not the layout's, whose a task's
// files are can't be told (a task of dev would read as no task, its
// files main's): no folder keeps any (design-R7 R7e round 1, M2).
func TestListingsSpacedTaskFilesNoOnesOffTheLayout(t *testing.T) {
	ac := listingsSpacedAccess(t)
	ac.TaskFiles.Folder = place.OneStore.OwnerFolder // OneStore's, as before R7d
	const free = "0a1b2c3d-0000-4000-8000-00000000aaaa"
	if folder, ok := ac.KeptFolder(place.PlaceOfTask(free)); ok {
		t.Errorf("KeptFolder(free) = %q while the task store reads OneStore's folders", folder)
	}
}

// A claimed id's files are kept in no folder while the task store keeps
// its claimant's files elsewhere than the layout's folder of them, even
// with every owner the store reads on the layout (taskOwnerOnLayout's
// refusal): the files would be committed where the task store never looks.
func TestListingsSpacedClaimantOffTheLayoutKeptNowhere(t *testing.T) {
	ac := listingsSpacedAccess(t)
	const claimed = "0a1b2c3d-0000-4000-8000-00000000dddd"
	if !ac.ClaimUnsaved(AsUser("alice"), claimed) {
		t.Fatal("a free id isn't claimed")
	}
	users, folder := ac.TaskFiles.Users, ac.TaskFiles.Folder
	ac.TaskFiles.Users = func() []string { return slices.DeleteFunc(users(), func(u string) bool { return u == "alice" }) }
	ac.TaskFiles.Folder = func(o Owner) string {
		if o == taskmodel.UserOwner("alice") {
			return "elsewhere"
		}
		return folder(o)
	}
	if got, ok := ac.KeptFolder(place.PlaceOfTask(claimed)); ok {
		t.Errorf("KeptFolder(claimed) = %q while the task store keeps alice's files elsewhere", got)
	}
}

// A task's files are kept in its owner's store: an id no task has in
// main's (main/_tasks/files/<id>), one a dialog of alice's claimed in her
// personal space's, a task of dev in dev's (dev/_tasks/files/<id>); one
// whose owner no store keeps (a task of the visitor's) in none.
func TestListingsSpacedTaskOfDevKeptInDev(t *testing.T) {
	ac := listingsSpacedAccess(t)
	const free, claimed = "0a1b2c3d-0000-4000-8000-00000000aaaa", "0a1b2c3d-0000-4000-8000-00000000bbbb"
	if folder, ok := ac.KeptFolder(place.PlaceOfTask(free)); !ok || folder != "main/_tasks/files/"+free+"/_assets" {
		t.Errorf("KeptFolder(free) = %q %v", folder, ok)
	}
	if !ac.ClaimUnsaved(AsUser("alice"), claimed) {
		t.Fatal("a free id isn't claimed")
	}
	if folder, ok := ac.KeptFolder(place.PlaceOfTask(claimed)); !ok || folder != "~/alice/home/_tasks/files/"+claimed+"/_assets" {
		t.Errorf("KeptFolder(claimed) = %q %v", folder, ok)
	}
	putTestFile(t, ac, "dev/_tasks/tasks.json", oneTaskJSON)
	if folder, ok := ac.KeptFolder(place.PlaceOfTask("t1")); !ok || folder != "dev/_tasks/files/t1/_assets" {
		t.Errorf("KeptFolder(t1) = %q %v, want dev/_tasks/files/t1/_assets", folder, ok)
	}
}

// A task whose owner no store keeps (the visitor's, a private space
// home's, the zero Owner: place.OwnerSpace's refusal, NoOwnersFolder)
// keeps its files in no folder under SpaceStores, never
// spaces/~/_tasks/files/<id> (round 1, L2); OneStore's answers today's.
func TestListingsSpacedTaskOfNoStoresOwnerKeptNowhere(t *testing.T) {
	const id = "0a1b2c3d-0000-4000-8000-00000000cccc"
	for _, owner := range []Owner{taskmodel.UserOwner(store.Visitor), taskmodel.PrivateSpaceOwner("alice", "home"), {}} {
		if folder, ok := taskFilesKept(place.SpaceStores, owner, id); ok || folder != "" {
			t.Errorf("taskFilesKept(%q) = %q %v, want none", owner, folder, ok)
		}
	}
	if folder, ok := taskFilesKept(place.SpaceStores, taskmodel.SpaceOwner("dev"), id); !ok || folder != "dev/_tasks/files/"+id+"/_assets" {
		t.Errorf("taskFilesKept(dev) = %q %v", folder, ok)
	}
	if folder, ok := taskFilesKept(place.OneStore, taskmodel.UserOwner(store.Visitor), id); !ok || folder != "spaces/~/_visitor/_tasks/files/"+id+"/_assets" {
		t.Errorf("taskFilesKept(OneStore, visitor) = %q %v: not today's", folder, ok)
	}
}

// Under SpaceStores a list of dev's is named to no one outside dev in a
// commit message: its registry, dev/_tasks/lists.json, is read (round 1,
// M1), never taken for "no lists".
func TestListingsSpacedDevListNameHidden(t *testing.T) {
	ac := listingsSpacedAccess(t)
	putTestFile(t, ac, "dev/_tasks/lists.json", `{"lists":[{"name":"newplan"}]}`)
	msg := "Rename #newplan to x"
	if got := ac.HideNames(AsUser("bob"), msg, nil); got == msg {
		t.Errorf("dev's list is named to bob: %q", got)
	}
	if got := ac.HideNames(AsUser("alice"), msg, nil); got != msg {
		t.Errorf("dev's list is hidden from alice, in dev: %q", got)
	}
}

// Where a store can't be opened (dev's folder a file), no listing reads
// as "nothing there": the folders, the made spaces, the strays and the
// owners are the error, a task's files are held anywhere (no id is free
// to claim), and the spaces' list names are unknown (hidden). ghost's
// only store is broken too: ~ is listed from each user's first store that
// holds something (alice's from her home), so a broken private space
// beside it changes no answer of StrayPrivate's and isn't asked; a user
// folder no store of which can say is the error.
func TestListingsSpacedFailedListingIsNeverNone(t *testing.T) {
	ac := listingsSpacedAccess(t)
	for _, folder := range []string{"dev", "~/alice/journal", "~/ghost/home"} {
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
	// The strays are read from the folders on disk, which can be listed:
	// a file where a store's folder would be lies there, stray.
	if got, err := ac.StraySpaces(); err != nil || !slices.Equal(got, []string{"attic", "dev"}) {
		t.Errorf("StraySpaces = %q, %v", got, err)
	}
	if got, err := ac.StrayPrivate(); err != nil || !slices.Equal(got, []string{"~/ghost"}) {
		t.Errorf("StrayPrivate = %q, %v", got, err)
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
		{ac.GroupHomeSlug("dev"), "spaces/dev/index"},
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
