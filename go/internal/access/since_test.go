package access

import (
	"slices"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/said"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// sinceUsers: a settings file of alice, bob with bobs, and dana, an admin.
func sinceUsers(bobs string) string {
	return storetest.EntriesUser("alice", "") + storetest.EntriesUser("bob", bobs) + storetest.EntriesUser("dana", "role = admin\n")
}

// sinceWiki: alice owns the space recipes, where bob is as his entry says
// ("" not at all).
func sinceWiki(t *testing.T, bobs, entry string) *Access {
	t.Helper()
	ac, _ := configAccess(t, sinceUsers(bobs))
	sinceMembers(t, ac, entry)
	return ac
}

// sinceMembers: recipes' list with bob's entry.
func sinceMembers(t *testing.T, ac *Access, entry string) {
	t.Helper()
	if entry != "" {
		entry = ", " + entry
	}
	writeSpaceFile(t, ac, "recipes", "members = alice:owns"+entry+"\n")
}

// sinceBefore: bob in a request let in before change, which is in effect
// as it is given.
func sinceBefore(t *testing.T, ac *Access, change func()) Asker {
	t.Helper()
	bob, before := AsUser("bob"), ac.Settings()
	bob.Since = before
	change()
	if ac.Settings() == before {
		t.Fatal("the change isn't in effect")
	}
	return bob
}

// A request let in before a change took something from its user writes
// nothing the change refuses: who is gone (removed, disabled) nowhere,
// their own place neither.
func TestARequestRunningAcrossALossWritesNothing(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(*testing.T, *Access)
		gone   bool
	}{
		"role lowered":    {func(t *testing.T, ac *Access) { configAccessTake(t, ac, sinceUsers("role = viewer\n")) }, false},
		"lowered in it":   {func(t *testing.T, ac *Access) { sinceMembers(t, ac, "bob:reads") }, false},
		"taken off":       {func(t *testing.T, ac *Access) { sinceMembers(t, ac, "") }, false},
		"disabled":        {func(t *testing.T, ac *Access) { configAccessTake(t, ac, sinceUsers("disabled = yes\n")) }, true},
		"account removed": {func(t *testing.T, ac *Access) { configAccessTake(t, ac, storetest.EntriesUser("alice", "")) }, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ac, recipes := sinceWiki(t, "", "bob:writes"), SpacePlace("recipes")
			own := ac.PlaceOf(place.UserFolder("bob") + "/notes")
			if bob := AsUser("bob"); !ac.Writes(recipes, bob) || !ac.Writes(own, bob) {
				t.Fatal("bob doesn't write before the change")
			}
			bob := sinceBefore(t, ac, func() { c.change(t, ac) })
			if ac.Writes(recipes, bob) || ac.MayWriteTasksAt(bob, recipes) == nil {
				t.Error("bob writes in recipes")
			}
			if c.gone && (ac.Writes(own, bob) || ac.Writes(place.Everyone(), bob)) {
				t.Error("bob, whose account went, writes in his own place or the main space")
			}
		})
	}
}

// What a change gives, the request running across it doesn't have yet; the
// user's next one does.
func TestARequestRunningAcrossARaiseWritesInTheNext(t *testing.T) {
	t.Parallel()
	recipes := SpacePlace("recipes")
	for name, c := range map[string]struct {
		role, entry string
		change      func(*testing.T, *Access)
	}{
		"role raised":  {"role = viewer\n", "bob:writes", func(t *testing.T, ac *Access) { configAccessTake(t, ac, sinceUsers("")) }},
		"raised in it": {"", "bob:reads", func(t *testing.T, ac *Access) { sinceMembers(t, ac, "bob:writes") }},
		"added":        {"", "", func(t *testing.T, ac *Access) { sinceMembers(t, ac, "bob:writes") }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ac := sinceWiki(t, c.role, c.entry)
			bob := sinceBefore(t, ac, func() { c.change(t, ac) })
			if ac.Writes(recipes, bob) {
				t.Error("bob writes in the request let in before he might")
			}
			bob.Since = ac.Settings()
			if !ac.Writes(recipes, bob) {
				t.Error("bob doesn't write in his next request")
			}
		})
	}
}

// A write is asked once where its request was let in under the settings in
// effect, or came with none, and of each set where they differ, in the
// order they came; an asker already under a set is asked under that alone.
func TestAWriteIsAskedOfTheSetItsRequestWasLetInUnder(t *testing.T) {
	t.Parallel()
	ac := sinceWiki(t, "", "bob:writes")
	was := ac.Settings()
	bob := sinceBefore(t, ac, func() { sinceMembers(t, ac, "bob:reads") })
	now := ac.Settings()
	in, under := AsUser("bob"), bob
	in.Since, under.Under = now, now
	for name, c := range map[string]struct {
		user Asker
		want []*people.Settings
	}{
		"across a change": {bob, []*people.Settings{was, now}},
		"none since":      {in, []*people.Settings{now}},
		"no request":      {AsUser("bob"), []*people.Settings{now}},
		"already under":   {under, []*people.Settings{now}},
	} {
		var asked []*people.Settings
		ac.UnderBoth(c.user, func(u Asker) bool { asked = append(asked, ac.SettingsUnder(u)); return true })
		if len(asked) != len(c.want) || asked[0] != c.want[0] || asked[len(asked)-1] != c.want[len(c.want)-1] {
			t.Errorf("%s: asked under %d sets, want %d, or others", name, len(asked), len(c.want))
		}
	}
}

// Who was just taken off a space, or added to it, is told that they read
// it alone, by the title it had when they were in it, not that their
// connection only reads (they have none); who was lowered, what the change
// says; whose account went, just that.
func TestWhyARequestRunningAcrossAChangeIsRefused(t *testing.T) {
	t.Parallel()
	recipes := SpacePlace("recipes")
	reads := MsgSpaceReadsOnly.With("recipes")
	for name, c := range map[string]struct {
		entry  string
		change func(*testing.T, *Access)
		p      place.Place
		want   said.Said
	}{
		"taken off": {"bob:writes", func(t *testing.T, ac *Access) { sinceMembers(t, ac, "") }, recipes, reads},
		"added":     {"", func(t *testing.T, ac *Access) { sinceMembers(t, ac, "bob:writes") }, recipes, reads},
		"a viewer":  {"bob:writes", func(t *testing.T, ac *Access) { configAccessTake(t, ac, sinceUsers("role = viewer\n")) }, recipes, MsgReadOnly.With()},
		"a viewer, no place": {"bob:writes", func(t *testing.T, ac *Access) { configAccessTake(t, ac, sinceUsers("role = viewer\n")) },
			place.Place{}, MsgReadOnly.With()},
		"taken off, retitled": {"bob:writes", func(t *testing.T, ac *Access) {
			writeSpaceFile(t, ac, "recipes", "title = Secret plan\nmembers = alice:owns\n")
		}, recipes, reads},
		"disabled, no place": {"bob:writes", func(t *testing.T, ac *Access) { configAccessTake(t, ac, sinceUsers("disabled = yes\n")) },
			place.Place{}, msgAccountGone.With()},
		"removed, no place": {"bob:writes", func(t *testing.T, ac *Access) { configAccessTake(t, ac, storetest.EntriesUser("alice", "")) },
			place.Place{}, msgAccountGone.With()},
	} {
		ac := sinceWiki(t, "", c.entry)
		bob := sinceBefore(t, ac, func() { c.change(t, ac) })
		if got := ac.WriteRefused(bob, c.p); got.String() != c.want.String() {
			t.Errorf("%s: bob is told %q", name, got.String())
		}
	}
}

// A request let in while its user had an account reads nothing once they
// can't sign in (removed, disabled), wherever the list takes in everyone
// or names them: not the main space, the wiki's guide, their space or
// their own place. Who else is asked about is answered as ever.
func TestARequestRunningAcrossItsUsersEndReadsNothing(t *testing.T) {
	t.Parallel()
	for name, users := range map[string]string{
		"removed":  storetest.EntriesUser("alice", "") + storetest.EntriesUser("dana", "role = admin\n"),
		"disabled": sinceUsers("disabled = yes\n"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ac, main := sinceWiki(t, "", "bob:writes"), place.Everyone()
			writeSpaceFile(t, ac, "~bob/journal", "title = Journal\n")
			private := func(user Asker) []int { // what lists his private spaces, counted
				return []int{len(ac.PrivateSpaces(user)), len(ac.TaskPrivateSpaces(user)), len(ac.PrivatePlaces(user))}
			}
			if n := private(AsUser("bob")); slices.Contains(n, 0) {
				t.Fatalf("bob has no private space before the change: %v", n)
			}
			places := []place.Place{main, {Kind: place.OfGuide}, SpacePlace("recipes"), ac.PlaceOf(place.UserFolder("bob") + "/notes")}
			for _, p := range places {
				if !ac.Member(p, AsUser("bob")).In() {
					t.Fatalf("bob isn't in %+v before the change", p)
				}
			}
			before := ac.Settings()
			since := func(name string) Asker { a := AsUser(name); a.Since = before; return a }
			visitor, ghost := ac.Member(main, since(store.Visitor)), ac.Member(main, since("ghost"))
			bob := sinceBefore(t, ac, func() { configAccessTake(t, ac, users) })
			for _, p := range places {
				if ac.Member(p, bob) != people.NotIn || ac.Sees(p, bob) {
					t.Errorf("bob is still in %+v", p)
				}
			}
			if n := private(bob); slices.Max(n) != 0 {
				t.Errorf("bob is still told of his private spaces: %v", n)
			}
			under := bob
			under.Under = before
			if !ac.Member(main, under).In() {
				t.Error("under the settings from before bob isn't in the main space")
			}
			if ac.Member(main, since(store.Visitor)) != visitor || ac.Member(main, since("ghost")) != ghost || !visitor.In() || !ghost.In() {
				t.Error("a visitor, or a name that never had an account, is answered otherwise")
			}
			if !ac.Member(main, since("alice")).In() {
				t.Error("alice, who stays, isn't in the main space")
			}
		})
	}
}
