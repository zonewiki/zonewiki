package access

// Who reads the name of a task list in a commit's message (HideCommitNames,
// listChangeHidden: told by the registries as the commit had them), and
// the small decisions of who may do or see what beside it: the public
// mode, managing a list, the spaces offered for a new one, the folders
// that hold places, uploads, unsaved files, the guide's folders, the
// spaces the task tools reach and the private spaces search offers.

import (
	"slices"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// A wiki is public only with users to tell its visitors from.
func TestPublicModeNeedsUsers(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	ac.Cfg.Public = store.PublicView
	if got := ac.PublicMode(); got != "" {
		t.Errorf("without users: %q", got)
	}
	withUsers(t, ac, "alice")
	if got := ac.PublicMode(); got != store.PublicView {
		t.Errorf("with users: %q", got)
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

// The wiki's guide pulls pages from the main space's store only (private/
// and groups/ in it among it): not from the other stores, nor Zonewiki's
// own folders (_…, .…), nor a rel spelled otherwise than main's.
func TestGuidePullRefusesOwnFolders(t *testing.T) {
	t.Parallel()
	for rel, want := range map[string]bool{
		"main/notes/a.md":      true,
		"main/a.md":            true,
		"dev/a.md":             false,
		"~/alice/home/a.md":    false,
		"main/Private/a.md":    true, // where 0.7 kept a user's pages: the main space's folder now
		"main/groups/a.md":     true,
		"main/_tasks/a.md":     false,
		"main/.zone/a.md":      false,
		"main/notes/_assets/a": false,
		"main/notes/../x/a.md": false,
		"Main/a.md":            false,
		"a.md":                 false,
		"":                     false,
		"/etc/passwd":          false,
	} {
		if got := guidePullable(place.SpaceStores, rel); got != want {
			t.Errorf("guidePullable(%q) = %v", rel, got)
		}
	}
}

// The name spaces at the top is kept nowhere, with users or not yet,
// and private/ and groups/ are main-space folders as notes/ is.
func TestKeptNowhereWithoutUsers(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	if !ac.KeptNowhere("Spaces.md") {
		t.Error("not named yet, spaces.md is somewhere")
	}
	withUsers(t, ac, "alice")
	if !ac.KeptNowhere("Spaces.md") || !ac.KeptNowhere("spaces") {
		t.Error("spaces.md is somewhere")
	}
	for _, rel := range []string{"notes/x.md", "Private/x.md", "private.md", "groups/dev/x.md", "~/alice/home/x.md"} {
		if ac.KeptNowhere(rel) {
			t.Errorf("%s is nowhere", rel)
		}
	}
}

// accessCoverAccess, a copy of the wiki tests' accessCoverWiki without its
// list board, which these tests don't ask: users alice (in dev), bob, and
// vera, a viewer in dev.
func accessCoverAccess(t *testing.T) *Access {
	t.Helper()
	ac, _ := configAccess(t, entriesUser("alice", "groups = dev\n")+entriesUser("bob", "")+entriesUser("vera", "role = viewer\ngroups = dev\n"))
	return ac
}

// A new list is offered only in the spaces its maker writes in: dev to
// alice, not to vera who only reads it, nor to bob who isn't in it.
func TestNewListSpacesOnlyWritable(t *testing.T) {
	t.Parallel()
	ac := accessCoverAccess(t)
	for user, want := range map[string][]string{"alice": {"dev"}, "vera": nil, "bob": nil} {
		if got := ac.NewListSpaces(AsUser(user)); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", user, got, want)
		}
	}
}

// spaces/ and spaces/~ hold places: who has one there sees into them, a
// visitor, who has none, doesn't; a space's folder only who is in it.
func TestSeesInHoldingFolder(t *testing.T) {
	t.Parallel()
	ac := accessCoverAccess(t)
	for _, c := range []struct {
		user, folder string
		want         bool
	}{
		{"alice", "spaces", true},
		{"bob", "spaces/~", true},
		{store.Visitor, "spaces", false},
		{store.Visitor, "spaces/~", false},
		{"alice", "dev", true},
		{"bob", "dev", false},
	} {
		if got := ac.SeesIn(AsUser(c.user), c.folder); got != c.want {
			t.Errorf("SeesIn(%s, %s) = %v", c.user, c.folder, got)
		}
	}
}

// Who only reads keeps no files of a task not made yet; who writes does.
func TestKeepsUnsavedReadOnly(t *testing.T) {
	t.Parallel()
	ac := accessCoverAccess(t)
	if ac.KeepsUnsaved(AsUser("vera")) {
		t.Error("a viewer keeps unsaved files")
	}
	if !ac.KeepsUnsaved(AsUser("alice")) {
		t.Error("a writer keeps no unsaved files")
	}
}

// An address's folder outside spaces/ is no place's.
func TestAddressedPlaceOutsideSpaces(t *testing.T) {
	t.Parallel()
	ac := accessCoverAccess(t)
	if p, ok := ac.AddressedPlace("notes/dev"); ok {
		t.Errorf("notes/dev is a place: %+v", p)
	}
	if p, ok := ac.AddressedPlace(""); !ok || p != place.Everyone() {
		t.Errorf("the main space's: %+v %v", p, ok)
	}
	if p, ok := ac.AddressedPlace("dev"); !ok || p.Name != "dev" {
		t.Errorf("dev's: %+v %v", p, ok)
	}
}
