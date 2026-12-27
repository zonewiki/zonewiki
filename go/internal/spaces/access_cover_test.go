package spaces

// Who reads the name of a task list in a commit's message (HideCommitNames,
// listChangeHidden: told by the registries as the commit had them), and
// the small decisions of who may do or see what beside it: the public
// mode, managing a list, the spaces offered for a new one, the folders
// that hold places, uploads, unsaved files, the guide's folders, the
// spaces the task tools reach and the private spaces search offers.

import (
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/tasksyntax"
)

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
