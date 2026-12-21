package access

import (
	"testing"

	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// noOnesAskers: every kind of asker a no one's place must refuse: users,
// an admin among them, and an asker who is no one.
var noOnesAskers = []Asker{AsUser("alice"), AsUser("bob"), AsUser("dana"), AsUser("ghost"), {}}

// noOnesWiki: a wiki whose users are alice, bob and dana, an admin, and
// no user ghost; a space dev of alice's, so x_y is beside a space that is.
func noOnesWiki(t *testing.T) *Access {
	t.Helper()
	ac := testAccess(t, nil)
	withUsers(t, ac, "alice", "bob", "dana")
	ac.Settings().Users["dana"].Role = people.RoleAdmin
	writeSpace(t, ac, "dev", "members = alice:owns\n")
	return ac
}

// Every lookup that turns a path, an address or a task owner into a place
// answers no one's for what belongs to no space (spaces/~/ghost/, of no
// user; spaces/x_y/, a name no space can have; spaces itself), and no
// asker, an admin among them, is in it: the doors that ask these never
// read such a folder as the main space's or anyone's.
func TestNoOnesPlaceAtEveryLookup(t *testing.T) {
	t.Parallel()
	ac := noOnesWiki(t)
	noOne := func(what string, p place.Place) {
		t.Helper()
		if p.Kind != place.OfNoOne {
			t.Errorf("%s: %+v, not no one's", what, p)
		}
		for _, a := range noOnesAskers {
			if ac.Sees(p, a) {
				t.Errorf("%s: %+v seen by %+v", what, p, a)
			}
		}
	}
	for _, rel := range []string{"~/ghost/home/x", "~/ghost/home/x.md", "~/ghost/home/_assets/photo.png", "~/ghost/home/AGENTS.md",
		"spaces/~/Ghost/x", "SPACES/~/ghost/x", "spaces/~ghost/x", "x_y/z", "x_y/_assets/photo.png", "spaces/X_Y/z",
		"x_y/AGENTS.md", "spaces", "spaces/~", "~/x/home"} {
		noOne("PlaceOf("+rel+")", ac.PlaceOf(rel))
		noOne("HistoryPlaceOf("+rel+")", ac.HistoryPlaceOf(rel))
		for _, a := range noOnesAskers {
			if ac.CanSeeInHistory(a, rel) || ac.CanWrite(a, rel) {
				t.Errorf("%+v reads the past of, or writes, %s", a, rel)
			}
		}
		if f, ok := ac.KeptFolder(ac.PlaceOf(rel)); ok {
			t.Errorf("KeptFolder of %s's place: %q", rel, f)
		}
	}
	for _, folder := range []string{"spaces/~ghost", "spaces/~ghost/journal", "x_y", "spaces/~", "spaces", "x_y", "~/ghost/home"} {
		p, ok := ac.AddressedPlace(folder)
		if ok {
			t.Errorf("AddressedPlace(%q): a place's address", folder)
		}
		noOne("AddressedPlace("+folder+")", p)
	}
	for _, o := range []Owner{{}, taskmodel.SpaceOwner("x_y"), taskmodel.ParseOwner("../ghost"), taskmodel.PrivateSpaceOwner("ghost", "..")} {
		noOne("OwnerPlace("+o.String()+")", ac.OwnerPlace(o))
	}
	// A user's tasks are labelled by name (OwnerPlace: the visitor's are
	// theirs too, no user in the settings): ghost's are seen by no asker
	// of another name.
	for _, o := range []Owner{taskmodel.UserOwner("ghost"), taskmodel.PrivateSpaceOwner("ghost", "journal")} {
		for _, a := range noOnesAskers {
			if a.Name == "ghost" {
				continue
			}
			if ac.Sees(ac.OwnerPlace(o), a) {
				t.Errorf("%s's tasks seen by %+v", o, a)
			}
		}
	}
}

// lost/: a name a space can have, with no space's file: the
// space lost's place, which has no members, so no asker (an admin, one
// named lost) reads, writes or reads the past of anything there, nor of its
// tasks; its uploads are its own folder's, never another place's.
func TestASpaceNoOneIsInIsSeenByNoOne(t *testing.T) {
	t.Parallel()
	ac := noOnesWiki(t)
	askers := append([]Asker{AsUser("lost")}, noOnesAskers...)
	for _, rel := range []string{"lost/x", "lost/_assets/photo.png", "lost/AGENTS.md"} {
		p := ac.PlaceOf(rel)
		if p.Kind != place.OfSpace || p.Name != "lost" {
			t.Errorf("PlaceOf(%q): %+v, not the space lost's", rel, p)
		}
		if f, ok := ac.KeptFolder(p); !ok || f != "lost/_assets" {
			t.Errorf("KeptFolder of %s's place: %q %v", rel, f, ok)
		}
		for _, a := range askers {
			if ac.Sees(p, a) || ac.Sees(ac.HistoryPlaceOf(rel), a) || ac.CanSeeInHistory(a, rel) || ac.CanWrite(a, rel) {
				t.Errorf("%+v reads, reads the past of, or writes %s", a, rel)
			}
		}
	}
	// Its name in another case is no store's key: no one's, not lost's.
	for _, rel := range []string{"Lost/x", "LOST/_assets/photo.png"} {
		if p := ac.PlaceOf(rel); p != (place.Place{}) {
			t.Errorf("PlaceOf(%q): %+v, not no one's", rel, p)
		}
		for _, a := range askers {
			if ac.CanSee(a, rel) || ac.CanSeeInHistory(a, rel) || ac.CanWrite(a, rel) {
				t.Errorf("%+v reads, reads the past of, or writes %s", a, rel)
			}
		}
	}
	for _, a := range askers {
		if ac.Sees(ac.OwnerPlace(taskmodel.SpaceOwner("lost")), a) {
			t.Errorf("the space lost's tasks seen by %+v", a)
		}
	}
}

// Before its settings load, a wiki's every path is no one's, the main
// space's too: a door that runs before then refuses, where reading the
// main space's label would let everyone in.
func TestNoSettingsMakeEveryPathNoOnes(t *testing.T) {
	t.Parallel()
	ac := NewAccess(store.New(func(store.Commit) {}, func() {}, func(old, s *people.Settings) {}),
		func([]string) error { return nil }, func([]taskfiles.Moved) ([]storage.Write, []storage.Expect, error) { return nil, nil, nil })
	if ac.Settings() != nil {
		t.Fatal("a store with settings")
	}
	for _, rel := range []string{"index", "plans.md", "handbook/x", "_assets/photo.png", "dev/x", "~/alice/home/x"} {
		if p := ac.PlaceOf(rel); p.Kind != place.OfNoOne {
			t.Errorf("PlaceOf(%q): %+v", rel, p)
		}
		if p := ac.HistoryPlaceOf(rel); p.Kind != place.OfNoOne {
			t.Errorf("HistoryPlaceOf(%q): %+v", rel, p)
		}
	}
}
