package spaces

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// mainAddWiki: spacesOpsWiki with two pages in main/, which nobody is in.
func mainAddWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := spacesOpsWiki(t)
	spacesWriteSpace(t, wk, place.MainSpaceFile, "members = \n")
	spacesWritePages(t, wk, "main/index", "main/plans/old")
	return wk
}

// mainAdd: user's form with the entries, opened while nobody was in the
// main space, sent with the yes confirmed: the question it is asked ("" for
// none), its yes, and the refusal.
func mainAdd(t *testing.T, wk *spacesTestWiki, user access.Asker, text, confirmed string) (asked, yes string, err error) {
	t.Helper()
	err = wk.SpaceMembersOp(user, place.MainSpaceFile, "", entries(t, wk, text), confirmed)
	if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
		return ask.Text(), ask.Digest(), nil
	}
	return "", "", err
}

// Adding the main space asks with whom it opens to and how many pages,
// and on a public wiki that its visitors see them too, where everyone is
// in it; the yes opens it to them, a viewer too, and to no one else. (A visitor
// of a wiki that isn't public gets no further than the sign-in page.)
func TestAddingTheMainSpaceAsksWithItsPages(t *testing.T) {
	t.Parallel()
	const public = " This wiki is public: anyone sees its pages without signing in."
	for what, c := range map[string]struct {
		list, public, asks string
		all                bool
	}{
		"everyone":            {"everyone:writes, admins:owns", "", "alice, bob, dana, frank, vera will see Wiki: its 2 pages, lists and history, also what was written before. Click", true},
		"its adder":           {"dana:owns", "", "dana will see Wiki: its 2 pages, lists and history, also what was written before. Click", false},
		"everyone, in public": {"everyone:writes, admins:owns", store.PublicView, "also what was written before." + public + " Click", true},
		"everyone, who edit in public": {"everyone:writes, admins:owns", store.PublicEdit,
			"also what was written before. This wiki is public: anyone sees and changes its pages without signing in. Click", true},
		"everyone reading, who edit in public": {"everyone:reads, admins:owns", store.PublicEdit, "also what was written before." + public + " Click", true},
		"its adder, in public":                 {"dana:owns", store.PublicView, "also what was written before. Click", false},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			wk := mainAddWiki(t)
			wk.Cfg.Public = c.public
			dana := access.AsUser("dana")
			asked, yes, err := mainAdd(t, wk, dana, c.list, "")
			if err != nil || !strings.Contains(asked, c.asks) {
				t.Fatalf("asked %q, %v; want %q", asked, err, c.asks)
			}
			if got := spacesMembersOf(t, wk, place.MainSpaceFile); got != "" || !wk.MainToAdd(dana) {
				t.Fatalf("written before the yes: %q", got)
			}
			if asked, _, err := mainAdd(t, wk, dana, c.list, yes); asked != "" || err != nil {
				t.Fatalf("the yes: asked %q, %v", asked, err)
			}
			if got := spacesMembersOf(t, wk, place.MainSpaceFile); got != c.list || wk.MainToAdd(dana) {
				t.Errorf("after the yes: %q, offered still: %v", got, wk.MainToAdd(dana))
			}
			for who, want := range map[string]bool{"dana": true, "vera": c.all, "bob": c.all, store.Visitor: c.all} {
				if got := wk.CanSee(access.AsUser(who), "main/plans/old"); got != want {
					t.Errorf("%s sees its pages: %v", who, got)
				}
			}
			if got := wk.Writes(place.Everyone(), access.AsUser(store.Visitor)); c.public == store.PublicEdit && got != strings.Contains(asked, "sees and changes") {
				t.Errorf("a visitor changes its pages: %v, and the question says %q", got, asked)
			}
		})
	}
}

// Pages that can't be counted, all of them or those of a folder, are said
// to be so, never as 0 or as fewer, and the yes to that question is none to
// one that counts them. What can't be read in another space is no matter.
func TestAddingTheMainSpaceNeverCountsAFailedLookAsNone(t *testing.T) {
	for _, shut := range []string{"main", "main/plans"} {
		wk := mainAddWiki(t)
		pagesApartShut(t, wk, shut)
		dana := access.AsUser("dana")
		asked, yes, err := mainAdd(t, wk, dana, "dana:owns", "")
		if err != nil || !strings.Contains(asked, "its pages, lists and history") || !strings.Contains(asked, "How many pages it has can't be told just now.") {
			t.Errorf("%s shut: asked %q, %v", shut, asked, err)
		}
		mustDo(t, os.Chmod(filepath.Join(wk.Cfg.Data, shut), 0o755))
		if asked, _, err := mainAdd(t, wk, dana, "dana:owns", yes); err != nil || !strings.Contains(asked, "its 2 pages") {
			t.Errorf("%s counted since: asked %q, %v", shut, asked, err)
		}
	}
	wk := mainAddWiki(t)
	spacesWritePages(t, wk, "garden/deep/a")
	pagesApartShut(t, wk, "garden/deep")
	if asked, _, err := mainAdd(t, wk, access.AsUser("dana"), "dana:owns", ""); err != nil || !strings.Contains(asked, "its 2 pages") {
		t.Errorf("garden/deep shut: asked %q, %v", asked, err)
	}
}

// Only an admin is offered the main space and adds it, through a connection
// only one that reaches it and writes: to anyone else there is none.
func TestOnlyAnAdminAddsTheMainSpace(t *testing.T) {
	t.Parallel()
	wk := mainAddWiki(t)
	dana := access.AsUser("dana")
	_, yes, err := mainAdd(t, wk, dana, "everyone:writes, admins:owns", "")
	if err != nil || yes == "" || !wk.MainToAdd(dana) {
		t.Fatalf("dana isn't asked: %v", err)
	}
	for who, c := range map[string]struct {
		user    access.Asker
		offered bool
		want    refusal.Refusal
	}{
		"a user":                           {access.AsUser("bob"), false, refusal.RefusedNotFound},
		"a viewer":                         {access.AsUser("vera"), false, refusal.RefusedNotFound},
		"a visitor":                        {access.AsUser(store.Visitor), false, refusal.RefusedNotFound},
		"a disabled user":                  {access.AsUser("carol"), false, refusal.RefusedNotFound},
		"an admin's without it":            {dana.WithSpaces([]string{"garden"}), false, refusal.RefusedNotFound},
		"an admin's without any space":     {dana.WithSpaces(nil), false, refusal.RefusedNotFound},
		"an admin's that only reads":       {spacesReadOnly("dana"), true, refusal.RefusedReadOnly},
		"a user's connection, whole":       {access.AsUser("bob").WithSpaces([]string{"main"}), false, refusal.RefusedNotFound},
		"an admin's without, only reading": {spacesReadOnly("dana").WithSpaces([]string{"garden"}), false, refusal.RefusedNotFound},
	} {
		if got := wk.MainToAdd(c.user); got != c.offered {
			t.Errorf("%s is offered it: %v", who, got)
		}
		for _, confirmed := range []string{"", yes} {
			if asked, _, err := mainAdd(t, wk, c.user, "everyone:writes, admins:owns", confirmed); asked != "" || !spacesRefusedWith(err, c.want) {
				t.Errorf("%s: asked %q, %v", who, asked, err)
			}
		}
	}
	if got := spacesMembersOf(t, wk, place.MainSpaceFile); got != "" {
		t.Errorf("written: %q", got)
	}
}

// Of two admins who add it at once, the second is told that it was changed
// meanwhile, with their yes too, and undoes nothing, before the first's
// list is in effect as after.
func TestASecondAdminAddingTheMainSpaceIsTold(t *testing.T) {
	t.Parallel()
	wk := mainAddWiki(t)
	wk.Settings().Users["frank"].Role = people.RoleAdmin
	dana, frank := access.AsUser("dana"), access.AsUser("frank")
	_, danas, _ := mainAdd(t, wk, dana, "dana:owns", "")
	_, franks, _ := mainAdd(t, wk, frank, "everyone:writes, admins:owns", "")
	if danas == "" || franks == "" {
		t.Fatal("not both are asked")
	}
	if _, _, err := mainAdd(t, wk, dana, "dana:owns", danas); err != nil {
		t.Fatal(err)
	}
	for _, confirmed := range []string{franks, ""} {
		asked, _, err := mainAdd(t, wk, frank, "everyone:writes, admins:owns", confirmed)
		if asked != "" || !spacesRefusedWith(err, refusal.RefusedConflict) || !strings.Contains(err.Error(), "was changed since you opened the form") {
			t.Errorf("frank is asked %q, told %v", asked, err)
		}
	}
	if got := spacesMembersOf(t, wk, place.MainSpaceFile); got != "dana:owns" {
		t.Errorf("the list is %q", got)
	}
	// Who is let in after is asked about as in any space, without the count.
	var ask *shared.AskError
	if err := wk.formSaved(dana, place.MainSpaceFile, entries(t, wk, "dana:owns, bob"), ""); !errors.As(err, &ask) || !strings.Contains(ask.Text(), "bob will see Wiki, its pages, lists and history") {
		t.Errorf("bob let in: %v", err)
	}
}

// A yes, and a form, for a main space nobody is in hold for no file that a
// hand changed since: entries that can't be read are a list the form didn't
// show, refused as any other change; an emptied file is asked about again.
func TestAFormToAddTheMainSpaceHoldsOnlyForTheFileItWasOpenedOn(t *testing.T) {
	t.Parallel()
	wk := mainAddWiki(t)
	dana := access.AsUser("dana")
	_, yes, _ := mainAdd(t, wk, dana, "dana:owns", "")
	spacesWriteSpace(t, wk, place.MainSpaceFile, "members = bob:wrties\n")
	for _, confirmed := range []string{"", yes} {
		if asked, _, err := mainAdd(t, wk, dana, "dana:owns", confirmed); asked != "" || !spacesRefusedWith(err, refusal.RefusedConflict) {
			t.Errorf("an entry that can't be read there: asked %q, %v", asked, err)
		}
	}
	// A form that shows the entry mends it.
	if err := wk.formSaved(dana, place.MainSpaceFile, entries(t, wk, "dana:owns"), ""); !errors.As(err, new(*shared.AskError)) {
		t.Errorf("the form of now isn't asked: %v", err)
	}
	spacesWriteSpace(t, wk, place.MainSpaceFile, "")
	asked, again, err := mainAdd(t, wk, dana, "dana:owns", yes)
	if asked == "" || again == yes {
		t.Fatalf("an emptied file is written by the yes from before: %v", err)
	}
	if asked, _, err := mainAdd(t, wk, dana, "dana:owns", again); asked != "" || err != nil {
		t.Errorf("the yes of now: asked %q, %v", asked, err)
	}
}

// A main space whose file is at fault isn't one nobody is in: an admin is
// offered to add it only where its file says that nobody is.
func TestALostMainSpaceIsNotOfferedToAdd(t *testing.T) {
	t.Parallel()
	wk := mainAddWiki(t)
	dana := access.AsUser("dana")
	for what, text := range map[string]string{"emptied": "", "garbled": "members\n", "naming who is gone": "members = gone:owns\n", "with people": "members = everyone:writes\n"} {
		if spacesWriteSpace(t, wk, place.MainSpaceFile, text); wk.MainToAdd(dana) {
			t.Errorf("offered with its file %s", what)
		}
	}
	mustDo(t, os.Remove(wk.StatePath(people.SpaceFilesDir, place.MainSpaceFile)))
	if wk.TakeSpacesNow(); wk.MainToAdd(dana) {
		t.Error("offered without its file")
	}
	if _, _, err := mainAdd(t, wk, dana, "dana:owns", ""); !spacesRefusedWith(err, refusal.RefusedNotFound) {
		t.Errorf("added without its file: %v", err)
	}
}
