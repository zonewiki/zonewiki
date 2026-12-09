package wiki

// Who reads the name of a task list in a commit's message (HideCommitNames,
// listChangeHidden: told by the registries as the commit had them), and
// the small decisions of who may do or see what beside it: the public
// mode, managing a list, the spaces offered for a new one, the folders
// that hold places, uploads, unsaved files, the guide's folders, the
// spaces the task tools reach and the private spaces search offers.

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// accessCoverRegistry: the wiki-relative path of owner's list registry, as
// a commit's files name it.
func accessCoverRegistry(t *testing.T, wk *Wiki, owner Owner) string {
	t.Helper()
	rel, ok := wk.WikiRel(wk.TaskFiles.ListsPath(owner))
	if !ok {
		t.Fatalf("no registry path for %q", owner)
	}
	return rel
}

// accessCoverSays: msg of the commit sha, hidden the files user doesn't
// see, as each of the users reads it, against what each is to read.
func accessCoverSays(t *testing.T, wk *Wiki, sha, msg string, hidden []string, want map[string]string) {
	t.Helper()
	for user, w := range want {
		if got := wk.HideCommitNames(AsUser(user), sha, msg, hidden); got != w {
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
	wk := importOpWiki(t)
	alice := AsUser("alice")
	dev := accessCoverRegistry(t, wk, taskmodel.SpaceOwner("dev"))
	hiddenMsg := msgListChangedHidden.With().String()
	if _, err := wk.CreateListOp(alice, "secretplan", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	made := headSHA(t, wk)
	msg := "Make list #secretplan"
	accessCoverSays(t, wk, made, msg, []string{dev}, map[string]string{"bob": hiddenMsg, "alice": msg})

	if _, err := wk.RenameListOp(alice, "dev/secretplan", "plainname", ""); err != nil {
		t.Fatal(err)
	}
	renamed := headSHA(t, wk)
	msg = "Rename list #secretplan" // its old name alone, which no list has today
	if wk.NamesListUnseen(AsUser("bob"), msg) {
		t.Fatalf("the old name is still a list's today; the test asks nothing of the commit's registries")
	}
	accessCoverSays(t, wk, renamed, msg, []string{dev}, map[string]string{"bob": hiddenMsg, "alice": msg})
	// A name no registry of the commit had is no list of dev's: shown.
	other := "Rename list #nothere to #elsewhere"
	accessCoverSays(t, wk, renamed, other, []string{dev}, map[string]string{"bob": other, "alice": other})

	if _, err := wk.DeleteListOp(alice, "dev/plainname", "", false, "", ""); err != nil { // empty: asks nothing
		t.Fatal(err)
	}
	deleted := headSHA(t, wk)
	if deleted == renamed {
		t.Fatal("the delete made no commit")
	}
	msg = "Delete list #plainname"
	if wk.NamesListUnseen(AsUser("bob"), msg) {
		t.Fatal("the deleted list's name is still a list's today")
	}
	accessCoverSays(t, wk, deleted, msg, []string{dev}, map[string]string{"bob": hiddenMsg, "alice": msg})
}

// Without a commit (HideNames) any file of a place whose tasks the reader
// doesn't see hides a message about a list; a file of a place whose tasks
// they see hides nothing, and with a commit neither does a list name of
// that place.
func TestHistoryHidesAListNameByTheFilesWithoutACommit(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	dev := accessCoverRegistry(t, wk, taskmodel.SpaceOwner("dev"))
	main := accessCoverRegistry(t, wk, Owner(""))
	hiddenMsg := msgListChangedHidden.With().String()
	msg := "Rename list #anything to #else"
	accessCoverSays(t, wk, "", msg, []string{dev}, map[string]string{"bob": hiddenMsg, "alice": msg})
	accessCoverSays(t, wk, "", msg, []string{main}, map[string]string{"bob": msg, "alice": msg})
	mustList(t, wk, "alice", "board", false)
	made := headSHA(t, wk)
	board := "Make list #board"
	accessCoverSays(t, wk, made, board, []string{main}, map[string]string{"bob": board, "vera": board})
}

// A list moved out of dev into the main space, in the words Zonewiki writes
// for that move: bob, who reads the main space, reads them, though the
// commit wrote dev's registry too. Any other message naming it (a revert
// quoting the move) says only that a list changed. A list moved the other
// way, into dev, is hidden from bob in the same words.
func TestHistoryNamesAListMovedToWhereTheReaderSees(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	alice := AsUser("alice")
	dev := accessCoverRegistry(t, wk, taskmodel.SpaceOwner("dev"))
	hiddenMsg := msgListChangedHidden.With().String()
	if _, err := wk.CreateListOp(alice, "moving", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	_, asked := wk.SetListPlaceOp(alice, "dev/moving", "", "", "")
	if _, err := wk.SetListPlaceOp(alice, "dev/moving", "", askDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	out := headSHA(t, wk)
	msg := commitwords.ListMovedTo.Say("moving", tasksyntax.PlaceWords(Owner("")).String())
	accessCoverSays(t, wk, out, msg, []string{dev}, map[string]string{"bob": msg, "alice": msg})
	revert := `Revert "` + msg + `"`
	accessCoverSays(t, wk, out, revert, []string{dev}, map[string]string{"bob": hiddenMsg, "alice": revert})

	mustList(t, wk, "alice", "beds", false)
	_, asked = wk.SetListPlaceOp(alice, "beds", "dev", "", "")
	if _, err := wk.SetListPlaceOp(alice, "beds", "dev", askDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	in := headSHA(t, wk)
	if _, err := wk.RenameListOp(alice, "dev/beds", "plots", ""); err != nil { // no list is called beds today
		t.Fatal(err)
	}
	msg = commitwords.ListMovedTo.Say("beds", tasksyntax.PlaceWords(taskmodel.SpaceOwner("dev")).String())
	accessCoverSays(t, wk, in, msg, []string{dev}, map[string]string{"bob": hiddenMsg, "alice": msg})
}

// When spaces/ can't be listed, no made space's list names are known: a
// message that may name a list ("#") is hidden from every reader, as when
// the commit's registries can't be read, not read as naming none of a
// space's lists. The failed listing isn't kept as the answer: once
// spaces/ reads again, bob reads a message naming no list of dev's, and
// alice dev's.
func TestHistoryHidesAListNameWhenSpacesCantBeListed(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	alice, bob := AsUser("alice"), AsUser("bob")
	hiddenMsg := msgListChangedHidden.With().String()
	if _, err := wk.CreateListOp(alice, "secretplan", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	msg, other := "Make list #secretplan", "Make list #nothere"
	if got := wk.HideNames(bob, msg, nil); got != hiddenMsg {
		t.Fatalf("spaces/ listed: %q to bob, want it hidden", got)
	}
	kept := wk.SpaceLists.Load()
	spaces := filepath.Join(wk.Cfg.Data, place.SpacesDir)
	unreadable(t, spaces)
	for _, user := range []Asker{alice, bob} {
		for _, m := range []string{msg, other} {
			if got := wk.HideNames(user, m, nil); got != hiddenMsg {
				t.Errorf("spaces/ unlisted: %q to %s reads %q, want it hidden", m, user.Name, got)
			}
		}
	}
	if wk.SpaceLists.Load() != kept {
		t.Error("the failed listing was kept as the spaces' lists")
	}
	if err := os.Chmod(spaces, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := wk.HideNames(bob, msg, nil); got != hiddenMsg {
		t.Errorf("listed again: %q to bob, want it hidden", got)
	}
	for _, c := range []struct {
		user Asker
		msg  string
	}{{bob, other}, {alice, msg}} {
		if got := wk.HideNames(c.user, c.msg, nil); got != c.msg {
			t.Errorf("listed again: %q to %s reads %q", c.msg, c.user.Name, got)
		}
	}
}

// When a space's registry can't be read (unreadable, or not a registry),
// its lists' names aren't known: a message that may name one is hidden,
// and the failed reading isn't kept, so that once the file reads again (a
// chmod changes neither its time nor its size) its names are read from it.
func TestHistoryHidesAListNameWhenASpacesRegistryCantBeRead(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	alice, bob := AsUser("alice"), AsUser("bob")
	hiddenMsg := msgListChangedHidden.With().String()
	if _, err := wk.CreateListOp(alice, "secretplan", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	msg := "Make list #secretplan"
	// Unread before it is unreadable: a reading kept from before would
	// answer for it.
	kept := wk.SpaceLists.Load()
	registry := wk.TaskFiles.ListsPath(taskmodel.SpaceOwner("dev"))
	unreadable(t, registry)
	if got := wk.HideNames(bob, msg, nil); got != hiddenMsg {
		t.Errorf("registry unreadable: %q to bob, want it hidden", got)
	}
	if wk.SpaceLists.Load() != kept {
		t.Error("the failed reading was kept as the spaces' lists")
	}
	if err := os.Chmod(registry, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := wk.HideNames(bob, msg, nil); got != hiddenMsg {
		t.Errorf("readable again: %q to bob, want it hidden", got)
	}
	if got := wk.HideNames(alice, msg, nil); got != msg {
		t.Errorf("readable again: %q to alice reads %q", msg, got)
	}
	kept = wk.SpaceLists.Load()
	if err := os.WriteFile(registry, []byte("{not a registry"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := wk.HideNames(bob, msg, nil); got != hiddenMsg {
		t.Errorf("registry corrupt: %q to bob, want it hidden", got)
	}
	if wk.SpaceLists.Load() != kept {
		t.Error("the corrupt reading was kept as the spaces' lists")
	}
}

// A wiki is public only with users to tell its visitors from.
func TestPublicModeNeedsUsers(t *testing.T) {
	t.Parallel()
	wk := testWiki(t, nil)
	wk.Cfg.Public = store.PublicView
	if got := wk.PublicMode(); got != "" {
		t.Errorf("without users: %q", got)
	}
	withUsers(t, wk, "alice")
	if got := wk.PublicMode(); got != store.PublicView {
		t.Errorf("with users: %q", got)
	}
}

// accessCoverWiki: users alice (in dev), bob, and vera, a viewer in dev,
// with git; alice's main-space list board made.
func accessCoverWiki(t *testing.T) *Wiki {
	t.Helper()
	wk, _ := configWiki(t, entriesUser("alice", "groups = dev\n")+entriesUser("bob", "")+entriesUser("vera", "role = viewer\ngroups = dev\n"))
	mustList(t, wk, "alice", "board", false)
	return wk
}

// Who can't write a list manages none of it, though named its owner; its
// maker and a writer named its owner do.
func TestCanManageListNeedsWrite(t *testing.T) {
	t.Parallel()
	wk := accessCoverWiki(t)
	l, ok := wk.TaskLists(AsUser("alice"))["board"]
	if !ok {
		t.Fatalf("no list board: %v", wk.TaskLists(AsUser("alice")))
	}
	if wk.CanManageList(AsUser("vera"), l) {
		t.Error("a viewer manages a list")
	}
	l.Owners = append(l.Owners, "vera", "bob")
	if wk.CanManageList(AsUser("vera"), l) {
		t.Error("a viewer among a list's owners manages it")
	}
	if !wk.CanManageList(AsUser("bob"), l) {
		t.Error("a writer among a list's owners doesn't manage it")
	}
	if !wk.CanManageList(AsUser("alice"), l) {
		t.Error("the list's maker doesn't manage it")
	}
}

// A new list is offered only in the spaces its maker writes in: dev to
// alice, not to vera who only reads it, nor to bob who isn't in it.
func TestNewListSpacesOnlyWritable(t *testing.T) {
	t.Parallel()
	wk := accessCoverWiki(t)
	for user, want := range map[string][]string{"alice": {"dev"}, "vera": nil, "bob": nil} {
		if got := wk.NewListSpaces(AsUser(user)); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", user, got, want)
		}
	}
}

// spaces/ and spaces/~ hold places: who has one there sees into them, a
// visitor, who has none, doesn't; a space's folder only who is in it.
func TestSeesInHoldingFolder(t *testing.T) {
	t.Parallel()
	wk := accessCoverWiki(t)
	for _, c := range []struct {
		user, folder string
		want         bool
	}{
		{"alice", "spaces", true},
		{"bob", "spaces/~", true},
		{store.Visitor, "spaces", false},
		{store.Visitor, "spaces/~", false},
		{"alice", "spaces/dev", true},
		{"bob", "spaces/dev", false},
	} {
		if got := wk.SeesIn(AsUser(c.user), c.folder); got != c.want {
			t.Errorf("SeesIn(%s, %s) = %v", c.user, c.folder, got)
		}
	}
}

// A waiting upload is its uploader's alone, never a visitor's, though
// visitors' uploads are by that name.
func TestUploadedByVisitorNever(t *testing.T) {
	t.Parallel()
	if UploadedBy(AsUser(store.Visitor), store.Visitor) {
		t.Error("a visitor's upload is a visitor's")
	}
	if UploadedBy(AsUser("bob"), "alice") {
		t.Error("alice's upload is bob's")
	}
	if !UploadedBy(AsUser("alice"), "alice") {
		t.Error("alice's upload isn't hers")
	}
}

// Who only reads keeps no files of a task not made yet; who writes does.
func TestKeepsUnsavedReadOnly(t *testing.T) {
	t.Parallel()
	wk := accessCoverWiki(t)
	if wk.KeepsUnsaved(AsUser("vera")) {
		t.Error("a viewer keeps unsaved files")
	}
	if !wk.KeepsUnsaved(AsUser("alice")) {
		t.Error("a writer keeps no unsaved files")
	}
}

// The wiki's guide pulls pages from the main space's folder only: not
// from the places' folders nor Zonewiki's own (_…, .…).
func TestGuidePullRefusesOwnFolders(t *testing.T) {
	t.Parallel()
	for rel, want := range map[string]bool{
		"notes/a.md":      true,
		"a.md":            true,
		"spaces/dev/a.md": false,
		"Private/a.md":    false,
		"groups/a.md":     false,
		"_tasks/a.md":     false,
		".zone/a.md":      false,
		"notes/_assets/a": false,
		"notes/../x/a.md": false,
		"":                false,
		"/etc/passwd":     false,
	} {
		if got := inMainFolder(rel); got != want {
			t.Errorf("inMainFolder(%q) = %v", rel, got)
		}
	}
}

// Without users nothing is kept nowhere; with them private/ and groups/
// and the name spaces at the top are.
func TestKeptNowhereWithoutUsers(t *testing.T) {
	t.Parallel()
	wk := testWiki(t, nil)
	if _, _, ok := wk.KeptNowhere("private/x.md"); ok {
		t.Error("without users private/ is nowhere")
	}
	withUsers(t, wk, "alice")
	if folder, spaces, ok := wk.KeptNowhere("Private/x.md"); !ok || spaces || folder != "private" {
		t.Errorf("private/: %q %v %v", folder, spaces, ok)
	}
	if folder, spaces, ok := wk.KeptNowhere("Spaces.md"); !ok || !spaces || folder != place.SpacesDir {
		t.Errorf("spaces.md: %q %v %v", folder, spaces, ok)
	}
	if _, _, ok := wk.KeptNowhere("notes/x.md"); ok {
		t.Error("notes/ is nowhere")
	}
}

// The guide's history is the main space's; a space's is its own.
func TestGuidePastIsMainSpace(t *testing.T) {
	t.Parallel()
	if got := (Place{Kind: place.OfGuide}).SpaceOfPast(); got != place.Everyone() {
		t.Errorf("the guide's: %+v", got)
	}
	dev := SpacePlace("dev")
	if got := dev.SpaceOfPast(); got != dev {
		t.Errorf("dev's: %+v", got)
	}
}

// An address's folder outside spaces/ is no place's.
func TestAddressedPlaceOutsideSpaces(t *testing.T) {
	t.Parallel()
	wk := accessCoverWiki(t)
	if p, ok := wk.AddressedPlace("notes/dev"); ok {
		t.Errorf("notes/dev is a place: %+v", p)
	}
	if p, ok := wk.AddressedPlace(""); !ok || p != place.Everyone() {
		t.Errorf("the main space's: %+v %v", p, ok)
	}
	if p, ok := wk.AddressedPlace("spaces/dev"); !ok || p.Name != "dev" {
		t.Errorf("dev's: %+v %v", p, ok)
	}
}

// The task tools reach the main space, Private and its private spaces, and
// the spaces a user is in: dev and alice's private space shed for alice,
// neither for bob; who isn't in a narrowed main space doesn't reach it.
func TestListSpacesReached(t *testing.T) {
	t.Parallel()
	wk := accessCoverWiki(t)
	if _, err := wk.MakePrivateSpaceOp(AsUser("alice"), "shed", ""); err != nil {
		t.Fatal(err)
	}
	for user, want := range map[string][]string{
		"alice": {tasksyntax.AddressMain, tasksyntax.AddressPrivate, "private/shed", "dev"},
		"bob":   {tasksyntax.AddressMain, tasksyntax.AddressPrivate},
	} {
		if got := wk.ListSpacesReached(AsUser(user)); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", user, got, want)
		}
	}
	writeSpace(t, wk, place.MainSpaceFile, "members = alice:owns\n")
	if got := wk.ListSpacesReached(AsUser("bob")); slices.Contains(got, tasksyntax.AddressMain) {
		t.Errorf("bob, outside the main space, reaches it: %v", got)
	}
	if got := wk.ListSpacesReached(AsUser("alice")); !slices.Contains(got, tasksyntax.AddressMain) {
		t.Errorf("alice, the main space's owner, doesn't reach it: %v", got)
	}
}

// Search offers a user their own private spaces alone.
func TestPrivateWhereOnlyOwn(t *testing.T) {
	t.Parallel()
	wk := accessCoverWiki(t)
	if _, err := wk.MakePrivateSpaceOp(AsUser("alice"), "shed", "The shed"); err != nil {
		t.Fatal(err)
	}
	got := wk.PrivateWhere(AsUser("alice"))
	if len(got) != 1 || got[0].Value != "private/shed" {
		t.Errorf("alice's: %+v", got)
	}
	if got := wk.PrivateWhere(AsUser("bob")); len(got) != 0 {
		t.Errorf("bob's: %+v", got)
	}
}
