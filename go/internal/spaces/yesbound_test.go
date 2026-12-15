package spaces

import (
	"errors"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
)

// yesBoundSpaces: the spaces shed and barn, both titled Store, alice
// alone owning, no pages; with lists, the list #todo in each.
func yesBoundSpaces(t *testing.T, lists bool) *spacesTestWiki {
	t.Helper()
	wk := spacesSpacesWiki(t)
	for _, name := range []string{"shed", "barn"} {
		spacesWriteSpace(t, wk, name, "title = Store\nmembers = alice:owns\n")
		if !lists {
			continue
		}
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			if _, err := wk.CreateListOp(ph, access.AsUser("alice"), "todo", false, false, name, ""); err != nil {
				t.Fatal(err)
			}
		})
	}
	return wk
}

// An end's yes is to its space: two spaces of one title, people and lists
// and no pages ask the same question, and the shed's yes asks again for
// the barn, then ends the shed.
func TestAnEndsYesIsToItsOwnSpace(t *testing.T) {
	t.Parallel()
	for _, lists := range []bool{false, true} {
		wk := yesBoundSpaces(t, lists)
		alice := access.AsUser("alice")
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			yes := spacesEndSpaceYes(wk, alice, "shed", "", "", "")
			var ask *shared.AskError
			if _, err := wk.EndSpaceOp(ph, alice, "barn", "", "", "", yes, false); !errors.As(err, &ask) || mustSpace(t, wk, "barn").Ended {
				t.Errorf("lists %v: the shed's yes for the barn: %v", lists, err)
			}
			if _, err := wk.EndSpaceOp(ph, alice, "shed", "", "", "", yes, false); err != nil || !mustSpace(t, wk, "shed").Ended {
				t.Errorf("lists %v: the shed's own yes: %v", lists, err)
			}
		})
	}
}

// Restore's yes is to its space: of two ended spaces of one title, people
// and lists, the shed's yes asks again for the barn and restores the shed.
func TestARestoresYesIsToItsOwnSpace(t *testing.T) {
	t.Parallel()
	wk := yesBoundSpaces(t, true)
	alice := access.AsUser("alice")
	for _, name := range []string{"shed", "barn"} {
		if _, err := spacesEndIt(t, wk, alice, name, "", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	yes := spacesRestoreSpaceYes(wk, alice, "shed")
	var ask *shared.AskError
	if err := wk.RestoreSpaceOp(alice, "barn", yes); !errors.As(err, &ask) || !mustSpace(t, wk, "barn").Ended {
		t.Errorf("the shed's yes for the barn: %v", err)
	}
	if err := wk.RestoreSpaceOp(alice, "shed", yes); err != nil || mustSpace(t, wk, "shed").Ended {
		t.Errorf("the shed's own yes: %v", err)
	}
}

// Make private again's yes is to its space: two spaces of one title, no
// pages, each with alice's private space of its name titled the same,
// ask the same question, and the shed's yes asks again for the barn.
func TestAMakePrivateAgainsYesIsToItsOwnSpace(t *testing.T) {
	t.Parallel()
	wk := yesBoundSpaces(t, false)
	spacesWriteSpace(t, wk, "~alice/shed", "title = Store\n")
	spacesWriteSpace(t, wk, "~alice/barn", "title = Store\n")
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, wk)
	yes := wk.MakePrivateYes(alice, "shed")
	var ask *shared.AskError
	if err := wk.MakePrivateOp(ph, alice, "barn", yes); !errors.As(err, &ask) || mustSpace(t, wk, "barn").Ended {
		t.Errorf("the shed's yes for the barn: %v", err)
	}
	if err := wk.MakePrivateOp(ph, alice, "shed", yes); err != nil || !mustSpace(t, wk, "shed").EndedPrivate {
		t.Errorf("the shed's own yes: %v", err)
	}
}

// A member change's yes is to its space: the same change of the same list
// in two spaces of one title asks the same question, and the shed's yes
// asks again for the barn.
func TestAMemberChangesYesIsToItsOwnSpace(t *testing.T) {
	t.Parallel()
	wk := yesBoundSpaces(t, true)
	alice, want := access.AsUser("alice"), entries(t, wk, "alice:owns, frank")
	yes := spacesSpaceMembersYes(wk, "shed", want)
	var ask *shared.AskError
	if err := wk.SpaceMembersOp(alice, "barn", want, yes); !errors.As(err, &ask) || spacesMembersOf(t, wk, "barn") != "alice:owns" {
		t.Errorf("the shed's yes for the barn: %v (%s)", err, spacesMembersOf(t, wk, "barn"))
	}
	if err := wk.SpaceMembersOp(alice, "shed", want, yes); err != nil || spacesMembersOf(t, wk, "shed") != "alice:owns, frank:writes" {
		t.Errorf("the shed's own yes: %v (%s)", err, spacesMembersOf(t, wk, "shed"))
	}
}

// spacesEndSpaceYes: the yes to the end of the space name as user asks
// for it, not in sharing mode (the Digest of EndSpaceOp's question); ""
// where the end is refused. The wiki's tests, which can't plan an end,
// take the yes from EndSpaceOp's question (endIt).
func spacesEndSpaceYes(wk *spacesTestWiki, user access.Asker, name, pages, to, folderText string) string {
	end, err := wk.planSpaceEnd(user, name, pages, to, folderText)
	if err != nil {
		return ""
	}
	return wk.endAsked(end, to).Digest()
}

// spacesRestoreSpaceYes: the yes to restoring the space name as user asks
// it, as its file has it now; "" where it is refused. The wiki's tests take
// it from RestoreSpaceOp's question (restoreIt).
func spacesRestoreSpaceYes(wk *spacesTestWiki, user access.Asker, name string) string {
	ask, err := wk.restoreAsk(user, people.ReadSpace(wk.StatePath(people.SpaceFilesDir, name), name))
	if err != nil {
		return ""
	}
	return ask.Digest()
}

// spacesSpaceMembersYes: the yes to setting the space name's member list
// to entries, asked from the list its file has now; "" where it asks
// nothing.
func spacesSpaceMembersYes(wk *spacesTestWiki, name string, entries []people.SpaceEntry) string {
	if asked := wk.membersAsked(people.ReadSpace(wk.StatePath(people.SpaceFilesDir, name), name), entries); asked != nil {
		return asked.Digest()
	}
	return ""
}
