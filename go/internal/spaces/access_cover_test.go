package spaces

// Who reads the name of a task list in a commit's message (HideCommitNames,
// listChangeHidden: told by the registries as the commit had them), and
// the small decisions of who may do or see what beside it: the public
// mode, managing a list, the spaces offered for a new one, the folders
// that hold places, uploads, unsaved files, the guide's folders, the
// spaces the task tools reach and the private spaces search offers.

import (
	"os"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// spacesMsgListChangedHidden: access.MsgListChangedHidden under the name
// the wiki's tests once forwarded it as, for the spaces' tests moved from
// there.
const spacesMsgListChangedHidden = access.MsgListChangedHidden

// accessCoverRegistry: the wiki-relative path of owner's list registry, as
// a commit's files name it.
func accessCoverRegistry(t *testing.T, wk *spacesTestWiki, owner access.Owner) string {
	t.Helper()
	rel, ok := wk.WikiRel(wk.TaskFiles.ListsPath(owner))
	if !ok {
		t.Fatalf("no registry path for %q", owner)
	}
	return rel
}

// accessCoverSays: msg of the commit sha of the store key, hidden the files user doesn't
// see, as each of the users reads it, against what each is to read. The
// SQLite store keeps every space, so the commit is the store ""'s there.
func accessCoverSays(t *testing.T, wk *spacesTestWiki, key storage.StoreKey, sha, msg string, hidden []string, want map[string]string) {
	t.Helper()
	if storetest.KeptWhole() {
		key = ""
	}
	for user, w := range want {
		if got := wk.HideCommitNames(access.AsUser(user), storage.VersionAt{Store: key, ID: storage.Version(sha)}, msg, hidden); got != w {
			t.Errorf("%q (commit %.8s) to %s: %q, want %q", msg, sha, user, got, w)
		}
	}
}

// A list of the space dev, made, renamed and deleted: the commit's message
// names it by a name no list has any more (namesListUnseen can't tell), so
// the registries as each commit had them tell bob, who isn't in dev, only
// that a list changed; alice, in dev, reads the message as written.
func TestHistoryHidesTheNameOfAListOfASpaceUnseen(t *testing.T) {
	t.Parallel()
	wk := spacesImportOpWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	alice := access.AsUser("alice")
	dev := accessCoverRegistry(t, wk, taskmodel.SpaceOwner("dev"))
	hiddenMsg := spacesMsgListChangedHidden.With().String()
	if _, err := wk.CreateListOp(ph, alice, "secretplan", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	made := storetest.HeadSHA(t, wk.Store, "dev")
	msg := "Make list #secretplan"
	accessCoverSays(t, wk, "dev", made, msg, []string{dev}, map[string]string{"bob": hiddenMsg, "alice": msg})

	if _, err := wk.RenameListOp(ph, alice, "dev/secretplan", "plainname", ""); err != nil {
		t.Fatal(err)
	}
	renamed := storetest.HeadSHA(t, wk.Store, "dev")
	msg = "Rename list #secretplan" // its old name alone, which no list has today
	if wk.NamesListUnseen(access.AsUser("bob"), msg) {
		t.Fatalf("the old name is still a list's today; the test asks nothing of the commit's registries")
	}
	accessCoverSays(t, wk, "dev", renamed, msg, []string{dev}, map[string]string{"bob": hiddenMsg, "alice": msg})
	// A name no registry of the commit had is no list of dev's: shown.
	other := "Rename list #nothere to #elsewhere"
	accessCoverSays(t, wk, "dev", renamed, other, []string{dev}, map[string]string{"bob": other, "alice": other})

	if _, err := wk.DeleteListOp(ph, alice, "dev/plainname", "", false, "", ""); err != nil { // empty: asks nothing
		t.Fatal(err)
	}
	deleted := storetest.HeadSHA(t, wk.Store, "dev")
	if deleted == renamed {
		t.Fatal("the delete made no commit")
	}
	msg = "Delete list #plainname"
	if wk.NamesListUnseen(access.AsUser("bob"), msg) {
		t.Fatal("the deleted list's name is still a list's today")
	}
	accessCoverSays(t, wk, "dev", deleted, msg, []string{dev}, map[string]string{"bob": hiddenMsg, "alice": msg})
}

// Without a commit any file of a place whose tasks the reader
// doesn't see hides a message about a list; a file of a place whose tasks
// they see hides nothing, and with a commit neither does a list name of
// that place.
func TestHistoryHidesAListNameByTheFilesWithoutACommit(t *testing.T) {
	t.Parallel()
	wk := spacesImportOpWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	dev := accessCoverRegistry(t, wk, taskmodel.SpaceOwner("dev"))
	main := accessCoverRegistry(t, wk, taskmodel.SharedOwner())
	hiddenMsg := spacesMsgListChangedHidden.With().String()
	msg := "Rename list #anything to #else"
	accessCoverSays(t, wk, "", "", msg, []string{dev}, map[string]string{"bob": hiddenMsg, "alice": msg})
	accessCoverSays(t, wk, "", "", msg, []string{main}, map[string]string{"bob": msg, "alice": msg})
	spacesMustList(ph, t, wk, "alice", "board", false)
	made := storetest.HeadSHA(t, wk.Store, "main")
	board := "Make list #board"
	accessCoverSays(t, wk, "main", made, board, []string{main}, map[string]string{"bob": board, "vera": board})
}

// A list moved out of dev into the main space, in the words Zonewiki writes
// for that move: bob, who reads the main space, reads them in its
// commit of the move (its repository's; dev's has its own). Any other message naming it (a revert
// quoting the move) says only that a list changed. A list moved the other
// way, into dev, is hidden from bob in the same words.
func TestHistoryNamesAListMovedToWhereTheReaderSees(t *testing.T) {
	t.Parallel()
	wk := spacesImportOpWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	alice := access.AsUser("alice")
	dev := accessCoverRegistry(t, wk, taskmodel.SpaceOwner("dev"))
	hiddenMsg := spacesMsgListChangedHidden.With().String()
	if _, err := wk.CreateListOp(ph, alice, "moving", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	_, asked := wk.SetListPlaceOp(ph, alice, "dev/moving", "", "", "")
	if _, err := wk.SetListPlaceOp(ph, alice, "dev/moving", "", sharedtest.AskDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	into, out := storetest.HeadSHA(t, wk.Store, "main"), storetest.HeadSHA(t, wk.Store, "dev")
	msg := commitwords.ListMovedTo.Words("moving", tasksyntax.PlaceWords(taskmodel.SharedOwner()).String())
	main := accessCoverRegistry(t, wk, taskmodel.SharedOwner())
	accessCoverSays(t, wk, "main", into, msg, []string{main}, map[string]string{"bob": msg, "alice": msg})
	revert := `Revert "` + msg + `"`
	accessCoverSays(t, wk, "dev", out, revert, []string{dev}, map[string]string{"bob": hiddenMsg, "alice": revert})

	spacesMustList(ph, t, wk, "alice", "beds", false)
	_, asked = wk.SetListPlaceOp(ph, alice, "beds", "dev", "", "")
	if _, err := wk.SetListPlaceOp(ph, alice, "beds", "dev", sharedtest.AskDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	in := storetest.HeadSHA(t, wk.Store, "dev")
	if _, err := wk.RenameListOp(ph, alice, "dev/beds", "plots", ""); err != nil { // no list is called beds today
		t.Fatal(err)
	}
	msg = commitwords.ListMovedTo.Words("beds", tasksyntax.PlaceWords(taskmodel.SpaceOwner("dev")).String())
	accessCoverSays(t, wk, "dev", in, msg, []string{dev}, map[string]string{"bob": hiddenMsg, "alice": msg})
}

// When the wiki's folder can't be listed, no made space's list names are known: a
// message that may name a list ("#") is hidden from every reader, as when
// the commit's registries can't be read, not read as naming none of a
// space's lists. The failed listing isn't kept as the answer: once
// it reads again, bob reads a message naming no list of dev's, and
// alice dev's.
func TestHistoryHidesAListNameWhenSpacesCantBeListed(t *testing.T) {
	spacesOnDiskOnly(t, "a file or folder whose mode keeps it from being read")
	t.Parallel()
	wk := spacesImportOpWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	hiddenMsg := spacesMsgListChangedHidden.With().String()
	if _, err := wk.CreateListOp(ph, alice, "secretplan", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	made := storage.VersionAt{Store: "dev", ID: storage.Version(storetest.HeadSHA(t, wk.Store, "dev"))}
	msg, other := "Make list #secretplan", "Make list #nothere"
	if got := wk.HideCommitNames(bob, made, msg, nil); got != hiddenMsg {
		t.Fatalf("the spaces listed: %q to bob, want it hidden", got)
	}
	kept := wk.SpaceLists.Load()
	spaces := wk.Cfg.Data // each space is a folder of it
	unreadable(t, spaces)
	for _, user := range []access.Asker{alice, bob} {
		for _, m := range []string{msg, other} {
			if got := wk.HideCommitNames(user, made, m, nil); got != hiddenMsg {
				t.Errorf("the spaces unlisted: %q to %s reads %q, want it hidden", m, user.Name, got)
			}
		}
	}
	if wk.SpaceLists.Load() != kept {
		t.Error("the failed listing was kept as the spaces' lists")
	}
	if err := os.Chmod(spaces, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := wk.HideCommitNames(bob, made, msg, nil); got != hiddenMsg {
		t.Errorf("listed again: %q to bob, want it hidden", got)
	}
	for _, c := range []struct {
		user access.Asker
		msg  string
	}{{bob, other}, {alice, msg}} {
		if got := wk.HideCommitNames(c.user, made, c.msg, nil); got != c.msg {
			t.Errorf("listed again: %q to %s reads %q", c.msg, c.user.Name, got)
		}
	}
}

// When a space's registry can't be read (unreadable, or not a registry),
// its lists' names aren't known: a message that may name one is hidden,
// and the failed reading isn't kept, so that once the file reads again (a
// chmod changes neither its time nor its size) its names are read from it.
func TestHistoryHidesAListNameWhenASpacesRegistryCantBeRead(t *testing.T) {
	spacesOnDiskOnly(t, "a file or folder whose mode keeps it from being read")
	t.Parallel()
	wk := spacesImportOpWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	hiddenMsg := spacesMsgListChangedHidden.With().String()
	if _, err := wk.CreateListOp(ph, alice, "secretplan", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	made := storage.VersionAt{Store: "dev", ID: storage.Version(storetest.HeadSHA(t, wk.Store, "dev"))}
	msg := "Make list #secretplan"
	// Unread before it is unreadable: a reading kept from before would
	// answer for it.
	kept := wk.SpaceLists.Load()
	registry := wk.TaskFiles.ListsPath(taskmodel.SpaceOwner("dev"))
	unreadable(t, registry)
	if got := wk.HideCommitNames(bob, made, msg, nil); got != hiddenMsg {
		t.Errorf("registry unreadable: %q to bob, want it hidden", got)
	}
	if wk.SpaceLists.Load() != kept {
		t.Error("the failed reading was kept as the spaces' lists")
	}
	if err := os.Chmod(registry, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := wk.HideCommitNames(bob, made, msg, nil); got != hiddenMsg {
		t.Errorf("readable again: %q to bob, want it hidden", got)
	}
	if got := wk.HideCommitNames(alice, made, msg, nil); got != msg {
		t.Errorf("readable again: %q to alice reads %q", msg, got)
	}
	kept = wk.SpaceLists.Load()
	if err := os.WriteFile(registry, []byte("{not a registry"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := wk.HideCommitNames(bob, made, msg, nil); got != hiddenMsg {
		t.Errorf("registry corrupt: %q to bob, want it hidden", got)
	}
	if wk.SpaceLists.Load() != kept {
		t.Error("the corrupt reading was kept as the spaces' lists")
	}
}

// accessCoverWiki: users alice (in dev), bob, and vera, a viewer in dev,
// with git; alice's main-space list board made.
func accessCoverWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk, _ := spacesConfig(t, spacesEntriesUser("alice", "groups = dev\n")+spacesEntriesUser("bob", "")+spacesEntriesUser("vera", "role = viewer\ngroups = dev\n"))
	wk.WithPagesLocked(func(ph shared.PagesHeld) { spacesMustList(ph, t, wk, "alice", "board", false) })
	return wk
}

// Who can't write a list manages none of it, though named its owner; its
// maker and a writer named its owner do.
func TestCanManageListNeedsWrite(t *testing.T) {
	t.Parallel()
	wk := accessCoverWiki(t)
	l, ok := wk.TaskLists(access.AsUser("alice"))["board"]
	if !ok {
		t.Fatalf("no list board: %v", wk.TaskLists(access.AsUser("alice")))
	}
	if wk.CanManageList(access.AsUser("vera"), l) {
		t.Error("a viewer manages a list")
	}
	l.Owners = append(l.Owners, "vera", "bob")
	if wk.CanManageList(access.AsUser("vera"), l) {
		t.Error("a viewer among a list's owners manages it")
	}
	if !wk.CanManageList(access.AsUser("bob"), l) {
		t.Error("a writer among a list's owners doesn't manage it")
	}
	if !wk.CanManageList(access.AsUser("alice"), l) {
		t.Error("the list's maker doesn't manage it")
	}
}

// The task tools reach the main space, Private and its private spaces, and
// the spaces a user is in: dev and alice's private space shed for alice,
// neither for bob; who isn't in a narrowed main space doesn't reach it.
func TestListSpacesReached(t *testing.T) {
	t.Parallel()
	wk := accessCoverWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	if _, err := wk.MakePrivateSpaceOp(ph, access.AsUser("alice"), "shed", ""); err != nil {
		t.Fatal(err)
	}
	for user, want := range map[string][]string{
		"alice": {tasksyntax.AddressMain, tasksyntax.AddressPrivate, "private/shed", "dev"},
		"bob":   {tasksyntax.AddressMain, tasksyntax.AddressPrivate},
	} {
		if got := wk.ListSpacesReached(access.AsUser(user)); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", user, got, want)
		}
	}
	spacesWriteSpace(t, wk, place.MainSpaceFile, "members = alice:owns\n")
	if got := wk.ListSpacesReached(access.AsUser("bob")); slices.Contains(got, tasksyntax.AddressMain) {
		t.Errorf("bob, outside the main space, reaches it: %v", got)
	}
	if got := wk.ListSpacesReached(access.AsUser("alice")); !slices.Contains(got, tasksyntax.AddressMain) {
		t.Errorf("alice, the main space's owner, doesn't reach it: %v", got)
	}
}

// Search offers a user their own private spaces alone.
func TestPrivateWhereOnlyOwn(t *testing.T) {
	t.Parallel()
	wk := accessCoverWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	if _, err := wk.MakePrivateSpaceOp(ph, access.AsUser("alice"), "shed", "The shed"); err != nil {
		t.Fatal(err)
	}
	got := wk.PrivateWhere(access.AsUser("alice"))
	if len(got) != 1 || got[0].Value != "private/shed" {
		t.Errorf("alice's: %+v", got)
	}
	if got := wk.PrivateWhere(access.AsUser("bob")); len(got) != 0 {
		t.Errorf("bob's: %+v", got)
	}
}
