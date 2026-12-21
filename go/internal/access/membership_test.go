package access

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// membersWiki: a wiki whose users are in groups every way there is: alice
// in two (dev, ops) and, as dev is part of it, in product; bob in design
// and so in product; carol in dev but disabled; dana an admin in none; vera
// a viewer in ops; and the group old, which nobody is in.
func membersWiki(t *testing.T) *Access {
	t.Helper()
	ac := testAccess(t, nil)
	withGroups(t, ac, map[string][]string{"product": {"dev", "design"}, "old": {}}, "alice:dev,ops", "bob:design", "carol:dev", "dana", "vera:ops")
	ac.Settings().Users["dana"].Role = people.RoleAdmin
	ac.Settings().Users["vera"].Role = people.RoleViewer
	ac.Settings().Users["carol"].Disabled = true
	return ac
}

// memberPlaces: a place of every kind (but a task's files, which
// TestWhoSeesATaskIsInItsFilesPlace asks), by a name for the tables.
var memberPlaces = []struct {
	name string
	p    place.Place
}{
	{"everyone", place.Everyone()},
	{"alice", place.Place{Kind: place.OfUser, Name: "alice"}},
	{"bob", place.Place{Kind: place.OfUser, Name: "bob"}},
	{"carol", place.Place{Kind: place.OfUser, Name: "carol"}},
	{"dev", place.Place{Kind: place.OfSpace, Name: "dev"}},
	{"product", place.Place{Kind: place.OfSpace, Name: "product"}},
	{"design", place.Place{Kind: place.OfSpace, Name: "design"}},
	{"ops", place.Place{Kind: place.OfSpace, Name: "ops"}},
	{"old", place.Place{Kind: place.OfSpace, Name: "old"}},
	{"noone", place.Place{Kind: place.OfNoOne}},
	{"unnamed", place.Place{}},
}

// memberAskers: every kind of asker: the users by their roles, who is no
// user, and connections of alice given less each way.
func memberAskers() map[string]Asker {
	alice := AsUser("alice")
	return map[string]Asker{
		"alice, an editor":                    alice,
		"bob, an editor":                      AsUser("bob"),
		"dana, an admin":                      AsUser("dana"),
		"vera, a viewer":                      AsUser("vera"),
		"carol, disabled":                     AsUser("carol"),
		"a visitor":                           AsUser(store.Visitor),
		"no one":                              {},
		"no user of the wiki":                 AsUser("stranger"),
		"alice's, without her private place":  {Name: "alice", NoPrivate: true},
		"alice's, with dev alone":             alice.WithSpaces([]string{"main", "dev"}),
		"alice's, with product alone":         alice.WithSpaces([]string{"main", "product"}),
		"alice's, with a group she isn't in":  alice.WithSpaces([]string{"main", "design", "ops"}),
		"alice's, with no group":              alice.WithSpaces([]string{"main"}),
		"alice's, with neither":               Asker{Name: "alice", NoPrivate: true}.WithSpaces([]string{"main"}),
		"alice's, that only reads":            {Name: "alice", ReadOnly: true},
		"vera's, with no group":               AsUser("vera").WithSpaces([]string{"main"}),
		"carol's, without her private place":  {Name: "carol", NoPrivate: true},
		"the task store's every reader":       taskfiles.Everyone,
		"alice's, read-only with ops, no own": Asker{Name: "alice", ReadOnly: true, NoPrivate: true}.WithSpaces([]string{"main", "ops"}),
		"alice's, with dev, not the main one": alice.WithSpaces([]string{"dev"}),
		"alice's, with no space at all":       Asker{Name: "alice", NoPrivate: true}.WithSpaces(nil),
		"dana's, with no space":               AsUser("dana").WithSpaces(nil),
	}
}

// Who is in a place is one question, member: its answer for every
// kind of place and every kind of asker, with users and without. A user is
// in their own place as its owner, and an admin in the main space (its
// file says admins:owns), anyone else in any place as a member (a group's
// space's file says @<group>:writes, the main space's everyone:writes).
func TestWhoIsInAPlace(t *testing.T) {
	t.Parallel()
	in := func(ac *Access, user Asker) string {
		var out []string
		for _, c := range memberPlaces {
			m := ac.Member(c.p, user)
			owner := c.p.Personal() || c.p == place.Everyone() && ac.Settings().IsAdmin(user.Name)
			switch way := map[bool]people.Membership{true: people.AsOwner, false: people.AsMember}[owner]; {
			case m == way && m.In() && m.Owns() == owner:
				out = append(out, c.name)
			case m != people.NotIn || m.In() || m.Owns():
				t.Errorf("%s for %+v: %v, in %v, owns %v: not the way of being in it its list gives", c.name, user, m, m.In(), m.Owns())
			}
		}
		return strings.Join(out, " ")
	}
	t.Run("with users", func(t *testing.T) {
		ac := membersWiki(t)
		want := map[string]string{
			"alice, an editor":    "everyone alice dev product ops",
			"bob, an editor":      "everyone bob product design",
			"dana, an admin":      "everyone", // an owner of the main space; in no group's place they aren't a member of, and in no one's private place
			"vera, a viewer":      "everyone ops",
			"carol, disabled":     "carol", // in no space, the main one too, and in no group: the settings count no disabled user a member
			"a visitor":           "everyone",
			"no one":              "everyone",
			"no user of the wiki": "everyone",
			// What a connection was given less is applied here.
			"alice's, without her private place":  "everyone dev product ops",
			"alice's, with dev alone":             "everyone alice dev", // not product, which she is in by way of dev: a group is given by its name
			"alice's, with product alone":         "everyone alice product",
			"alice's, with a group she isn't in":  "everyone alice ops", // design given, but she isn't in it: a limit only takes away
			"alice's, with no group":              "everyone alice",
			"alice's, with neither":               "everyone",
			"alice's, that only reads":            "everyone alice dev product ops", // reading is not narrowed by what it may write
			"vera's, with no group":               "everyone",
			"carol's, without her private place":  "",
			"the task store's every reader":       "everyone", // a member of nothing: it reads every owner's files by TaskSpaces, not by a place
			"alice's, read-only with ops, no own": "everyone ops",
			"alice's, with dev, not the main one": "alice dev", // the main space is a space a limit names, main
			"alice's, with no space at all":       "",
			"dana's, with no space":               "", // an owner of the main space, not given it
		}
		for name, user := range memberAskers() {
			if got := in(ac, user); got != want[name] {
				t.Errorf("%s is in %q, want %q", name, got, want[name])
			}
		}
		if len(want) != len(memberAskers()) {
			t.Errorf("%d askers, %d answers", len(memberAskers()), len(want))
		}
	})
	t.Run("not named yet", func(t *testing.T) {
		ac := testAccess(t, nil)
		// No path leads to a user's place then (no user is there), and no
		// space has a file: asked all the same, a user's has whoever bears
		// the name in it, a space no one, the main space whom its file
		// takes in (everyone, as testAccess writes it).
		for name, user := range memberAskers() {
			want := "everyone"
			if !user.HasSpace(place.MainSpaceName) {
				want = "" // a limit holds here too
			}
			if slices.Contains([]string{"alice", "bob", "carol"}, user.Name) && user.HasPrivate() {
				want = strings.TrimSpace(want + " " + user.Name)
			}
			if got := in(ac, user); got != want {
				t.Errorf("%s is in %q, want %q", name, got, want)
			}
		}
		if p := ac.PlaceOf("~/alice/home/diary"); p.Kind != place.OfNoOne || ac.Member(p, AsUser("alice")).In() || ac.Member(SpacePlace("dev"), Asker{}).In() {
			t.Error("a path in spaces/ not named yet: not no one's, or someone in it")
		}
	})
}

// A private space is seen as its user's personal space is: its member list
// is the same fixed one, and every asker is in it exactly as in the
// personal space, a connection without Private in neither, with users and
// without.
func TestAPrivateSpaceTakesInWhomThePersonalSpaceDoes(t *testing.T) {
	t.Parallel()
	for when, ac := range map[string]*Access{"with users": membersWiki(t), "without users": testAccess(t, nil)} {
		for _, user := range []string{"alice", "bob", "carol", "zed"} {
			personal, journal := place.Place{Kind: place.OfUser, Name: user}, place.Place{Kind: place.OfUser, Name: user, Space: "journal"}
			pl, pok := ac.Settings().MembersIn(personal)
			jl, jok := ac.Settings().MembersIn(journal)
			if !reflect.DeepEqual(pl, jl) || pok != jok {
				t.Errorf("%s, %s's journal lists %+v, %v; the personal space %+v, %v", when, user, jl, jok, pl, pok)
			}
			for name, asker := range memberAskers() {
				if got, want := ac.Member(journal, asker), ac.Member(personal, asker); got != want {
					t.Errorf("%s, %s in %s's journal: %v, in the personal space %v", when, name, user, got, want)
				}
			}
		}
	}
}

// A connection's limit names spaces, the main space among them as main: a
// connection given only a made space is in it and in no other, the main
// space neither, as a user outside the main space is; given the main space
// alone, in it alone; given no space, in none, but it reads the wiki's
// guide, and only reads it, an admin's too. A space it was given that its
// user isn't in it isn't in either, and a space its user joins later is
// its only where it was given every space.
func TestAConnectionsLimitNamesSpacesTheMainOneAmongThem(t *testing.T) {
	t.Parallel()
	ac := membersWiki(t)
	guide := ac.PlaceOf("main/" + GuideSlug)
	dana := AsUser("dana")
	for _, c := range []struct {
		name  string
		user  Asker
		guide people.Membership
	}{
		{"dana herself", dana, people.AsMember},
		{"dana's, given everything", Less{}.Asker("dana"), people.AsMember},
		{"dana's, given the main space", Less{Spaces: &[]string{"main"}}.Asker("dana"), people.AsMember},
		{"dana's, given no space", Less{Spaces: &[]string{}}.Asker("dana"), people.AsReader},
		{"dana's, given a made space alone", Less{Spaces: &[]string{"dev"}}.Asker("dana"), people.AsReader},
		{"alice's, given no space and not her own", Less{NoPrivate: true, Spaces: &[]string{}}.Asker("alice"), people.AsReader},
		{"alice's, given dev alone", Less{Spaces: &[]string{"dev"}}.Asker("alice"), people.AsReader},
		{"alice herself", AsUser("alice"), people.AsReader},
	} {
		if got := ac.Member(guide, c.user); got != c.guide {
			t.Errorf("%s: the wiki's guide %v, want %v", c.name, got, c.guide)
		}
		if writes := ac.writesGuide(guide, c.user); writes != (c.guide == people.AsMember) {
			t.Errorf("%s: writes the wiki's guide %v", c.name, writes)
		}
	}
	// The doors that list a place: the main space and a made one alike.
	onlyDev := Less{Spaces: &[]string{"dev"}}.Asker("alice")
	if ac.Sees(place.Everyone(), onlyDev) || !ac.Sees(SpacePlace("dev"), onlyDev) || ac.Sees(SpacePlace("ops"), onlyDev) {
		t.Error("given dev alone: not the main space, dev, not ops")
	}
	if got := ac.SpacesFor(onlyDev); !slices.Equal(got, []string{"dev"}) {
		t.Errorf("given dev alone, its spaces: %v", got)
	}
	if ac.Finds(guide, onlyDev) || !ac.Sees(guide, onlyDev) {
		t.Error("given dev alone: the wiki's guide read by its name, and found in no list, as by who isn't in the main space")
	}
	none := Less{Spaces: &[]string{}}.Asker("alice")
	if ac.Sees(place.Everyone(), none) || len(ac.SpacePlaces(none)) > 0 || ac.Sees(ac.PlaceOf("~/alice/home/x"), none) != true {
		t.Error("given no space: no space of the wiki's, her own still (it is limited apart)")
	}
	if ac.TaskFiles.Owners(none)[0] != taskmodel.UserOwner("alice") || len(ac.TaskFiles.Owners(none)) != 1 {
		t.Errorf("given no space, the task store reads: %v", ac.TaskFiles.Owners(none))
	}
	// Given the main space alone, the main space and her own; a space she
	// joins later isn't its, while one given everything has it.
	onlyMain := Less{NoPrivate: true, Spaces: &[]string{"main"}}.Asker("alice")
	all := Less{}.Asker("alice")
	writeSpace(t, ac, "garden", "members = alice:writes\n")
	switch {
	case !ac.Sees(place.Everyone(), onlyMain), ac.Sees(SpacePlace("garden"), onlyMain), ac.Sees(ac.PlaceOf("~/alice/home/x"), onlyMain):
		t.Error("given the main space alone: it alone")
	case !ac.Sees(SpacePlace("garden"), all):
		t.Error("given everything: a space joined later")
	}
}

// The questions the doors ask are member's answer, each for its own kind of
// place: sees, own, theirs, inSpace, the places and groups of an asker,
// their private place, a list and a task by their owner, what the task
// store is told, and a place's people.
func TestTheQuestionsOfAPlaceAgreeWithMember(t *testing.T) {
	t.Parallel()
	for _, users := range []bool{true, false} {
		var ac *Access
		if users {
			ac = membersWiki(t)
		} else {
			ac = testAccess(t, nil)
		}
		for name, user := range memberAskers() {
			var groups, folders []string
			for _, c := range memberPlaces {
				p, in := c.p, ac.Member(c.p, user).In()
				if ac.Sees(p, user) != in {
					t.Errorf("users %v, %s at %s: sees %v, in it %v", users, name, c.name, ac.Sees(p, user), in)
				}
				if got, want := ac.Own(p, user), in && p.Personal(); got != want {
					t.Errorf("users %v, %s at %s: own %v, want %v", users, name, c.name, got, want)
				}
				if got, want := ac.Theirs(p, user), in && (p.Personal() || p.ForMembers()); got != want {
					t.Errorf("users %v, %s at %s: theirs %v, want %v", users, name, c.name, got, want)
				}
				if p.ForMembers() {
					if ac.inSpace(user, c.name) != in {
						t.Errorf("users %v, %s: inSpace(%s) %v, in it %v", users, name, c.name, ac.inSpace(user, c.name), in)
					}
					if in {
						groups, folders = append(groups, c.name), append(folders, ac.Layout().LinkedFolder(p))
					}
				}
			}
			slices.Sort(groups)
			slices.Sort(folders)
			if got := ac.SpacesFor(user); !slices.Equal(got, groups) {
				t.Errorf("users %v, %s: SpacesFor %v, in %v", users, name, got, groups)
			}
			var got []string
			for _, p := range ac.SpacePlaces(user) {
				got = append(got, ac.Layout().LinkedFolder(p))
			}
			if !slices.Equal(got, folders) {
				t.Errorf("users %v, %s: SpacePlaces %v, in %v", users, name, got, folders)
			}
			// Their own private place: there is one, and they are in it.
			own := ac.PrivateFolder(user) != "" && ac.Member(place.Place{Kind: place.OfUser, Name: user.Name}, user).In()
			if ac.HasPrivate(user) != own || ac.LacksPrivate(user) != (ac.PrivateFolder(user) != "" && !own) {
				t.Errorf("users %v, %s: HasPrivate %v, LacksPrivate %v, in their own %v", users, name, ac.HasPrivate(user), ac.LacksPrivate(user), own)
			}
			// The owners whose task files the store reads for them: the shared
			// ones where they are in the main space, their own, their groups'
			// (Zonewiki itself, as the store's every reader, is told every
			// group there is).
			want := []Owner{taskmodel.SharedOwner()}
			if user.Name == store.Visitor || !ac.Member(place.Everyone(), user).In() {
				want = nil
			}
			if own {
				want = append(want, taskmodel.UserOwner(user.Name))
			}
			for _, g := range groups {
				want = append(want, taskmodel.SpaceOwner(g))
			}
			if user.Name == taskfiles.Everyone.Name && users {
				want = []Owner{taskmodel.SharedOwner(), taskmodel.UserOwner(user.Name), taskmodel.SpaceOwner("design"), taskmodel.SpaceOwner("dev"), taskmodel.SpaceOwner("old"), taskmodel.SpaceOwner("ops"), taskmodel.SpaceOwner("product")}
			}
			if got := ac.TaskFiles.Owners(user); !slices.Equal(got, want) {
				t.Errorf("users %v, %s: the store reads %q, want %q", users, name, got, want)
			}
			// A list and a task are seen by who is in their owner's place, but a visitor.
			for _, owner := range []Owner{taskmodel.SharedOwner(), taskmodel.UserOwner("alice"), taskmodel.UserOwner("bob"), taskmodel.SpaceOwner("dev"), taskmodel.SpaceOwner("product"), taskmodel.SpaceOwner("old"), taskmodel.SpaceOwner("No Group")} {
				in := user.Name != store.Visitor && ac.Member(ac.OwnerPlace(owner), user).In()
				if ac.CanSeeList(user, tasksyntax.ListInfo{Name: "l", Owner: owner}) != in || ac.CanSeeTask(user, &Task{ID: "x", Owner: owner}) != in {
					t.Errorf("users %v, %s: the list and task of %q, in their place %v", users, name, owner, in)
				}
			}
		}
		// A place's people: the users who can sign in and are in it, asked as
		// themselves; Losers, those of them not in the other place; a group's
		// list's members, its place's people.
		for _, c := range memberPlaces {
			var them []string
			for _, u := range tasksyntax.SortedKeys(ac.Settings().Users) {
				if !ac.Settings().Users[u].Disabled && ac.Member(c.p, AsUser(u)).In() {
					them = append(them, u)
				}
			}
			if got := ac.PlaceSeers(c.p); !slices.Equal(got, them) {
				t.Errorf("users %v, %s: PlaceSeers %v, in it %v", users, c.name, got, them)
			}
			for _, to := range memberPlaces {
				var lost []string
				for _, u := range them {
					if !ac.Member(to.p, AsUser(u)).In() {
						lost = append(lost, u)
					}
				}
				if got := ac.Losers(c.p, to.p); !slices.Equal(got, lost) {
					t.Errorf("users %v, %s to %s: Losers %v, want %v", users, c.name, to.name, got, lost)
				}
			}
			if c.p.ForMembers() {
				if got := ac.ListMembers(tasksyntax.ListInfo{Name: "l", Owner: taskmodel.SpaceOwner(c.name)}); !slices.Equal(got, ac.PlaceSeers(ac.OwnerPlace(taskmodel.SpaceOwner(c.name)))) {
					t.Errorf("users %v, %s: ListMembers %v", users, c.name, got)
				}
			}
		}
		if got := ac.ListMembers(tasksyntax.ListInfo{Name: "l", Owner: taskmodel.SharedOwner()}); got != nil {
			t.Errorf("users %v: a shared list's members %v, want none (it is everyone's)", users, got)
		}
		if got := ac.ListMembers(tasksyntax.ListInfo{Name: "l", Owner: taskmodel.UserOwner("alice")}); got != nil {
			t.Errorf("users %v: a private list's members %v, want none", users, got)
		}
	}
	// The people, spelled out once.
	ac := membersWiki(t)
	for name, want := range map[string]string{"everyone": "alice bob dana vera", "alice": "alice", "carol": "", "dev": "alice",
		"product": "alice bob", "design": "bob", "ops": "alice vera", "old": "", "noone": "", "unnamed": ""} {
		for _, c := range memberPlaces {
			if got := strings.Join(ac.PlaceSeers(c.p), " "); c.name == name && got != want {
				t.Errorf("the people of %s: %q, want %q", name, got, want)
			}
		}
	}
	if got := strings.Join(ac.Losers(place.Place{Kind: place.OfSpace, Name: "product"}, place.Place{Kind: place.OfSpace, Name: "dev"}), " "); got != "bob" {
		t.Errorf("who loses a page moved from product to dev: %q, want bob", got)
	}
}

// within is not member's question: it goes by how groups are made, not by
// who is in them now, and a connection's limits don't enter it.
func TestWithinGoesByHowGroupsAreMade(t *testing.T) {
	t.Parallel()
	ac := membersWiki(t)
	// ops and old have the same people as far as alice's connection with no
	// group goes (none), and dev's people are all in product: only the last
	// is within.
	dev, product, ops, old, alices := place.Place{Kind: place.OfSpace, Name: "dev"}, place.Place{Kind: place.OfSpace, Name: "product"}, place.Place{Kind: place.OfSpace, Name: "ops"}, place.Place{Kind: place.OfSpace, Name: "old"}, place.Place{Kind: place.OfUser, Name: "alice"}
	if !ac.Within(dev, product) || ac.Within(product, dev) || ac.Within(ops, old) || ac.Within(old, ops) {
		t.Error("between groups, within goes by what includes what")
	}
	// A group of the same people as another is another: make ops' people dev's.
	ac.Settings().Users["vera"].Groups = nil
	ac.Settings().Users["alice"].Groups = []string{"dev", "ops"}
	ac.Settings().JoinGroups()
	if !slices.Equal(ac.PlaceSeers(dev), ac.PlaceSeers(ops)) || len(ac.PlaceSeers(dev)) == 0 {
		t.Fatalf("dev's people %v, ops' %v: meant to be the same", ac.PlaceSeers(dev), ac.PlaceSeers(ops))
	}
	if ac.Within(dev, ops) || ac.Within(ops, dev) {
		t.Error("two groups of the same people are within each other")
	}
	// A user's place is within a group's while the user is in the group,
	// whatever a connection of theirs was given.
	if !ac.Within(alices, dev) || !ac.Within(alices, product) || ac.Within(alices, place.Place{Kind: place.OfSpace, Name: "design"}) || ac.Within(alices, place.Place{Kind: place.OfUser, Name: "bob"}) {
		t.Error("a user's place within the groups they are in")
	}
	if !ac.Within(alices, place.Everyone()) || !ac.Within(dev, place.Everyone()) || ac.Within(place.Everyone(), dev) || ac.Within((place.Place{}), dev) {
		t.Error("everyone's is the widest; nothing is within a place but itself, what is part of it and a member's own")
	}
}
