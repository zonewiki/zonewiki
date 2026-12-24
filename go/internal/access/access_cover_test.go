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
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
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

// PublicModeIn answers of the settings it is given, whichever are in
// effect: the doors let a visitor in by the set they carry on with.
func TestPublicModeInAsksTheSetGiven(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	ac.Cfg.Public = store.PublicView
	if got := ac.PublicModeIn(&people.Settings{Users: map[string]*people.User{"alice": {Name: "alice"}}}); got != store.PublicView {
		t.Errorf("a set with users, none in effect: %q", got)
	}
	withUsers(t, ac, "alice")
	if got := ac.PublicModeIn(&people.Settings{}); got != "" {
		t.Errorf("a set without users, some in effect: %q", got)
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
		"main/_x/y.md":         false,
		"spaces/dev/x.md":      false,
		"SPACES/x.md":          false,
		"a.md":                 false,
		"":                     false,
		"/etc/passwd":          false,
	} {
		if got := guidePullable(rel); got != want {
			t.Errorf("guidePullable(%q) = %v", rel, got)
		}
	}
}

// What lies in no store's folder by its name (the top, the old spaces/)
// is kept nowhere, with users or not yet; private/ and groups/ are
// main-space folders as notes/ is, and a user's folder is somewhere,
// whether there is the user or not.
func TestKeptNowhereWithoutUsers(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	check := func(when string) {
		t.Helper()
		for rel, want := range map[string]bool{"Spaces.md": true, "spaces": true, "notes": true, "index.md": true,
			"main/notes/x.md": false, "main/Private/x.md": false, "main/private.md": false, "main/groups/dev/x.md": false, "~/alice/home/x.md": false} {
			if got := ac.KeptNowhere(rel); got != want {
				t.Errorf("%s: KeptNowhere(%q) = %v, want %v", when, rel, got, want)
			}
		}
	}
	check("not named yet")
	withUsers(t, ac, "alice")
	check("with users")
}

// accessCoverAccess, a copy of the wiki tests' accessCoverWiki without its
// list board, which these tests don't ask: users alice (in dev), bob, and
// vera, a viewer in dev.
func accessCoverAccess(t *testing.T) *Access {
	t.Helper()
	ac, _ := configAccess(t, storetest.EntriesUser("alice", "groups = dev\n")+storetest.EntriesUser("bob", "")+storetest.EntriesUser("vera", "role = viewer\ngroups = dev\n"))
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

// The top, ~ and a user's folder there hold places: who has one there
// sees into them, a visitor, who has none, doesn't; a space's folder only
// who is in it, and the old spaces/ no one.
func TestSeesInHoldingFolder(t *testing.T) {
	t.Parallel()
	ac := accessCoverAccess(t)
	for _, c := range []struct {
		user, folder string
		want         bool
	}{
		{"alice", "~", true},
		{"bob", "~/bob", true},
		{store.Visitor, "~", false},
		{store.Visitor, "~/alice", false},
		{"alice", "spaces", false},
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
