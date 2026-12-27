package access

// Who reads the past: a PastSeer asked anew once the settings change, and
// a list's name in a commit's message hidden by the registries the commit
// had (tests moved from the wiki's changes_test.go).

import (
	"context"
	"os/exec"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// movedGitAccess, a copy of the wiki tests' importOpWiki: users alice (in
// dev), bob and vera (a viewer), a home page, and git.
func movedGitAccess(t *testing.T) *Access {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	ac, _ := configAccess(t, storetest.EntriesUser("alice", "groups = dev\n")+storetest.EntriesUser("bob", "")+storetest.EntriesUser("vera", "role = viewer\n"))
	putTestFile(t, ac, "main/index.md", "# Home\n\nWelcome.\n")
	storetest.GitOn(t, ac.Store)
	return ac
}

// movedHeadSHA: the commit HEAD names in the repository of the store key
// (in another store than git's, the wiki's one history's head).
func movedHeadSHA(t *testing.T, ac *Access, key string) string {
	t.Helper()
	if storetest.KeptWhole() {
		h, err := ac.HistoryIn("")
		if err != nil {
			t.Fatal("no history of the wiki's store:", err)
		}
		v, err := h.Head(context.Background())
		if err != nil || v == "" {
			t.Fatal("no head in the wiki's store:", err)
		}
		return string(v)
	}
	return storetest.HeadSHA(t, ac.Store, key)
}

// What a PastSeer asked once is asked anew once other settings are in
// effect: a request running across a change sees it come in, and a reader
// taken out of a space mustn't go on being told its files from what was
// asked of the settings before, any more than when each file is asked
// alone.
func TestAPastSeerAsksAnewOnceTheSettingsChange(t *testing.T) {
	t.Parallel()
	ac, _ := configAccess(t, "[user alice]\npassword = "+people.HashPassword("a")+"\ngroups = dev\n[user bob]\npassword = "+people.HashPassword("b")+"\n")
	past := ac.PastSeer(AsUser("alice"))
	if !past.At("dev/plan.md") {
		t.Fatal("alice, in dev, doesn't see dev/plan.md")
	}
	if err := ac.SetSpaceMembers("", "dev", []people.SpaceEntry{{Who: "bob", Role: people.SpaceOwns}}); err != nil {
		t.Fatal(err)
	}
	if ac.CanSeeInHistory(AsUser("alice"), "dev/plan.md") {
		t.Fatal("alice still in dev once its list names bob alone")
	}
	if past.At("dev/plan.md") {
		t.Error("the PastSeer still tells alice dev/plan.md, from the settings before")
	}
}

// HistoryPlaceOf differs from PlaceOf only in how it reads spaces/, so the
// doors that read the past ask the rule of the doors to what is on disk
// everywhere else; without users it is everyone's, as PlaceOf. A task's
// file in the main space's folder is the exception: every version there is
// the main space's past (seesTaskFilesPast).
func TestTheHistorysPlaceIsTheLiveOne(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	withGroups(t, ac, nil, "alice:dev", "bob")
	for _, rel := range []string{"main/index", "main/notes/x.md", "~/alice/home/x", "~/bob/home/x", "dev/x", "x_y/z", "~/ghost/home/x",
		"main/spaces", "~/Alice/Home/x", "main/_tasks/tasks.json", ".zone/config", "main/privately/alice/x", "main/groupsx/dev/x"} {
		if ac.HistoryPlaceOf(rel) != ac.PlaceOf(rel) {
			t.Errorf("%s: the history's place isn't PlaceOf's", rel)
		}
		for _, name := range []string{"alice", "bob", store.Visitor} {
			if ac.CanSeeInHistory(AsUser(name), rel) != ac.CanSeePath(AsUser(name), rel) {
				t.Errorf("%s, %s: the history's rule isn't CanSeePath's", name, rel)
			}
		}
	}
	plain := testAccess(t, nil)
	for _, rel := range []string{"main/private/alice/x", "main/groups/dev/x", "main/private"} {
		if !plain.HistoryPlaceOf(rel).Shared() || !plain.CanSeeInHistory(Asker{}, rel+".md") {
			t.Errorf("without users %s isn't everyone's", rel)
		}
	}
}

// A version under private/<user>/ or groups/<group>/, where a user's and a
// space's pages were kept before spaces/, is no longer that user's or that
// space's past: it is read as the same path is on disk (PlaceOf), in any
// case, so alice reads her old private pages' past and dev's only as a
// member of the main space does.
func TestThePastInTheOldFoldersIsNoUsersNorSpaces(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	withGroups(t, ac, nil, "alice:dev", "bob")
	for rel, was := range map[string]place.Place{
		"main/private/alice/x.md": {Kind: place.OfUser, Name: "alice"}, "main/Private/Alice/x.md": {Kind: place.OfUser, Name: "alice"},
		"main/private/bob/../alice/x.md": {Kind: place.OfUser, Name: "alice"},
		"main/groups/dev/x.md":           {Kind: place.OfSpace, Name: "dev"}, "main/Groups/DEV/x.md": {Kind: place.OfSpace, Name: "dev"},
		"main/groups/dev/_tasks/files/abc/a.png": {Kind: place.OfSpace, Name: "dev"},
	} {
		if got := ac.HistoryPlaceOf(rel); got == was || got != ac.PlaceOf(rel) {
			t.Errorf("HistoryPlaceOf(%q) = %+v, want PlaceOf's %+v, not the old place's", rel, got, ac.PlaceOf(rel))
		}
		for _, name := range []string{"alice", "bob", store.Visitor} {
			if ac.CanSeeInHistory(AsUser(name), rel) != ac.CanSeePath(AsUser(name), rel) {
				t.Errorf("%s, %s: the history's rule isn't CanSeePath's", name, rel)
			}
		}
	}
}

// What the history holds in a space's folder is that space's only as the
// folder is spelled: in another case or a look-alike (a Kelvin sign, ſ)
// it is no one's, so a new group of the name reads none of an old
// folder's past; likewise a user's folder.
func TestTheHistoryInSpacesFoldsAsTheNameCheck(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	withGroups(t, ac, nil, "alice", "bob:kit", "kim")
	for _, rel := range []string{"Kit/x.md", "KIT/x.md", "\u212ait/y.md", "spaces/kit/x.md", "~/Bob/home/z.md", "~/\u212aim/home/z.md", "~/bob/Home/z.md"} {
		for _, who := range []string{"alice", "bob", "kim"} {
			if ac.CanSeeInHistory(AsUser(who), rel) {
				t.Errorf("%s reads the history at %s", who, rel)
			}
		}
	}
	for rel, who := range map[string]string{"kit/w.md": "bob", "~/bob/home/w.md": "bob", "~/kim/home/w.md": "kim"} {
		if !ac.CanSeeInHistory(AsUser(who), rel) || ac.CanSeeInHistory(AsUser("alice"), rel) {
			t.Errorf("the history at %s isn't %s's alone", rel, who)
		}
	}
}
