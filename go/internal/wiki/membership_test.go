package wiki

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
func membersWiki(t *testing.T) *Wiki {
	t.Helper()
	wk := testWiki(t, nil)
	withGroups(t, wk, map[string][]string{"product": {"dev", "design"}, "old": {}}, "alice:dev,ops", "bob:design", "carol:dev", "dana", "vera:ops")
	wk.Settings().Users["dana"].Role = people.RoleAdmin
	wk.Settings().Users["vera"].Role = people.RoleViewer
	wk.Settings().Users["carol"].Disabled = true
	return wk
}

// memberPlaces: a place of every kind (but a task's files, which
// TestWhoSeesATaskIsInItsFilesPlace asks), by a name for the tables.
var memberPlaces = []struct {
	name string
	p    Place
}{
	{"everyone", place.Everyone()},
	{"alice", Place{Kind: place.OfUser, Name: "alice"}},
	{"bob", Place{Kind: place.OfUser, Name: "bob"}},
	{"carol", Place{Kind: place.OfUser, Name: "carol"}},
	{"dev", Place{Kind: place.OfSpace, Name: "dev"}},
	{"product", Place{Kind: place.OfSpace, Name: "product"}},
	{"design", Place{Kind: place.OfSpace, Name: "design"}},
	{"ops", Place{Kind: place.OfSpace, Name: "ops"}},
	{"old", Place{Kind: place.OfSpace, Name: "old"}},
	{"noone", Place{Kind: place.OfNoOne}},
	{"unnamed", Place{}},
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
	in := func(wk *Wiki, user Asker) string {
		var out []string
		for _, c := range memberPlaces {
			m := wk.Member(c.p, user)
			owner := c.p.Personal() || c.p == place.Everyone() && wk.Settings().IsAdmin(user.Name)
			switch way := map[bool]membership{true: people.AsOwner, false: people.AsMember}[owner]; {
			case m == way && m.In() && m.Owns() == owner:
				out = append(out, c.name)
			case m != people.NotIn || m.In() || m.Owns():
				t.Errorf("%s for %+v: %v, in %v, owns %v: not the way of being in it its list gives", c.name, user, m, m.In(), m.Owns())
			}
		}
		return strings.Join(out, " ")
	}
	t.Run("with users", func(t *testing.T) {
		wk := membersWiki(t)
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
			if got := in(wk, user); got != want[name] {
				t.Errorf("%s is in %q, want %q", name, got, want[name])
			}
		}
		if len(want) != len(memberAskers()) {
			t.Errorf("%d askers, %d answers", len(memberAskers()), len(want))
		}
	})
	t.Run("without users", func(t *testing.T) {
		wk := testWiki(t, nil)
		// No path leads to a user's or a group's place then (PlaceOf says
		// everyone's): asked all the same, a group's has no one in it and a
		// user's whoever bears the name.
		for name, user := range memberAskers() {
			want := "everyone"
			if !user.HasSpace(place.MainSpaceName) {
				want = "" // a limit holds here too, though no form sets one without users
			}
			if slices.Contains([]string{"alice", "bob", "carol"}, user.Name) && user.HasPrivate() {
				want = strings.TrimSpace(want + " " + user.Name)
			}
			if got := in(wk, user); got != want {
				t.Errorf("%s is in %q, want %q", name, got, want)
			}
		}
		if p := wk.PlaceOf("spaces/~/alice/diary"); !p.Shared() || !wk.Member(p, Asker{}).In() {
			t.Error("a path in spaces/ without users: everyone's, with everyone in it")
		}
	})
}

// A private space is seen as its user's personal space is: its member list
// is the same fixed one, and every asker is in it exactly as in the
// personal space, a connection without Private in neither, with users and
// without.
func TestAPrivateSpaceTakesInWhomThePersonalSpaceDoes(t *testing.T) {
	t.Parallel()
	for when, wk := range map[string]*Wiki{"with users": membersWiki(t), "without users": testWiki(t, nil)} {
		for _, user := range []string{"alice", "bob", "carol", "zed"} {
			personal, journal := Place{Kind: place.OfUser, Name: user}, Place{Kind: place.OfUser, Name: user, Space: "journal"}
			pl, pok := wk.Settings().MembersIn(personal)
			jl, jok := wk.Settings().MembersIn(journal)
			if !reflect.DeepEqual(pl, jl) || pok != jok {
				t.Errorf("%s, %s's journal lists %+v, %v; the personal space %+v, %v", when, user, jl, jok, pl, pok)
			}
			for name, asker := range memberAskers() {
				if got, want := wk.Member(journal, asker), wk.Member(personal, asker); got != want {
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
	wk := membersWiki(t)
	guide := wk.PlaceOf(GuideSlug)
	dana := AsUser("dana")
	for _, c := range []struct {
		name  string
		user  Asker
		guide membership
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
		if got := wk.Member(guide, c.user); got != c.guide {
			t.Errorf("%s: the wiki's guide %v, want %v", c.name, got, c.guide)
		}
		if writes := wk.WritesGuide(guide, c.user); writes != (c.guide == people.AsMember) {
			t.Errorf("%s: writes the wiki's guide %v", c.name, writes)
		}
	}
	// The doors that list a place: the main space and a made one alike.
	onlyDev := Less{Spaces: &[]string{"dev"}}.Asker("alice")
	if wk.Sees(place.Everyone(), onlyDev) || !wk.Sees(SpacePlace("dev"), onlyDev) || wk.Sees(SpacePlace("ops"), onlyDev) {
		t.Error("given dev alone: not the main space, dev, not ops")
	}
	if got := wk.SpacesFor(onlyDev); !slices.Equal(got, []string{"dev"}) {
		t.Errorf("given dev alone, its spaces: %v", got)
	}
	if wk.Finds(guide, onlyDev) || !wk.Sees(guide, onlyDev) {
		t.Error("given dev alone: the wiki's guide read by its name, and found in no list, as by who isn't in the main space")
	}
	none := Less{Spaces: &[]string{}}.Asker("alice")
	if wk.Sees(place.Everyone(), none) || len(wk.SpacePlaces(none)) > 0 || wk.Sees(wk.PlaceOf("spaces/~/alice/x"), none) != true {
		t.Error("given no space: no space of the wiki's, her own still (it is limited apart)")
	}
	if wk.TaskFiles.Owners(none)[0] != taskmodel.UserOwner("alice") || len(wk.TaskFiles.Owners(none)) != 1 {
		t.Errorf("given no space, the task store reads: %v", wk.TaskFiles.Owners(none))
	}
	// Given the main space alone, the main space and her own; a space she
	// joins later isn't its, while one given everything has it.
	onlyMain := Less{NoPrivate: true, Spaces: &[]string{"main"}}.Asker("alice")
	all := Less{}.Asker("alice")
	writeSpace(t, wk, "garden", "members = alice:writes\n")
	switch {
	case !wk.Sees(place.Everyone(), onlyMain), wk.Sees(SpacePlace("garden"), onlyMain), wk.Sees(wk.PlaceOf("spaces/~/alice/x"), onlyMain):
		t.Error("given the main space alone: it alone")
	case !wk.Sees(SpacePlace("garden"), all):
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
		var wk *Wiki
		if users {
			wk = membersWiki(t)
		} else {
			wk = testWiki(t, nil)
		}
		for name, user := range memberAskers() {
			var groups, folders []string
			for _, c := range memberPlaces {
				p, in := c.p, wk.Member(c.p, user).In()
				if wk.Sees(p, user) != in {
					t.Errorf("users %v, %s at %s: sees %v, in it %v", users, name, c.name, wk.Sees(p, user), in)
				}
				if got, want := wk.Own(p, user), in && p.Personal(); got != want {
					t.Errorf("users %v, %s at %s: own %v, want %v", users, name, c.name, got, want)
				}
				if got, want := wk.Theirs(p, user), in && (p.Personal() || p.ForMembers()); got != want {
					t.Errorf("users %v, %s at %s: theirs %v, want %v", users, name, c.name, got, want)
				}
				if p.ForMembers() {
					if wk.InSpace(user, c.name) != in {
						t.Errorf("users %v, %s: inSpace(%s) %v, in it %v", users, name, c.name, wk.InSpace(user, c.name), in)
					}
					if in {
						groups, folders = append(groups, c.name), append(folders, p.Folder())
					}
				}
			}
			slices.Sort(groups)
			slices.Sort(folders)
			if got := wk.SpacesFor(user); !slices.Equal(got, groups) {
				t.Errorf("users %v, %s: SpacesFor %v, in %v", users, name, got, groups)
			}
			var got []string
			for _, p := range wk.SpacePlaces(user) {
				got = append(got, p.Folder())
			}
			if !slices.Equal(got, folders) {
				t.Errorf("users %v, %s: SpacePlaces %v, in %v", users, name, got, folders)
			}
			// Their own private place: there is one, and they are in it.
			own := wk.PrivateFolder(user) != "" && wk.Member(Place{Kind: place.OfUser, Name: user.Name}, user).In()
			if wk.HasPrivate(user) != own || wk.LacksPrivate(user) != (wk.PrivateFolder(user) != "" && !own) {
				t.Errorf("users %v, %s: HasPrivate %v, LacksPrivate %v, in their own %v", users, name, wk.HasPrivate(user), wk.LacksPrivate(user), own)
			}
			// The owners whose task files the store reads for them: the shared
			// ones where they are in the main space, their own, their groups'
			// (Zonewiki itself, as the store's every reader, is told every
			// group there is).
			want := []Owner{""}
			if user.Name == store.Visitor || !wk.Member(place.Everyone(), user).In() {
				want = nil
			}
			if own {
				want = append(want, taskmodel.UserOwner(user.Name))
			}
			for _, g := range groups {
				want = append(want, taskmodel.SpaceOwner(g))
			}
			if user.Name == taskfiles.Everyone.Name && users {
				want = []Owner{"", taskmodel.UserOwner(user.Name), "@design", "@dev", "@old", "@ops", "@product"}
			}
			if got := wk.TaskFiles.Owners(user); !slices.Equal(got, want) {
				t.Errorf("users %v, %s: the store reads %q, want %q", users, name, got, want)
			}
			// A list and a task are seen by who is in their owner's place, but a visitor.
			for _, owner := range []Owner{"", "alice", "bob", "@dev", "@product", "@old", "@No Group"} {
				in := user.Name != store.Visitor && wk.Member(wk.OwnerPlace(owner), user).In()
				if wk.CanSeeList(user, ListInfo{Name: "l", Owner: owner}) != in || wk.CanSeeTask(user, &Task{ID: "x", Owner: owner}) != in {
					t.Errorf("users %v, %s: the list and task of %q, in their place %v", users, name, owner, in)
				}
			}
		}
		// A place's people: the users who can sign in and are in it, asked as
		// themselves; Losers, those of them not in the other place; a group's
		// list's members, its place's people.
		for _, c := range memberPlaces {
			var them []string
			for _, u := range tasksyntax.SortedKeys(wk.Settings().Users) {
				if !wk.Settings().Users[u].Disabled && wk.Member(c.p, AsUser(u)).In() {
					them = append(them, u)
				}
			}
			if got := wk.PlaceSeers(c.p); !slices.Equal(got, them) {
				t.Errorf("users %v, %s: PlaceSeers %v, in it %v", users, c.name, got, them)
			}
			for _, to := range memberPlaces {
				var lost []string
				for _, u := range them {
					if !wk.Member(to.p, AsUser(u)).In() {
						lost = append(lost, u)
					}
				}
				if got := wk.Losers(c.p, to.p); !slices.Equal(got, lost) {
					t.Errorf("users %v, %s to %s: Losers %v, want %v", users, c.name, to.name, got, lost)
				}
			}
			if c.p.ForMembers() {
				if got := wk.ListMembers(ListInfo{Name: "l", Owner: taskmodel.SpaceOwner(c.name)}); !slices.Equal(got, wk.PlaceSeers(wk.OwnerPlace(taskmodel.SpaceOwner(c.name)))) {
					t.Errorf("users %v, %s: ListMembers %v", users, c.name, got)
				}
			}
		}
		if got := wk.ListMembers(ListInfo{Name: "l"}); got != nil {
			t.Errorf("users %v: a shared list's members %v, want none (it is everyone's)", users, got)
		}
		if got := wk.ListMembers(ListInfo{Name: "l", Owner: "alice"}); got != nil {
			t.Errorf("users %v: a private list's members %v, want none", users, got)
		}
	}
	// The people, spelled out once.
	wk := membersWiki(t)
	for name, want := range map[string]string{"everyone": "alice bob dana vera", "alice": "alice", "carol": "", "dev": "alice",
		"product": "alice bob", "design": "bob", "ops": "alice vera", "old": "", "noone": "", "unnamed": ""} {
		for _, c := range memberPlaces {
			if got := strings.Join(wk.PlaceSeers(c.p), " "); c.name == name && got != want {
				t.Errorf("the people of %s: %q, want %q", name, got, want)
			}
		}
	}
	if got := strings.Join(wk.Losers(Place{Kind: place.OfSpace, Name: "product"}, Place{Kind: place.OfSpace, Name: "dev"}), " "); got != "bob" {
		t.Errorf("who loses a page moved from product to dev: %q, want bob", got)
	}
}

// within is not member's question: it goes by how groups are made, not by
// who is in them now, and a connection's limits don't enter it.
func TestWithinGoesByHowGroupsAreMade(t *testing.T) {
	t.Parallel()
	wk := membersWiki(t)
	// ops and old have the same people as far as alice's connection with no
	// group goes (none), and dev's people are all in product: only the last
	// is within.
	dev, product, ops, old, alices := Place{Kind: place.OfSpace, Name: "dev"}, Place{Kind: place.OfSpace, Name: "product"}, Place{Kind: place.OfSpace, Name: "ops"}, Place{Kind: place.OfSpace, Name: "old"}, Place{Kind: place.OfUser, Name: "alice"}
	if !wk.Within(dev, product) || wk.Within(product, dev) || wk.Within(ops, old) || wk.Within(old, ops) {
		t.Error("between groups, within goes by what includes what")
	}
	// A group of the same people as another is another: make ops' people dev's.
	wk.Settings().Users["vera"].Groups = nil
	wk.Settings().Users["alice"].Groups = []string{"dev", "ops"}
	wk.Settings().JoinGroups()
	if !slices.Equal(wk.PlaceSeers(dev), wk.PlaceSeers(ops)) || len(wk.PlaceSeers(dev)) == 0 {
		t.Fatalf("dev's people %v, ops' %v: meant to be the same", wk.PlaceSeers(dev), wk.PlaceSeers(ops))
	}
	if wk.Within(dev, ops) || wk.Within(ops, dev) {
		t.Error("two groups of the same people are within each other")
	}
	// A user's place is within a group's while the user is in the group,
	// whatever a connection of theirs was given.
	if !wk.Within(alices, dev) || !wk.Within(alices, product) || wk.Within(alices, Place{Kind: place.OfSpace, Name: "design"}) || wk.Within(alices, Place{Kind: place.OfUser, Name: "bob"}) {
		t.Error("a user's place within the groups they are in")
	}
	if !wk.Within(alices, place.Everyone()) || !wk.Within(dev, place.Everyone()) || wk.Within(place.Everyone(), dev) || wk.Within((Place{}), dev) {
		t.Error("everyone's is the widest; nothing is within a place but itself, what is part of it and a member's own")
	}
}

// Who sees a task is in the place of its files: before there is a task,
// who put the first file there, if their private place is there for them.
func TestWhoSeesATaskIsInItsFilesPlace(t *testing.T) {
	t.Parallel()
	wk := membersWiki(t)
	devList, err := wk.CreateListOp(AsUser("alice"), "devwork", false, false, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	shared, private, devs := newTestTask(t, wk, "alice", "Shared", false), newTestTask(t, wk, "alice", "Hers", true), newTestTask(t, wk, "alice", "Dev's", false, "list", devList)
	const unsaved = "0a1b2c3d-0000-4000-8000-00000000abcd"
	if !wk.ClaimUnsaved(AsUser("alice"), unsaved) {
		t.Fatal("no claim")
	}
	alice := AsUser("alice")
	for _, c := range []struct {
		name string
		user Asker
		in   string // the tasks whose files' place they are in
	}{
		{"alice", alice, "shared private devs unsaved"},
		{"bob", AsUser("bob"), "shared"},
		{"carol, disabled", AsUser("carol"), ""},
		{"a visitor", AsUser(store.Visitor), ""},
		{"alice's, without her private place", Asker{Name: "alice", NoPrivate: true}, "shared devs"},
		{"alice's, with no group", alice.WithSpaces([]string{"main"}), "shared private unsaved"},
	} {
		var got []string
		for _, f := range []struct{ name, id string }{{"shared", shared.ID}, {"private", private.ID}, {"devs", devs.ID}, {"unsaved", unsaved}} {
			p := place.PlaceOfTask(f.id)
			if wk.Member(p, c.user).In() != wk.SeesTaskFiles(c.user, f.id) || wk.Sees(p, c.user) != wk.SeesTaskFiles(c.user, f.id) || wk.Own(p, c.user) || wk.Theirs(p, c.user) {
				t.Errorf("%s, the files of %s: member, sees and SeesTaskFiles differ, or it is their own", c.name, f.name)
			}
			if wk.Member(p, c.user).In() {
				got = append(got, f.name)
			}
		}
		if strings.Join(got, " ") != c.in {
			t.Errorf("%s is in the files' place of %q, want %q", c.name, got, c.in)
		}
	}
}
