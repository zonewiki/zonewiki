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
var noOnesAskers = []Asker{AsUser("alice"), AsUser("bob"), AsUser("dana"), {}}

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
	for _, rel := range []string{"spaces/~/ghost/x", "spaces/~/ghost/x.md", "spaces/~/ghost/_assets/photo.png", "spaces/~/ghost/AGENTS.md",
		"spaces/~/Ghost/x", "SPACES/~/ghost/x", "spaces/~ghost/x", "spaces/x_y/z", "spaces/x_y/_assets/photo.png", "spaces/X_Y/z",
		"spaces/x_y/AGENTS.md", "spaces", "spaces/~", "spaces/~/x"} {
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
	for _, folder := range []string{"spaces/~ghost", "spaces/~ghost/journal", "spaces/x_y", "spaces/~", "spaces", "x_y", "spaces/~/ghost"} {
		p, ok := ac.AddressedPlace(folder)
		if ok {
			t.Errorf("AddressedPlace(%q): a place's address", folder)
		}
		noOne("AddressedPlace("+folder+")", p)
	}
	for _, o := range []Owner{{}, taskmodel.SpaceOwner("x_y"), taskmodel.ParseOwner("../ghost"), taskmodel.PrivateSpaceOwner("ghost", "..")} {
		noOne("OwnerPlace("+o.String()+")", ac.OwnerPlace(o))
	}
	// A user's tasks are filed by name (OwnerFolder): ghost's are his
	// place's, which no one is in while he is no user.
	for _, a := range noOnesAskers {
		if ac.Sees(ac.OwnerPlace(taskmodel.UserOwner("ghost")), a) {
			t.Errorf("ghost's tasks seen by %+v", a)
		}
	}
}

// Before its settings load, a wiki's every path is no one's, the main
// space's too: a door that runs before then refuses, where reading the
// main space's label would let everyone in.
func TestNoSettingsMakeEveryPathNoOnes(t *testing.T) {
	t.Parallel()
	ac := NewAccess(store.New(func(store.Commit) {}, func() {}, func(old, s *people.Settings) {}),
		func([]string) error { return nil }, func([]taskfiles.Moved) ([]storage.Write, error) { return nil, nil })
	if ac.Settings() != nil {
		t.Fatal("a store with settings")
	}
	for _, rel := range []string{"index", "plans.md", "handbook/x", "_assets/photo.png", "spaces/dev/x", "spaces/~/alice/x"} {
		if p := ac.PlaceOf(rel); p.Kind != place.OfNoOne {
			t.Errorf("PlaceOf(%q): %+v", rel, p)
		}
		if p := ac.HistoryPlaceOf(rel); p.Kind != place.OfNoOne {
			t.Errorf("HistoryPlaceOf(%q): %+v", rel, p)
		}
	}
}
