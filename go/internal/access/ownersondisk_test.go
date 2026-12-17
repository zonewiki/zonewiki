package access

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/taskmodel"
)

// ownersOnDiskOf: OwnersOnDisk of ac, sorted by their folder, failing the
// test on an error.
func ownersOnDiskOf(t *testing.T, ac *Access) []string {
	t.Helper()
	owners, err := ac.OwnersOnDisk()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, o := range owners {
		out = append(out, o.String())
	}
	slices.Sort(out)
	return out
}

// The owners whose folder holds a file, whoever's the settings say they
// are or not (none listed here): a made space's, a user's, a
// private space's in a user's folder (one level down only); nothing of an
// empty wiki.
func TestOwnersOnDiskAreEveryFolderOfAnOwner(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	if got := ownersOnDiskOf(t, ac); len(got) != 0 {
		t.Errorf("an empty wiki's: %q", got)
	}
	for _, rel := range []string{
		"spaces/garden/a.md",
		"spaces/~/alice/a.md",
		"spaces/~/alice/journal/a.md",
		"spaces/~/alice/journal/deeper/a.md",
		"spaces/~/carol/_tasks/lists.json",
		"plans.md",
	} {
		putTestFile(t, ac, rel, "x")
	}
	want := []string{
		taskmodel.SpaceOwner("garden").String(),
		taskmodel.UserOwner("alice").String(),
		taskmodel.PrivateSpaceOwner("alice", "journal").String(),
		taskmodel.UserOwner("carol").String(),
	}
	slices.Sort(want)
	if got := ownersOnDiskOf(t, ac); !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// A folder whose name tells no owner is none (spaces/~bob, a user's
// subfolder no private space may be named), and its files are no one's
// to take: the others are still found.
func TestOwnersOnDiskPassOverFoldersOfNoOwner(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	for _, rel := range []string{
		"spaces/~bob/a.md",
		"spaces/~/alice/Journal/a.md",
		"spaces/~/alice/_x/a.md",
		"spaces/~/a.md",
		"spaces/garden/a.md",
	} {
		putTestFile(t, ac, rel, "x")
	}
	got := ownersOnDiskOf(t, ac)
	want := []string{taskmodel.SpaceOwner("garden").String(), taskmodel.UserOwner("alice").String()}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// A folder that can't be listed is an error, never "none" (the step to
// format 3 would miss that owner's registry): spaces/ and spaces/~/ (the
// store's listing of spaces/ looks into each), a user's folder, and a
// private space's in it, which only the listing of the user's folder
// looks into (alice's own file tells spaces/~/ she holds one).
func TestOwnersOnDiskFailWhereAFolderCantBeListed(t *testing.T) {
	accessOnDiskOnly(t, "a folder that can't be listed (chmod) only a disk has")
	t.Parallel()
	for _, dir := range []string{"spaces", "spaces/~", "spaces/~/alice", "spaces/~/alice/journal"} {
		t.Run(dir, func(t *testing.T) {
			t.Parallel()
			ac := testAccess(t, nil)
			putTestFile(t, ac, "spaces/~/alice/a.md", "x")
			putTestFile(t, ac, "spaces/~/alice/journal/a.md", "x")
			putTestFile(t, ac, "spaces/garden/a.md", "x")
			modetest.Unreadable(t, filepath.Join(ac.Cfg.Data, dir))
			owners, err := ac.OwnersOnDisk()
			if err == nil || !strings.Contains(err.Error(), "can't be listed") || owners != nil {
				t.Errorf("OwnersOnDisk = %v, %v", owners, err)

			}
		})
	}
}
