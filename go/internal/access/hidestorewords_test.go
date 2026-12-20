package access

import (
	"strings"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// hidePrivateNamesCommit: a commit made by hand in main's store under
// SpaceStores, whose message the tests below read per reader.
var hidePrivateNamesCommit = storage.VersionAt{Store: "main", ID: "0123456789abcdef0123456789abcdef01234567"}

// A hand commit in main's store whose message names dev/plan, alice's
// ~/alice/journal/plan, a task's file and a main page: each reader is shown
// a name only where its store is the wiki's and they read that place now
// (alice dev's and her own, bob and a visitor main's alone, a connection
// narrowed to dev without private pages dev's alone), each other name
// said as what it is; a task's file in main's _tasks/ is hidden from all,
// as its "tasks/…" read from after the "_" is a word of no store.
func TestHidePrivateNamesPerStoreReader(t *testing.T) {
	ac := placeSpacedAccess(t)
	msg := "Move dev/plan, ~/alice/journal/plan and main/_tasks/files/t1/scan.png to main/notes"
	devOnly := Less{NoPrivate: true, Spaces: &[]string{"dev"}}.Asker("alice")
	for _, c := range []struct {
		who  Asker
		want string
	}{
		{AsUser("alice"), "Move dev/plan, ~/alice/journal/plan and a task's file to main/notes"},
		{AsUser("bob"), "Move a group's page, a private page and a task's file to main/notes"},
		{AsUser(store.Visitor), "Move a group's page, a private page and a task's file to main/notes"},
		{devOnly, "Move dev/plan, a private page and a task's file to a private page"},
	} {
		if got := ac.HideCommitNames(c.who, hidePrivateNamesCommit, msg, nil); got != c.want {
			t.Errorf("%s: %q, want %q", c.who.Name, got, c.want)
		}
	}
}

// Under SpaceStores a word is hidden, from a reader who reads every place
// it could be in too, where its store isn't one of the wiki's (ops has
// none; a spelling found only as another store's word), or it isn't a
// clean rel; a word overlapping a hidden one is hidden with it, as one;
// a store's key alone is shown as its home is; and "%2F" and a backslash
// are read as "/", a message with nothing else of a path among them.
func TestHidePrivateNamesFailsClosedOnSpaceStores(t *testing.T) {
	ac := placeSpacedAccess(t)
	for msg, want := range map[string]string{
		"Edit ops/plan":                    "Edit a group's page",
		"Edit spaces/~alice/journal/x now": "Edit spaces/~a group's page",
		"Edit dev/../main/x":               "Edit a group's page",
		"Edit main/dev/plan":               "Edit main/dev/plan",
		"Move dev/ away":                   "Move dev/ away",
		"Edit dev%2Fplan":                  "Edit dev%2Fplan",
	} {
		if got := ac.HideCommitNames(AsUser("alice"), hidePrivateNamesCommit, msg, nil); got != want {
			t.Errorf("alice: %q: %q, want %q", msg, got, want)
		}
	}
	for msg, want := range map[string]string{
		"Edit main/dev/plan to x":  "Edit a private page to x",
		"Move dev/ away":           "Move a group's page",
		"Edit dev%2Fplan":          "Edit a group's page",
		`Edit dev\plan`:            "Edit a group's page",
		"Edit ~/alice/home/a b.md": "Edit a private page",
	} {
		if got := ac.HideCommitNames(AsUser("bob"), hidePrivateNamesCommit, msg, nil); got != want {
			t.Errorf("bob: %q: %q, want %q", msg, got, want)
		}
	}
}

// Under SpaceStores a hidden file of a made space's store is said to be
// a group's page, a private space's a private page, a task's file as
// such: hiddenAs reads the layout, and the folders of a hidden file are
// those below its store's key (FoldersWithin).
func TestHiddenAsGroupPageOnSpaceStores(t *testing.T) {
	ac := placeSpacedAccess(t)
	l := ac.Layout()
	for rel, want := range map[string]string{
		"dev/plan.md": "a group's page", "~/alice/journal/plan.md": "a private page", "main/x.md": "a private page",
		"dev/_tasks/files/t1/a.png": "a task's file", "spaces/dev/x": "a private page",
	} {
		if got := hiddenAs(l, rel); got != want {
			t.Errorf("hiddenAs(%q) = %q, want %q", rel, got, want)
		}
	}
	if got := ac.HideNames(AsUser("bob"), "Move dev/a b/plan to main/x", []string{"dev/a b/plan.md"}); got != "Move a group's page to main/x" {
		t.Errorf("bob: %q", got)
	}
	if got := FoldersWithin(l, "~/alice/journal/a/b.md"); len(got) != 1 || got[0] != "~/alice/journal/a/" {
		t.Errorf("FoldersWithin: %q", got)
	}
	if got := hiddenAs(place.StoreLayout(9), "dev/plan"); got != "a private page" {
		t.Errorf("a layout that is neither: %q", got)
	}
}

// Under OneStore the names of a message are hidden as before the layouts:
// privateNameRE's reading, a store's word ("dev/plan", "~/alice/home/x")
// no name at all.
func TestHidePrivateNamesOneStoreUnchanged(t *testing.T) {
	ac := spacesWiki(t)
	v := storage.VersionAt{ID: hidePrivateNamesCommit.ID}
	for msg, want := range map[string]string{
		"Move spaces/dev/plan and spaces/~/alice/x to notes": "Move a group's page and a private page to notes",
		"Move dev/plan and ~/alice/home/x to notes":          "Move dev/plan and ~/alice/home/x to notes",
		"Upload _tasks/files/t1/scan.png":                    "Upload _tasks/files/t1/scan.png",
	} {
		if got := ac.HideCommitNames(AsUser("bob"), v, msg, nil); got != want {
			t.Errorf("%q: %q, want %q", msg, got, want)
		}
	}
	if got := ac.HideCommitNames(AsUser("bob"), v, "Edit x", nil); got != "Edit x" {
		t.Errorf("a plain message: %q", got)
	}
	if !strings.Contains(ac.HideCommitNames(AsUser("alice"), v, "Move spaces/dev/plan", nil), "spaces/dev/plan") {
		t.Error("alice, in dev, is not shown dev's page")
	}
}

// A layout that is neither hides all of a message that may name a path.
func TestHidePrivateNamesUnknownLayoutHidesAll(t *testing.T) {
	ac := spacesWiki(t)
	ac.SplitStores(place.StoreLayout(9), nil)
	if got := ac.HideCommitNames(AsUser("alice"), hidePrivateNamesCommit, "Edit main/x", nil); got != "a private page" {
		t.Errorf("%q", got)
	}
}
