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

// listWikis: the wikis the member lists are asked in, by a name: membersWiki
// (groups made of groups, a group nobody is in, an admin, a viewer, a
// disabled user), the same made public (whoever isn't signed in is a
// visitor), and a wiki without users. Each with the places to ask: a place
// of every kind (memberPlaces) and the files of tasks of each kind, and of
// a task that isn't there.
func listWikis(t *testing.T) map[string]listWiki {
	t.Helper()
	places := func(tasks ...string) []Place {
		var out []Place
		for _, c := range memberPlaces {
			out = append(out, c.p)
		}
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
	wk := testWiki(t, nil)
	out["without users"] = listWiki{wk, places(newTestTask(t, wk, "", "Shared", false).ID)}
	return out
}

// listWiki: a wiki and the places to ask in it.
type listWiki struct {
	wk     *Wiki
	places []Place
}

// Each kind of place has its member list: everyone's everyone, who writes;
// a user's that user, who owns; a group's the group, who writes, whoever is
// in it (nobody, too); no one's none; a task's files none of their own.
func TestEachPlaceHasItsMemberList(t *testing.T) {
	for _, c := range []struct {
		p    Place
		list []memberEntry
		ok   bool
	}{
		{Everyone(), []memberEntry{{anyone, "", roleWrites}}, true},
		{Place{OfUser, "alice"}, []memberEntry{{aUser, "alice", roleOwns}}, true},
		{Place{OfGroup, "dev"}, []memberEntry{{aGroup, "dev", roleWrites}}, true},
		{Place{OfGroup, "product"}, []memberEntry{{aGroup, "product", roleWrites}}, true},
		{Place{OfGroup, "old"}, []memberEntry{{aGroup, "old", roleWrites}}, true},
		{Place{Kind: OfNoOne}, nil, true},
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
