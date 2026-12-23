package reformat

// The old layout's own reading of its paths (oldlayout.go): whose each file
// of a format 3 wiki is, by which the format lays it out.

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
)

// Each rel of a wiki in the old layout is whose it was there: cleaned,
// spaces/ and the folders' names in it folded in any case (EqualFold), a
// private space's by its file, what no space or user has no one's; the
// wiki's guide the main space's. Nil settings: no one's, all of it.
func TestOldPlaceOf(t *testing.T) {
	t.Parallel()
	s := reformatPlanWiki(t) // alice and bob, dev, ~alice/journal
	everyone, noOne := place.Everyone(), place.Place{Kind: place.OfNoOne}
	space := func(name string) place.Place { return place.Place{Kind: place.OfSpace, Name: name} }
	alice, bob := place.Place{Kind: place.OfUser, Name: "alice"}, place.Place{Kind: place.OfUser, Name: "bob"}
	journal := place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	table := map[string]place.Place{
		"x": everyone, "notes/a": everyone, "wiki-guide": everyone, "AGENTS.md": everyone, "CLAUDE.md": everyone,
		"private/alice/x": everyone, "groups/dev/x": everyone, "_tasks/open.json": everyone, "_assets/a.png": everyone,
		"main/x": everyone, "dev/x": everyone, "~/alice/x": everyone, "spaces.txt": everyone, "spacesx/dev/x": everyone,
		"spaces": noOne, "Spaces": noOne, "spaces.md": noOne, "Spaces.md": noOne, "spaces/": noOne,
		"spaces/x": noOne, "spaces/x.md": noOne, "spaces/dev": noOne, "spaces/main/x": noOne, "spaces/x_y/z": noOne,
		"spaces/dev/../x": noOne, "spaces/_assets/x": noOne, "spaces/~x/y": noOne, "spaces/lİft/x": noOne,
		"Spaces/dev/x": space("dev"), "spaces/Dev/x": space("dev"), "ſpaces/dev/x": space("dev"), "./spaces//dev/x": space("dev"),
		"spaces/ops/x": space("ops"), "spaces/dev/a/b": space("dev"), "notes/../spaces/dev/x": space("dev"),
		"spaces/dev/../../x": everyone,
		"spaces/~/alice/x":   alice, "spaces/~/Alice/x": alice, "spaces/~/alice/ſcrap/x": alice, "Spaces/~/ALICE/x": alice,
		"spaces/~/alice/journal/x": journal, "spaces/~/alice/Journal/x": journal, "spaces/~/bob/../alice/journal/x": journal,
		"spaces/~/alice/journal/a/b": journal, "spaces/~/alice/diary/x": alice,
		"spaces/~/bob/journal/x": bob, "spaces/~/ghost/x": noOne, "spaces/~/ghost/journal/x": noOne,
		"spaces/~": noOne, "spaces/~/alice": noOne, "spaces/~//x": noOne, "spaces/~alice/x": noOne,
	}
	for _, rel := range slices.Sorted(maps.Keys(table)) {
		if got := oldPlaceOf(s, rel); got != table[rel] {
			t.Errorf("%s: %+v, want %+v", rel, got, table[rel])
		}
		if got := oldPlaceOf(nil, rel); got != noOne {
			t.Errorf("%s with no settings: %+v, want no one's", rel, got)
		}
	}
}

// A closed private space's pages are that space's, laid out as its own, never
// its user's home's, where they would be read. One whose file can't be read is
// no space to this reading, as it was to a running wiki, so its pages would be
// the home's: no plan is made then.
func TestOldPlaceOfAClosedOrUnreadablePrivateSpace(t *testing.T) {
	t.Parallel()
	const page = "spaces/~/alice/journal/day.md"
	alice := place.Place{Kind: place.OfUser, Name: "alice"}
	journal := place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	closed := reformatPlanSettings(t, []string{"alice"}, map[string]string{"~alice/journal": "title = J\nended = yes\n"})
	if got := oldPlaceOf(closed, page); got != journal {
		t.Errorf("a closed space's page is of %+v, want %+v", got, journal)
	}
	pl := reformatPlanOf(t, closed, []string{page}, nil)
	reformatPlanWants(t, pl, map[string]string{page: "~/alice/journal/day.md"})
	unread := reformatPlanSettings(t, []string{"alice"}, map[string]string{"~alice/journal": "nonsense = 1\n"})
	if got := oldPlaceOf(unread, page); got != alice {
		t.Errorf("the page of a space that can't be read is of %+v, want %+v", got, alice)
	}
	if _, err := NewPlan(unread, []string{page}, nil); err == nil || !strings.Contains(err.Error(), "space: .zone/spaces/~alice/journal can't be read") {
		t.Errorf("a plan with a space that can't be read: %v", err)
	}
}

// A task folder is whose it was to the old task store: the top's the
// shared owner's, a made space's its space's, a user's and their private
// space's theirs, each as spelled; a folder no owner has, no one's.
func TestOldTaskFolderOwner(t *testing.T) {
	t.Parallel()
	for folder, want := range map[string]taskmodel.Owner{
		"":                       taskmodel.SharedOwner(),
		"spaces/dev":             taskmodel.SpaceOwner("dev"),
		"spaces/~/alice":         taskmodel.UserOwner("alice"),
		"spaces/~/alice/journal": taskmodel.PrivateSpaceOwner("alice", "journal"),
	} {
		if got, ok := oldTaskFolderOwner(folder); !ok || got != want {
			t.Errorf("%q: %v %v, want %v", folder, got, ok, want)
		}
	}
	for _, folder := range []string{"spaces/~", "spaces/~/", "spaces", "spaces/", "notes/x", "main", "dev", "~/alice/home", "Spaces/dev",
		"spaces/dev/x", "spaces/~alice", "spaces/~/_x", "spaces/~/alice/", "spaces/~/Alice/journal", "spaces/~/alice/index", "spaces/~/alice/journal/x"} {
		if got, ok := oldTaskFolderOwner(folder); ok || got != (taskmodel.Owner{}) {
			t.Errorf("%q: %v, want no owner", folder, got)
		}
	}
}

// The folders a space's place and an upload's address name.
func TestOldFolders(t *testing.T) {
	t.Parallel()
	for p, want := range map[place.Place]string{
		place.Everyone():                                      "",
		{Kind: place.OfNoOne}:                                 "",
		{Kind: place.OfGuide}:                                 "",
		place.PlaceOfTask("t"):                                "",
		{Kind: place.OfSpace, Name: "dev"}:                    "spaces/dev",
		{Kind: place.OfUser, Name: "alice"}:                   "spaces/~/alice",
		{Kind: place.OfUser, Name: "alice", Space: "journal"}: "spaces/~/alice/journal",
	} {
		if got := oldFolder(p); got != want {
			t.Errorf("%+v: %q, want %q", p, got, want)
		}
	}
	for name, want := range map[string]string{"dev": "spaces/dev", "~alice": "spaces/~/alice", "~alice/journal": "spaces/~/alice/journal"} {
		if got := oldAddressedFolder(name); got != want {
			t.Errorf("the address %q: %q, want %q", name, got, want)
		}
	}
}

// An imported older wiki's repository is told of its uploads' folders in
// the words, and the order, a server wrote them in.
func TestOldUploadGlobs(t *testing.T) {
	t.Parallel()
	want := []string{"_assets", "spaces/*/_assets", "_tasks/files/*/_assets", "spaces/*/_tasks/files/*/_assets",
		"spaces/~/*/_assets", "spaces/~/*/_tasks/files/*/_assets", "spaces/~/*/*/_assets", "spaces/~/*/*/_tasks/files/*/_assets"}
	if got := OldUploadGlobs(); !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

// A "~" is only the users' folder's name, spaces/~/<user>.
func TestOldUserMarkPlaced(t *testing.T) {
	t.Parallel()
	for rel, want := range map[string]bool{
		"": true, "notes/a": true, "spaces/dev": true, "spaces/~": true, "Spaces/~/alice": true, "spaces/~/alice/journal/x": true,
		"~": false, "~/alice/home": false, "notes/~x": false, "notes/~/alice": false, "spaces/~alice": false,
		"spaces/~/": false, "spaces/~/_x": false, "spaces/~/.x": false, "spaces/~/alice/~": false, "spaces/dev/~": false,
	} {
		if got := OldUserMarkPlaced(rel); got != want {
			t.Errorf("%q: %v, want %v", rel, got, want)
		}
	}
}
