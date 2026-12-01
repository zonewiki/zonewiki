package main

import (
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// membersWiki: a wiki whose users are in groups every way there is: alice
// in two (dev, ops) and, as dev is part of it, in product; bob in design
// and so in product; carol in dev but disabled; dana an admin in none; vera
// a viewer in ops; and the group old, which nobody is in.
func membersWiki(t *testing.T) *Wiki {
	t.Helper()
	wk := testWiki(t, nil)
	withGroups(t, wk, map[string][]string{"product": {"dev", "design"}, "old": {}}, "alice:dev,ops", "bob:design", "carol:dev", "dana", "vera:ops")
	wk.settings().Users["dana"].Role = roleAdmin
	wk.settings().Users["vera"].Role = roleViewer
	wk.settings().Users["carol"].Disabled = true
	return wk
}

// memberPlaces: a place of every kind (but a task's files, which
// TestWhoSeesATaskIsInItsFilesPlace asks), by a name for the tables.
var memberPlaces = []struct {
	name string
	p    place
}{
	{"everyone", everyone()},
	{"alice", place{ofUser, "alice"}},
	{"bob", place{ofUser, "bob"}},
	{"carol", place{ofUser, "carol"}},
	{"dev", place{ofGroup, "dev"}},
	{"product", place{ofGroup, "product"}},
	{"design", place{ofGroup, "design"}},
	{"ops", place{ofGroup, "ops"}},
	{"old", place{ofGroup, "old"}},
	{"noone", place{kind: ofNoOne}},
	{"unnamed", place{}},
}

// memberAskers: every kind of asker: the users by their roles, who is no
// user, and connections of alice given less each way.
func memberAskers() map[string]asker {
	alice := asUser("alice")
	return map[string]asker{
		"alice, an editor":                    alice,
		"bob, an editor":                      asUser("bob"),
		"dana, an admin":                      asUser("dana"),
		"vera, a viewer":                      asUser("vera"),
		"carol, disabled":                     asUser("carol"),
		"a visitor":                           asUser(visitor),
		"no one":                              {},
		"no user of the wiki":                 asUser("stranger"),
		"alice's, without her private place":  {Name: "alice", NoPrivate: true},
		"alice's, with dev alone":             alice.WithGroups([]string{"dev"}),
		"alice's, with product alone":         alice.WithGroups([]string{"product"}),
		"alice's, with a group she isn't in":  alice.WithGroups([]string{"design", "ops"}),
		"alice's, with no group":              alice.WithGroups(nil),
		"alice's, with neither":               asker{Name: "alice", NoPrivate: true}.WithGroups(nil),
		"alice's, that only reads":            {Name: "alice", ReadOnly: true},
		"vera's, with no group":               asUser("vera").WithGroups(nil),
		"carol's, without her private place":  {Name: "carol", NoPrivate: true},
		"the task store's every reader":       taskfiles.Everyone,
		"alice's, read-only with ops, no own": asker{Name: "alice", ReadOnly: true, NoPrivate: true}.WithGroups([]string{"ops"}),
	}
}

// Who is in a place is one question, place.member: its answer for every
// kind of place and every kind of asker, with users and without.
func TestWhoIsInAPlace(t *testing.T) {
	in := func(wk *Wiki, user asker) string {
		var out []string
		for _, c := range memberPlaces {
			switch m := c.p.member(wk, user); {
			case m == asMember && m.in():
				out = append(out, c.name)
			case m != notIn || m.in():
				t.Errorf("%s for %+v: %v, in %v: neither in it nor not", c.name, user, m, m.in())
			}
		}
		return strings.Join(out, " ")
	}
	t.Run("with users", func(t *testing.T) {
		wk := membersWiki(t)
		want := map[string]string{
			"alice, an editor":    "everyone alice dev product ops",
			"bob, an editor":      "everyone bob product design",
			"dana, an admin":      "everyone", // an admin is in no group's place they aren't a member of, and in no one's private place
			"vera, a viewer":      "everyone ops",
			"carol, disabled":     "everyone carol", // in no group: the settings count no disabled user a member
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
			"carol's, without her private place":  "everyone",
			"the task store's every reader":       "everyone", // a member of nothing: it reads every owner's files by taskGroups, not by a place
			"alice's, read-only with ops, no own": "everyone ops",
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
		// No path leads to a user's or a group's place then (placeOf says
		// everyone's): asked all the same, a group's has no one in it and a
		// user's whoever bears the name.
		for name, user := range memberAskers() {
			want := "everyone"
			if slices.Contains([]string{"alice", "bob", "carol"}, user.Name) && user.HasPrivate() {
				want += " " + user.Name
			}
			if got := in(wk, user); got != want {
				t.Errorf("%s is in %q, want %q", name, got, want)
			}
		}
		if p := wk.placeOf("private/alice/diary"); !p.shared() || !p.member(wk, asker{}).in() {
			t.Error("a path in private/ without users: everyone's, with everyone in it")
		}
	})
}

// The questions the doors ask are member's answer, each for its own kind of
// place: sees, own, theirs, inGroup, the places and groups of an asker,
// their private place, a list and a task by their owner, what the task
// store is told, and a place's people.
func TestTheQuestionsOfAPlaceAgreeWithMember(t *testing.T) {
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
				p, in := c.p, c.p.member(wk, user).in()
				if p.sees(wk, user) != in {
					t.Errorf("users %v, %s at %s: sees %v, in it %v", users, name, c.name, p.sees(wk, user), in)
				}
				if got, want := p.own(wk, user), in && p.personal(); got != want {
					t.Errorf("users %v, %s at %s: own %v, want %v", users, name, c.name, got, want)
				}
				if got, want := p.theirs(wk, user), in && (p.personal() || p.forMembers()); got != want {
					t.Errorf("users %v, %s at %s: theirs %v, want %v", users, name, c.name, got, want)
				}
				if p.forMembers() {
					if wk.inGroup(user, c.name) != in {
						t.Errorf("users %v, %s: inGroup(%s) %v, in it %v", users, name, c.name, wk.inGroup(user, c.name), in)
					}
					if in {
						groups, folders = append(groups, c.name), append(folders, p.folder())
					}
				}
			}
			slices.Sort(groups)
			slices.Sort(folders)
			if got := wk.groupsFor(user); !slices.Equal(got, groups) {
				t.Errorf("users %v, %s: groupsFor %v, in %v", users, name, got, groups)
			}
			var got []string
			for _, p := range wk.groupPlaces(user) {
				got = append(got, p.folder())
			}
			if !slices.Equal(got, folders) {
				t.Errorf("users %v, %s: groupPlaces %v, in %v", users, name, got, folders)
			}
			// Their own private place: there is one, and they are in it.
			own := wk.privateFolder(user) != "" && place{ofUser, user.Name}.member(wk, user).in()
			if wk.hasPrivate(user) != own || wk.lacksPrivate(user) != (wk.privateFolder(user) != "" && !own) {
				t.Errorf("users %v, %s: hasPrivate %v, lacksPrivate %v, in their own %v", users, name, wk.hasPrivate(user), wk.lacksPrivate(user), own)
			}
			// The owners whose task files the store reads for them: the shared
			// ones, their own, their groups' (Zonewiki itself, as the store's
			// every reader, is told every group there is).
			want := []Owner{""}
			if user.Name == visitor {
				want = nil
			}
			if own {
				want = append(want, taskmodel.UserOwner(user.Name))
			}
			for _, g := range groups {
				want = append(want, taskmodel.GroupOwner(g))
			}
			if user.Name == taskfiles.Everyone.Name && users {
				want = []Owner{"", taskmodel.UserOwner(user.Name), "@design", "@dev", "@old", "@ops", "@product"}
			}
			if got := wk.taskFiles.Owners(user); !slices.Equal(got, want) {
				t.Errorf("users %v, %s: the store reads %q, want %q", users, name, got, want)
			}
			// A list and a task are seen by who is in their owner's place, but a visitor.
			for _, owner := range []Owner{"", "alice", "bob", "@dev", "@product", "@old", "@No Group"} {
				in := user.Name != visitor && wk.ownerPlace(owner).member(wk, user).in()
				if wk.canSeeList(user, ListInfo{Name: "l", Owner: owner}) != in || wk.canSeeTask(user, &Task{ID: "x", Owner: owner}) != in {
					t.Errorf("users %v, %s: the list and task of %q, in their place %v", users, name, owner, in)
				}
			}
		}
		// A place's people: the users who can sign in and are in it, asked as
		// themselves; losers, those of them not in the other place; a group's
		// list's members, its place's people.
		for _, c := range memberPlaces {
			var people []string
			for _, u := range sortedKeys(wk.settings().Users) {
				if !wk.settings().Users[u].Disabled && c.p.member(wk, asUser(u)).in() {
					people = append(people, u)
				}
			}
			if got := wk.placeSeers(c.p); !slices.Equal(got, people) {
				t.Errorf("users %v, %s: placeSeers %v, in it %v", users, c.name, got, people)
			}
			for _, to := range memberPlaces {
				var lost []string
				for _, u := range people {
					if !to.p.member(wk, asUser(u)).in() {
						lost = append(lost, u)
					}
				}
				if got := wk.losers(c.p, to.p); !slices.Equal(got, lost) {
					t.Errorf("users %v, %s to %s: losers %v, want %v", users, c.name, to.name, got, lost)
				}
			}
			if c.p.forMembers() {
				if got := wk.listMembers(ListInfo{Name: "l", Owner: taskmodel.GroupOwner(c.name)}); !slices.Equal(got, wk.placeSeers(wk.ownerPlace(taskmodel.GroupOwner(c.name)))) {
					t.Errorf("users %v, %s: listMembers %v", users, c.name, got)
				}
			}
		}
		if got := wk.listMembers(ListInfo{Name: "l"}); got != nil {
			t.Errorf("users %v: a shared list's members %v, want none (it is everyone's)", users, got)
		}
		if got := wk.listMembers(ListInfo{Name: "l", Owner: "alice"}); got != nil {
			t.Errorf("users %v: a private list's members %v, want none", users, got)
		}
	}
	// The people, spelled out once.
	wk := membersWiki(t)
	for name, want := range map[string]string{"everyone": "alice bob dana vera", "alice": "alice", "carol": "", "dev": "alice",
		"product": "alice bob", "design": "bob", "ops": "alice vera", "old": "", "noone": "", "unnamed": ""} {
		for _, c := range memberPlaces {
			if got := strings.Join(wk.placeSeers(c.p), " "); c.name == name && got != want {
				t.Errorf("the people of %s: %q, want %q", name, got, want)
			}
		}
	}
	if got := strings.Join(wk.losers(place{ofGroup, "product"}, place{ofGroup, "dev"}), " "); got != "bob" {
		t.Errorf("who loses a page moved from product to dev: %q, want bob", got)
	}
}

// within is not member's question: it goes by how groups are made, not by
// who is in them now, and a connection's limits don't enter it.
func TestWithinGoesByHowGroupsAreMade(t *testing.T) {
	wk := membersWiki(t)
	// ops and old have the same people as far as alice's connection with no
	// group goes (none), and dev's people are all in product: only the last
	// is within.
	dev, product, ops, old, alices := place{ofGroup, "dev"}, place{ofGroup, "product"}, place{ofGroup, "ops"}, place{ofGroup, "old"}, place{ofUser, "alice"}
	if !dev.within(wk, product) || product.within(wk, dev) || ops.within(wk, old) || old.within(wk, ops) {
		t.Error("between groups, within goes by what includes what")
	}
	// A group of the same people as another is another: make ops' people dev's.
	wk.settings().Users["vera"].Groups = nil
	wk.settings().Users["alice"].Groups = []string{"dev", "ops"}
	wk.settings().joinGroups()
	if !slices.Equal(wk.placeSeers(dev), wk.placeSeers(ops)) || len(wk.placeSeers(dev)) == 0 {
		t.Fatalf("dev's people %v, ops' %v: meant to be the same", wk.placeSeers(dev), wk.placeSeers(ops))
	}
	if dev.within(wk, ops) || ops.within(wk, dev) {
		t.Error("two groups of the same people are within each other")
	}
	// A user's place is within a group's while the user is in the group,
	// whatever a connection of theirs was given.
	if !alices.within(wk, dev) || !alices.within(wk, product) || alices.within(wk, place{ofGroup, "design"}) || alices.within(wk, place{ofUser, "bob"}) {
		t.Error("a user's place within the groups they are in")
	}
	if !alices.within(wk, everyone()) || !dev.within(wk, everyone()) || everyone().within(wk, dev) || (place{}).within(wk, dev) {
		t.Error("everyone's is the widest; nothing is within a place but itself, what is part of it and a member's own")
	}
}

// Who sees a task is in the place of its files: before there is a task,
// who put the first file there, if their private place is there for them.
func TestWhoSeesATaskIsInItsFilesPlace(t *testing.T) {
	wk := membersWiki(t)
	devList, err := wk.createListOp(asUser("alice"), "devwork", false, false, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	shared, private, devs := newTestTask(t, wk, "alice", "Shared", false), newTestTask(t, wk, "alice", "Hers", true), newTestTask(t, wk, "alice", "Dev's", false, "list", devList)
	const unsaved = "0a1b2c3d-0000-4000-8000-00000000abcd"
	if !wk.claimUnsaved(asUser("alice"), unsaved) {
		t.Fatal("no claim")
	}
	alice := asUser("alice")
	for _, c := range []struct {
		name string
		user asker
		in   string // the tasks whose files' place they are in
	}{
		{"alice", alice, "shared private devs unsaved"},
		{"bob", asUser("bob"), "shared"},
		{"carol, disabled", asUser("carol"), ""},
		{"a visitor", asUser(visitor), ""},
		{"alice's, without her private place", asker{Name: "alice", NoPrivate: true}, "shared devs"},
		{"alice's, with no group", alice.WithGroups(nil), "shared private unsaved"},
	} {
		var got []string
		for _, f := range []struct{ name, id string }{{"shared", shared.ID}, {"private", private.ID}, {"devs", devs.ID}, {"unsaved", unsaved}} {
			p := taskPlace(f.id)
			if p.member(wk, c.user).in() != wk.seesTaskFiles(c.user, f.id) || p.sees(wk, c.user) != wk.seesTaskFiles(c.user, f.id) || p.own(wk, c.user) || p.theirs(wk, c.user) {
				t.Errorf("%s, the files of %s: member, sees and seesTaskFiles differ, or it is their own", c.name, f.name)
			}
			if p.member(wk, c.user).in() {
				got = append(got, f.name)
			}
		}
		if strings.Join(got, " ") != c.in {
			t.Errorf("%s is in the files' place of %q, want %q", c.name, got, c.in)
		}
	}
}
