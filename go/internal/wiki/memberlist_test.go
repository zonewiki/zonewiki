package wiki

import (
	"slices"
	"testing"
)

// kindMember: who is in a place, said by the place's kind, as member said it
// before it read the place's member list: the oracle the list is held to.
func kindMember(wk *Wiki, p Place, user Asker) bool {
	switch p.Kind {
	case OfEveryone:
		return true
	case OfUser:
		return p.Name == user.Name && user.HasPrivate()
	case OfGroup:
		return user.HasGroup(p.Name) && wk.Settings().MemberOf(user.Name, p.Name)
	case ofTask:
		return wk.seesTaskFiles(user, p.Name)
	}
	return false
}

// kindWithin: whether every reader of p sees q, said by the places' kinds,
// as Within said it before it read the member lists: the oracle for those.
func kindWithin(wk *Wiki, p, q Place) bool {
	switch {
	case q.Kind == OfEveryone:
		return true
	case p.Kind == OfUser:
		return q == p || q.Kind == OfGroup && wk.Settings().MemberOf(p.Name, q.Name)
	case p.Kind == OfGroup:
		return q.Kind == OfGroup && (q.Name == p.Name || wk.Settings().groupIn(p.Name, q.Name))
	}
	return false
}

// oddPlaces: places PlaceOf doesn't give but member and Within answer for
// all the same: a user's and a group's place of a name the other has too
// (dev, alice), of an empty name, of the visitor, of a user or group there
// isn't, of a name in another case, and a place of a kind there isn't.
var oddPlaces = []Place{
	{OfUser, "dev"}, {OfGroup, "alice"}, {OfUser, ""}, {OfUser, Visitor}, {OfGroup, ""},
	{OfUser, "stranger"}, {OfGroup, "nosuch"}, {OfUser, "Alice"}, {OfGroup, "Dev"},
	{PlaceKind(99), "alice"}, {Kind: PlaceKind(99)},
}

// listWikis: the wikis the member lists are asked in, by a name: membersWiki
// (groups made of groups, a group nobody is in, an admin, a viewer, a
// disabled user), the same made public (whoever isn't signed in is a
// visitor), one where users and groups share names (the user dev in the
// group alice, alice in dev, alice part of product), and a wiki without
// users. Each with the places to ask: a place of every kind
// (memberPlaces), oddPlaces, and the files of tasks of each kind, and of a
// task that isn't there.
func listWikis(t *testing.T) map[string]listWiki {
	t.Helper()
	places := func(tasks ...string) []Place {
		var out []Place
		for _, c := range memberPlaces {
			out = append(out, c.p)
		}
		out = append(out, oddPlaces...)
		for _, id := range append(tasks, "0a1b2c3d-0000-4000-8000-00000000abcd", "not a task") {
			out = append(out, PlaceOfTask(id))
		}
		return out
	}
	out := map[string]listWiki{}
	for _, public := range []bool{false, true} {
		wk := membersWiki(t)
		name := "with users"
		if public {
			wk.Cfg.Public, name = PublicView, "public"
		}
		devList, err := wk.CreateListOp(AsUser("alice"), "devwork", false, false, "dev", "")
		if err != nil {
			t.Fatal(err)
		}
		shared, private := newTestTask(t, wk, "alice", "Shared", false), newTestTask(t, wk, "alice", "Hers", true)
		devs := newTestTask(t, wk, "alice", "Dev's", false, "list", devList)
		out[name] = listWiki{wk, places(shared.ID, private.ID, devs.ID)}
	}
	shared := testWiki(t, nil)
	withGroups(t, shared, map[string][]string{"product": {"alice"}}, "alice:dev", "dev:alice", "bob:alice,dev")
	out["names shared"] = listWiki{shared, places()}
	wk := testWiki(t, nil)
	out["without users"] = listWiki{wk, places(newTestTask(t, wk, "", "Shared", false).ID)}
	return out
}

// listWiki: a wiki and the places to ask in it.
type listWiki struct {
	wk     *Wiki
	places []Place
}

// Each kind of place has its member list: everyone's everyone; a user's
// that user; a group's the group, whoever is in it (nobody, too); no one's,
// and a place of a kind there isn't, none; a task's files none of their own.
func TestEachPlaceHasItsMemberList(t *testing.T) {
	for _, c := range []struct {
		p    Place
		list []memberEntry
		ok   bool
	}{
		{Everyone(), []memberEntry{{anyone, ""}}, true},
		{Place{OfUser, "alice"}, []memberEntry{{aUser, "alice"}}, true},
		{Place{OfGroup, "dev"}, []memberEntry{{aGroup, "dev"}}, true},
		{Place{OfGroup, "product"}, []memberEntry{{aGroup, "product"}}, true},
		{Place{OfGroup, "old"}, []memberEntry{{aGroup, "old"}}, true},
		{Place{Kind: OfNoOne}, nil, true},
		{Place{PlaceKind(99), "alice"}, nil, true},
		{Place{}, nil, true},
		{PlaceOfTask("0a1b2c3d-0000-4000-8000-00000000abcd"), nil, false},
	} {
		if list, ok := c.p.members(); !slices.Equal(list, c.list) || ok != c.ok {
			t.Errorf("%+v: members %v, %v, want %v, %v", c.p, list, ok, c.list, c.ok)
		}
	}
}

// member, which reads the member list, answers every asker for every place
// as the kinds did: with users, in a public wiki and without users; for a
// member by name and by way of a group, who isn't one, a disabled user, a
// viewer, an admin, a visitor, the asker without a name and Zonewiki's
// every reader, and connections given less each way.
func TestMemberListsAnswerAsTheKindsDid(t *testing.T) {
	askers := memberAskers()
	askers["dana's, that only reads, without her own"] = Asker{Name: "dana", ReadOnly: true, NoPrivate: true}
	askers["bob's, with design alone"] = AsUser("bob").WithGroups([]string{"design"})
	askers["dev, named as a group"] = AsUser("dev")
	askers["dev's, with alice alone"] = AsUser("dev").WithGroups([]string{"alice"})
	askers["Alice, in another case"] = AsUser("Alice")
	for wikiName, w := range listWikis(t) {
		for name, user := range askers {
			for _, p := range w.places {
				if got, want := p.member(w.wk, user).in(), kindMember(w.wk, p, user); got != want {
					t.Errorf("%s, %s at %+v: member %v, the kinds said %v", wikiName, name, p, got, want)
				}
			}
		}
	}
}

// Within, which reads the member lists, answers for every pair of places as
// the kinds did: no one's and a task's files within everyone's alone, and
// nothing within them; a user's within a group's they are in (carol's,
// disabled, in none), a group's within itself and what is made of it.
func TestWithinOfMemberListsIsAsTheKindsSaid(t *testing.T) {
	for wikiName, w := range listWikis(t) {
		for _, p := range w.places {
			for _, q := range w.places {
				if got, want := p.Within(w.wk, q), kindWithin(w.wk, p, q); got != want {
					t.Errorf("%s: %+v within %+v: %v, the kinds said %v", wikiName, p, q, got, want)
				}
			}
		}
	}
}

// An entry of no kind (the zero value, or a kind there isn't) is closed: it
// takes in no asker and covers no entry, and only everyone covers it.
func TestAnEntryOfNoKindIsClosed(t *testing.T) {
	wk := membersWiki(t)
	entries := []memberEntry{{anyone, ""}, {aUser, "alice"}, {aUser, ""}, {aGroup, "dev"}, {aGroup, "product"}, {}, {entryKind(99), "alice"}}
	for _, e := range []memberEntry{{}, {noEntry, "alice"}, {entryKind(99), ""}, {entryKind(99), "dev"}} {
		for name, user := range memberAskers() {
			if e.takesIn(wk, user) {
				t.Errorf("%+v takes in %s", e, name)
			}
		}
		for _, inner := range entries {
			if e.covers(wk, inner) {
				t.Errorf("%+v covers %+v", e, inner)
			}
		}
		for _, outer := range entries {
			if got := outer.covers(wk, e); got != (outer.who == anyone) {
				t.Errorf("%+v covers %+v: %v", outer, e, got)
			}
		}
	}
}
