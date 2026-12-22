package wiki

// Who may move a page to another space, and what the move asks first
// (docs/spec/users.md, Who may move a page to another space): whoever
// writes in the space the page leaves and in the one it enters, asked
// first whenever the two differ; no further rule for a move to fewer
// people, an admin's too.

import (
	"errors"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
)

// moveWiki: alice in dev and ops, carol in dev, bob in ops and far, erin
// in none, dana an admin in none, vera a viewer in dev; the spaces dev
// (@dev), ops (@ops: overlapping dev), far (@far: disjoint from dev),
// owned (alice:owns, no one else), written (alice:writes, carol:owns),
// twin (@dev again, titled "Twin team"); nobody/ has no file. A page
// x in each, and one in alice's personal space and in the main space.
func moveWiki(t *testing.T) *Wiki {
	t.Helper()
	wk := testWiki(t, nil)
	withGroups(t, wk, nil, "alice:dev,ops", "carol:dev", "bob:ops,far", "erin", "dana", "vera:dev")
	wk.Store.Settings().Users["dana"].Role = people.RoleAdmin
	wk.Store.Settings().Users["vera"].Role = people.RoleViewer
	writeSpace(t, wk, "owned", "members = alice:owns\n")
	writeSpace(t, wk, "written", "members = alice:writes, carol:owns\n")
	writeSpace(t, wk, "twin", "title = Twin team\nmembers = @dev:owns\n")
	for _, f := range []string{"main/", "~/alice/home/", "dev/", "ops/", "far/", "owned/",
		"written/", "twin/", "nobody/"} {
		writeTestPage(t, wk, f+"x.md")
	}
	return wk
}

// yesTo: the door's yes to what moving the page slug to newSlug asks of
// user now (AskError.Digest; "" where it asks none).
func yesTo(wk *Wiki, user access.Asker, slug, newSlug string) string {
	_, _, err := wk.Pages.CheckRename(user, slug, newSlug, "")
	return digestOf(err)
}

// folderYes: the same of moving folder to newFolder.
func folderYes(wk *Wiki, user access.Asker, folder, newFolder string) string {
	_, err := wk.Pages.CheckFolderMove(user, folder, newFolder, "")
	return digestOf(err)
}

func digestOf(err error) string {
	var ask *shared.AskError
	if errors.As(err, &ask) {
		return ask.Digest()
	}
	return ""
}

// Move to space…'s yes, put with its dialog, is the one the move takes; a
// space alice only reads (seen) is no target.
func TestShareTargetsYesIsTheMovesYes(t *testing.T) {
	t.Parallel()
	wk := moveWiki(t)
	writeSpace(t, wk, "seen", "members = alice:reads, carol:owns\n")
	writeTestPage(t, wk, "seen/x.md")
	writeTestPage(t, wk, layouttest.Space("dev", "y.md"))
	storetest.GitOn(t, wk.Store, "dev", "ops", "far", "owned", "written", "twin", "seen", "~/alice/home") // a move across stores needs their history
	alice := access.AsUser("alice")
	if !wk.Access.CanSee(alice, "seen/x") {
		t.Fatal("alice doesn't read the space seen")
	}
	targets := wk.Spaces.ShareTargets(alice, layouttest.Space("dev", "y"))
	var slugs []string
	for _, st := range targets {
		slugs = append(slugs, st.Slug)
	}
	slices.Sort(slugs)
	if want := []string{"main/y", "ops/y", "owned/y", "twin/y", "written/y", "~/alice/home/y"}; !slices.Equal(slugs, want) {
		t.Fatalf("dev/y's Move to space… targets %q, want %q", slugs, want)
	}
	for _, st := range targets {
		if st.Confirm != st.Slug+"#"+yesTo(wk, alice, layouttest.Space("dev", "y"), st.Slug) {
			t.Errorf("%s: Move to space…'s yes %q, not the move's", st.Slug, st.Confirm)
		}
	}
}
