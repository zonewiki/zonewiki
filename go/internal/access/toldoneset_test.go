package access

import (
	"reflect"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/taskmodel"
)

// toldSets: the space dev, bob's before the change and not after it, frank's
// after it alone, with a new title: what neither set tells bob is frank and
// that title. in puts dev back to before, out to after.
func toldSets(t *testing.T) (ac *Access, in, out *people.Settings) {
	t.Helper()
	ac = spacesWiki(t)
	writeSpace(t, ac, "dev", "title = Team\nmembers = alice:owns, bob:reads\n")
	in = ac.Settings()
	writeSpace(t, ac, "dev", "title = Secret now\nmembers = alice:owns, frank:reads\n")
	if out = ac.Settings(); in == out {
		t.Fatal("the settings didn't change")
	}
	return ac, in, out
}

// What is said of a place is of the set its asker sees it under: settings
// put in effect between the two questions have both asked again.
func TestWhatIsToldOfAPlaceIsOfOneSet(t *testing.T) {
	t.Parallel()
	ac, in, out := toldSets(t)
	bob := AsUser("bob")
	for name, c := range map[string]struct {
		from, to *people.Settings
		want     string
	}{"taken off": {in, out, ""}, "let in": {out, in, "Team"}, "no change": {in, in, "Team"}} {
		ac.Current.Store(c.from)
		got := toldOfOneSet(ac, bob, func() bool {
			sees := ac.CanSee(bob, "dev/x")
			ac.Current.Store(c.to)
			return sees
		}, func() string { return ac.SpaceTitle(SpacePlace("dev")) })
		if got != c.want {
			t.Errorf("%s: told %q, want %q", name, got, c.want)
		}
	}
}

// Who doesn't see a page or a list any more is told nothing of who does, nor
// the title of its space, though a door let them through before.
func TestWhoIsTakenOffASpaceIsToldNothingOfIt(t *testing.T) {
	t.Parallel()
	ac, in, _ := toldSets(t)
	dev := taskmodel.SpaceOwner("dev")
	told := func(user Asker) []string {
		return []string{ac.PageMark("dev/x", user).Title, ac.ListSpaceSaid(dev, user)}
	}
	// What an assistant is told says that it isn't theirs any more, naming
	// nothing: nothing said would read as everyone's.
	for who, want := range map[string][]string{
		"bob": {"\nseen by: others, not the user any more. Not for any other page or task", "others, not the user any more", "the guide of a space, written by its owners"},
		"frank": {"\nseen by: the space Secret now (alice, frank: alice and frank; its folder is dev/). Not for a page or task outside the space",
			"the space Secret now (dev) (alice, frank: alice and frank)", `the guide of the space "Secret now", written by its owners`},
	} {
		user := AsUser(who)
		if got := []string{ac.PageSeenBy("dev/x", user), ac.ListSeenBy(dev, user), ac.GuideWhose("dev/AGENTS", user)}; !reflect.DeepEqual(got, want) {
			t.Errorf("an assistant of %s is told %q, want %q", who, got, want)
		}
	}
	for _, said := range told(AsUser("bob")) {
		if said != "" {
			t.Errorf("bob is told %q", said)
		}
	}
	for i, said := range told(AsUser("frank")) {
		if said == "" {
			t.Errorf("frank, in it, is told nothing by answer %d", i)
		}
	}
	ac.Current.Store(in)
	for i, said := range told(AsUser("bob")) {
		if said == "" {
			t.Errorf("bob, in it before, is told nothing by answer %d", i)
		}
	}
}

// Who writes in a user's spaces is of the set of settings they are asked
// under, the spaces as well as the people.
func TestWhoWritesIsSaidOfOneSet(t *testing.T) {
	t.Parallel()
	ac, in, out := toldSets(t)
	for _, c := range []struct {
		user      string
		under, on *people.Settings
		want      WritersOf
		said      bool
	}{
		{"bob", in, out, WritersOf{Names: []string{"alice"}}, true},
		{"bob", out, in, WritersOf{}, false},
		{"frank", in, out, WritersOf{}, false},
		{"frank", out, in, WritersOf{Names: []string{"alice"}}, true},
	} {
		ac.Current.Store(c.on)
		user := AsUser(c.user)
		user.Under = c.under
		if got, said := ac.WritersSaid(user)["dev"]; said != c.said || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s under the set of %v: %+v, %v", c.user, c.under == in, got, said)
		}
	}
}
