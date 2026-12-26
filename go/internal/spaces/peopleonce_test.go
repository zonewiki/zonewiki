package spaces

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/news"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// Who is in what is worked out once per settings (Settings.people): these
// tests hold its answers to the ones worked out anew on every call, as
// Zonewiki did before (the naive functions below, kept for that), over
// generated settings, and right after each kind of change.

// naiveUsersWhere: the users who can sign in of whom in says yes, A–Z,
// the users sorted and asked anew.
func naiveUsersWhere(s *people.Settings, in func(name string) bool) []string {
	var out []string
	for _, name := range tasksyntax.SortedKeys(s.Users) {
		if !s.Users[name].Disabled && in(name) {
			out = append(out, name)
		}
	}
	return out
}

// naivePlaceSeers: PlaceSeers worked out anew.
func naivePlaceSeers(wk *spacesTestWiki, p place.Place) []string {
	s := wk.Settings()
	list, ok := s.MembersIn(p)
	if !ok {
		return naiveUsersWhere(s, func(name string) bool { return wk.Sees(p, access.AsUser(name)) })
	}
	return naiveUsersWhere(s, func(name string) bool { return list.UserIn(s, name) })
}

// naiveGroupMembers: GroupMembers worked out anew.
func naiveGroupMembers(s *people.Settings, group string) []string {
	var out []string
	for _, name := range tasksyntax.SortedKeys(s.Users) {
		if s.MemberOf(name, group) {
			out = append(out, name)
		}
	}
	return out
}

// naiveListMembers: ListMembers worked out anew.
func naiveListMembers(wk *spacesTestWiki, l tasksyntax.ListInfo) []string {
	if l.Group() == "" {
		return nil
	}
	return naivePlaceSeers(wk, wk.OwnerPlace(l.Owner))
}

// naiveLosers: Losers worked out anew, a place asked for each name.
func naiveLosers(wk *spacesTestWiki, from, to place.Place) []string {
	var out []string
	for _, name := range naivePlaceSeers(wk, from) {
		if !wk.Sees(to, access.AsUser(name)) {
			out = append(out, name)
		}
	}
	return out
}

// peopleUsers: the users peopleWiki may make, A–Z.
var peopleUsers = []string{"alice", "bob", "carol", "dana", "erin", "frank", "gus", "hana", "ivan", "jo",
	"kim", "lea", "max", "nia", "oli", "pia", "quin", "rosa", "sam", "tia"}

// peopleLeaves: the groups peopleWiki's users are named in.
var peopleLeaves = []string{"dev", "ops", "design", "sales", "legal", "qa"}

// peopleWiki: a wiki of generated settings, the same for a seed: users of
// every role, some disabled, some waiting for approval, each in up to two
// groups; groups of groups (eng of dev and qa, biz of sales and legal, all
// of eng, biz and design, void of hollow, which nobody is in), owners who
// are in no group they own, a group nobody is in; a main space narrowed to all and a user; made spaces
// naming users, groups, a group there is none of, everyone and admins,
// as writers and owners; a space whose file can't be read and an ended
// one; and pages in the main space, in spaces and in a personal space.
func peopleWiki(t *testing.T, seed uint64) *spacesTestWiki {
	t.Helper()
	r := rand.New(rand.NewPCG(seed, 7))
	hash := people.HashPassword("pw")
	pick := func(from []string) string { return from[r.IntN(len(from))] }
	var b strings.Builder
	for _, n := range peopleUsers {
		fmt.Fprintf(&b, "[user %s]\npassword = %s\n", n, hash)
		switch r.IntN(10) {
		case 0, 1:
			b.WriteString("role = admin\n")
		case 2, 3:
			b.WriteString("role = viewer\n")
		}
		switch r.IntN(10) {
		case 0:
			b.WriteString("disabled = yes\n")
		case 1:
			b.WriteString("pending = yes\n")
		}
		var groups []string
		for range r.IntN(3) {
			groups = append(groups, pick(peopleLeaves))
		}
		if len(groups) > 0 {
			fmt.Fprintf(&b, "groups = %s\n", strings.Join(groups, ", "))
		}
	}
	fmt.Fprintf(&b, "[group eng]\nincludes = dev, qa\nowners = %s\n[group biz]\nincludes = sales, legal\n"+
		"[group all]\nincludes = eng, biz, design\n[group empty]\nowners = %s\n[group void]\nincludes = hollow\n", pick(peopleUsers), pick(peopleUsers))
	wk, _ := spacesConfig(t, b.String())
	spacesWriteSpace(t, wk, place.MainSpaceFile, "members = @all:writes, admins:owns, "+pick(peopleUsers)+":writes\n")
	who := append(slices.Clone(peopleUsers), "@dev", "@ops", "@design", "@sales", "@legal", "@qa", "@eng", "@biz", "@all", "@empty",
		"@void", "@hollow", "@ghost", "everyone", "admins")
	for i := range 8 {
		var entries []string
		for range 1 + r.IntN(4) {
			role := "writes"
			if r.IntN(3) == 0 {
				role = "owns"
			}
			if w := pick(who); w != "everyone" || role == "writes" {
				entries = append(entries, w+":"+role)
			}
		}
		spacesWriteSpace(t, wk, fmt.Sprintf("s%d", i), "members = "+strings.Join(entries, ", ")+"\n")
	}
	spacesWriteSpace(t, wk, "broken", "members = @dev:writes, alice:owns\nbogus = 1\n")
	spacesWriteSpace(t, wk, "gone", "members = @dev:writes, alice:owns\nended = yes\n")
	for _, slug := range []string{"index", layouttest.Space("s0", "index"), layouttest.Space("s1", "notes"), layouttest.Own("alice", "mine")} {
		p := filepath.Join(wk.Cfg.Data, slug+".md")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("# Page\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return wk
}

// peoplePlaces: every place there is under the settings in effect, and
// some that are no one's: the main space, the wiki's guide, each user's
// own, one of a user there is none of, each space with a file, one
// without, no one's, unnamed.
func peoplePlaces(wk *spacesTestWiki) []place.Place {
	s := wk.Settings()
	places := []place.Place{place.Everyone(), {Kind: place.OfGuide}, {Kind: place.OfUser, Name: "nobody"}, access.SpacePlace("nosuch"), {Kind: place.OfNoOne}, {}}
	for _, n := range tasksyntax.SortedKeys(s.Users) {
		places = append(places, place.Place{Kind: place.OfUser, Name: n})
	}
	for _, n := range s.Spaces().Names() {
		places = append(places, access.SpacePlace(n))
	}
	return places
}

// peopleAskers: each user as themselves, a visitor, Zonewiki itself, who
// is no user, and connections of each given less: no personal space, the
// main space alone.
func peopleAskers(wk *spacesTestWiki) []access.Asker {
	out := []access.Asker{access.AsUser(store.Visitor), {}, access.AsUser("stranger")}
	for _, n := range tasksyntax.SortedKeys(wk.Settings().Users) {
		out = append(out, access.AsUser(n), access.Asker{Name: n, NoPrivate: true}, access.AsUser(n).WithSpaces([]string{"main"}))
	}
	return out
}

// peopleAnswers: everything Zonewiki answers about who is in what, over
// every place and asker (peoplePlaces, peopleAskers), written out: who
// sees, writes, finds and owns each place; each place's people; who loses
// a page moved from each to each; each group's list's members; each
// group's people; whom each user can tell about each page; the Spaces
// page's rows for each user, and every space for each admin. naive: as
// worked out anew on every call (the naive functions).
func peopleAnswers(wk *spacesTestWiki, naive bool) string {
	s := wk.Settings()
	var b strings.Builder
	places, askers := peoplePlaces(wk), peopleAskers(wk)
	for _, p := range places {
		seers := wk.PlaceSeers(p)
		if naive {
			seers = naivePlaceSeers(wk, p)
		}
		fmt.Fprintf(&b, "%v people %q\n", p, seers)
		for _, a := range askers {
			fmt.Fprintf(&b, "%v %+v sees %t writes %t finds %t owns %t\n", p, a, wk.Sees(p, a), wk.Writes(p, a), wk.Finds(p, a), wk.OwnedBy(p, a))
		}
		for _, q := range places {
			lost := wk.Losers(p, q)
			if naive {
				lost = naiveLosers(wk, p, q)
			}
			fmt.Fprintf(&b, "%v to %v loses %q\n", p, q, lost)
		}
	}
	for _, n := range append(s.Spaces().Names(), "nosuch") {
		l := tasksyntax.ListInfo{Name: "l", Owner: taskmodel.SpaceOwner(n)}
		members := wk.ListMembers(l)
		if naive {
			members = naiveListMembers(wk, l)
		}
		fmt.Fprintf(&b, "list of %s %q\n", n, members)
	}
	for _, g := range append(access.KnownGroups(s), "ghost") {
		members := s.GroupMembers(g)
		if naive {
			members = naiveGroupMembers(s, g)
		}
		fmt.Fprintf(&b, "group %s %q\n", g, members)
	}
	// One request, asked as each user in turn: the pages, whose counts are
	// everyone's, are listed once for all of them (Req.PagesApart).
	rq := &shared.Req{}
	var pages pageCounts // the naive side's, of a listing no user asked for
	if naive {
		pages = wk.spacePages(nil)
	}
	for _, n := range tasksyntax.SortedKeys(s.Users) {
		for _, slug := range []string{"index", layouttest.Space("s0", "index"), layouttest.Space("s1", "notes"), layouttest.Own("alice", "mine")} {
			names, groups := wk.Tellables(access.AsUser(n), slug)
			if naive {
				names, groups = naiveTellables(wk, access.AsUser(n), slug)
			}
			fmt.Fprintf(&b, "%s tells of %s %q %q\n", n, slug, names, groups)
		}
		rq.User = access.AsUser(n)
		rows, every, ended := wk.SpacesOf(rq), wk.EverySpace(rq), wk.EndedSpaces(rq)
		if naive {
			rows, every, ended = naiveSpacesOf(wk, rq.User, pages), naiveEverySpace(wk, rq.User, pages, false), naiveEndedSpaces(wk, rq.User, pages)
		}
		fmt.Fprintf(&b, "%s spaces %+v\nevery space %+v\nended %+v\n", n, rows, every, ended)
	}
	return b.String()
}

// naiveTellables: Tellables worked out anew, MentionableOn's people too.
func naiveTellables(wk *spacesTestWiki, user access.Asker, slug string) (names []string, groups []news.TellGroup) {
	s := wk.Settings()
	if s.Users == nil || user.Name == "" || user.Name == store.Visitor || !wk.CanSee(user, slug) {
		return nil, nil
	}
	names = slices.DeleteFunc(naivePlaceSeers(wk, wk.PlaceOf(slug)), func(name string) bool { return !s.CanBeTold(name) || name == user.Name })
	if len(names) == 0 {
		return nil, nil
	}
	for _, g := range wk.SpacesFor(user) {
		p, _ := wk.PlaceAt(place.SpaceFolder(g))
		seers := naivePlaceSeers(wk, p)
		var who []string
		for _, name := range names {
			if slices.Contains(seers, name) {
				who = append(who, name)
			}
		}
		if len(who) > 0 {
			groups = append(groups, news.TellGroup{Name: g, Who: who})
		}
	}
	return names, groups
}

// naiveSpacesOf, naiveEverySpace, naiveEndedSpaces: SpacesOf, EverySpace
// (ended: the ended ones instead) and EndedSpaces, their rows worked out
// anew (naiveSpaceShown), pages the pages counted.
func naiveSpacesOf(wk *spacesTestWiki, user access.Asker, pages pageCounts) []SpaceShown {
	var out []SpaceShown
	if wk.Sees(place.Everyone(), user) {
		if sp, ok := naiveSpaceShown(wk, user, place.MainSpaceFile, pages); ok {
			out = append(out, sp)
		}
	}
	for _, p := range wk.SpacePlaces(user) {
		if sp, ok := naiveSpaceShown(wk, user, p.Name, pages); ok {
			out = append(out, sp)
		}
	}
	return out
}

func naiveEverySpace(wk *spacesTestWiki, user access.Asker, pages pageCounts, ended bool) []SpaceShown {
	if !wk.Settings().IsAdmin(user.Name) {
		return nil
	}
	var out []SpaceShown
	for _, name := range append([]string{place.MainSpaceFile}, wk.SpaceNames()...) {
		if sp, ok := naiveSpaceShown(wk, user, name, pages); ok && sp.Ended == ended {
			out = append(out, sp)
		}
	}
	return out
}

func naiveEndedSpaces(wk *spacesTestWiki, user access.Asker, pages pageCounts) []SpaceShown {
	if wk.Settings().IsAdmin(user.Name) {
		return naiveEverySpace(wk, user, pages, true)
	}
	var out []SpaceShown
	for _, name := range wk.SpaceNames() {
		if sp, ok := naiveSpaceShown(wk, user, name, pages); ok && sp.Ended && (sp.In || sp.Restores) {
			out = append(out, sp)
		}
	}
	return out
}

// naiveSpaceShown: spaceShown worked out anew: the names an entry may
// name and the people its list would take in, for each space.
func naiveSpaceShown(wk *spacesTestWiki, user access.Asker, name string, pages pageCounts) (SpaceShown, bool) {
	sp, ok := wk.spaceOf(name)
	p, placed := managedPlace(name)
	if !ok || !placed {
		return SpaceShown{}, false
	}
	v := SpaceShown{Space: sp, People: naivePlaceSeers(wk, p), Owns: wk.OwnedBy(p, user), In: wk.Sees(p, user), Writes: wk.Writes(p, user),
		Manages: wk.ManagesSpace(user, name), Lists: wk.OwnsSpace(user, name), Pages: pages.of[name], Restores: sp.Ended && wk.RestoresSpace(user, name)}
	s := wk.Settings()
	named := map[string]bool{}
	for n := range s.Users {
		named[n] = n != place.EveryoneEntry && n != place.AdminsEntry
	}
	for _, g := range naiveKnownGroups(s) {
		named["@"+g] = true
	}
	for _, e := range sp.Entries {
		if e.Who != place.EveryoneEntry && e.Who != place.AdminsEntry && !named[e.Who] {
			v.NoOne = append(v.NoOne, e.Who)
		}
	}
	v.Main = name == place.MainSpaceFile
	if i := slices.IndexFunc(sp.Entries, func(e people.SpaceEntry) bool { return e.Who == user.Name }); i >= 0 && v.In && !sp.Ended {
		v.Leaves = sp.Entries[i].Role != people.SpaceOwns || keepsOwner(slices.Delete(slices.Clone(sp.Entries), i, i+1))
	}
	v.NoOwner = !sp.Ended && sp.Broken == ""
	l := people.ListOf(people.Space{Name: sp.Name, Entries: sp.Entries})
	for _, n := range naiveUsersWhere(s, func(n string) bool { return people.MembershipAs(l.RoleIn(s, n)).In() }) {
		if people.MembershipAs(l.RoleIn(s, n)).Owns() && !wk.IsViewer(s, n) {
			v.NoOwner = false
		}
	}
	return v, true
}

// naiveKnownGroups: KnownGroups as it was worked out, each group looked up
// in the list so far.
func naiveKnownGroups(s *people.Settings) []string {
	out := tasksyntax.SortedKeys(s.Includes)
	more := tasksyntax.SortedKeys(s.Owners)
	for _, u := range s.Users {
		more = append(more, u.In...)
	}
	for _, in := range s.Includes {
		more = append(more, in...)
	}
	for _, g := range more {
		if !slices.Contains(out, g) {
			out = append(out, g)
		}
	}
	slices.Sort(out)
	return out
}

// What is worked out once answers what is worked out anew, over settings
// generated with every kind of user, group, member list and place.
func TestWhoIsInWhatIsWorkedOutOnceAsAnew(t *testing.T) {
	t.Parallel()
	for seed := range uint64(6) {
		wk := peopleWiki(t, seed)
		got, want := peopleAnswers(wk, false), peopleAnswers(wk, true)
		if got != want {
			t.Errorf("seed %d: once and anew differ:\n%s", seed, firstDiff(got, want))
		}
		// Asked again, from what is kept: the same.
		if again := peopleAnswers(wk, false); again != got {
			t.Errorf("seed %d: asked again, the answers differ:\n%s", seed, firstDiff(again, got))
		}
	}
}

// firstDiff: the first line where got and want differ, with both.
func firstDiff(got, want string) string {
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := range min(len(g), len(w)) {
		if g[i] != w[i] {
			return fmt.Sprintf("line %d\n got: %s\nwant: %s", i+1, g[i], w[i])
		}
	}
	return fmt.Sprintf("%d lines, want %d", len(g), len(w))
}

// changeUser: the settings file's section of the user name changed by
// edit, as the Users tab changes it (ChangeSettings).
func changeUser(t *testing.T, wk *spacesTestWiki, edit func(f *settingsfile.File)) {
	t.Helper()
	if err := wk.ChangeSettings("", func(f *settingsfile.File) error { edit(f); return nil }); err != nil {
		t.Fatal(err)
	}
}

// A change of any kind is answered from the new data by the very next
// call, while others read: what was worked out for the settings before
// isn't asked again. Each kind checks what it changed too, so a change
// that changed nothing isn't taken for one answered right.
func TestWhoIsInWhatAnswersAChangeAtOnce(t *testing.T) {
	t.Parallel()
	sees := func(wk *spacesTestWiki, p place.Place, name string) bool {
		return slices.Contains(wk.PlaceSeers(p), name)
	}
	cases := []struct {
		name    string
		prepare func(t *testing.T, wk *spacesTestWiki) // done and asked before the change, where it needs one
		change  func(t *testing.T, wk *spacesTestWiki)
		check   func(wk *spacesTestWiki) bool
	}{
		{"a member added", nil, func(t *testing.T, wk *spacesTestWiki) {
			if err := wk.SetSpaceMembers("", "s0", []people.SpaceEntry{{Who: "@dev", Role: people.SpaceWrites}, {Who: "root", Role: people.SpaceWrites}}); err != nil {
				t.Fatal(err)
			}
		}, func(wk *spacesTestWiki) bool { return sees(wk, access.SpacePlace("s0"), "root") }},
		{"a member removed", nil, func(t *testing.T, wk *spacesTestWiki) {
			if err := wk.SetSpaceMembers("", "s0", []people.SpaceEntry{{Who: "@ops", Role: people.SpaceWrites}}); err != nil {
				t.Fatal(err)
			}
		}, func(wk *spacesTestWiki) bool { return !sees(wk, access.SpacePlace("s0"), "zed") }},
		{"a group's people changed", nil, func(t *testing.T, wk *spacesTestWiki) {
			changeUser(t, wk, func(f *settingsfile.File) { f.Set("zed", "groups", "legal") })
		}, func(wk *spacesTestWiki) bool {
			return sees(wk, access.SpacePlace("s1"), "zed") && !slices.Contains(wk.Settings().GroupMembers("dev"), "zed")
		}},
		{"a group made of another", nil, func(t *testing.T, wk *spacesTestWiki) {
			changeUser(t, wk, func(f *settingsfile.File) { f.SetGroup("biz", "includes", "sales, legal, dev") })
		}, func(wk *spacesTestWiki) bool { return sees(wk, access.SpacePlace("s1"), "zed") }},
		{"a user disabled", nil, func(t *testing.T, wk *spacesTestWiki) {
			changeUser(t, wk, func(f *settingsfile.File) { f.Set("zed", "disabled", "yes") })
		}, func(wk *spacesTestWiki) bool {
			return !sees(wk, access.SpacePlace("s0"), "zed") && !sees(wk, place.Everyone(), "zed")
		}},
		{"a user enabled again", func(t *testing.T, wk *spacesTestWiki) {
			changeUser(t, wk, func(f *settingsfile.File) { f.Set("zed", "disabled", "yes") })
		}, func(t *testing.T, wk *spacesTestWiki) {
			changeUser(t, wk, func(f *settingsfile.File) { f.Unset("zed", "disabled") })
		}, func(wk *spacesTestWiki) bool { return sees(wk, access.SpacePlace("s0"), "zed") }},
		{"a user renamed", nil, func(t *testing.T, wk *spacesTestWiki) {
			changeUser(t, wk, func(f *settingsfile.File) {
				f.RemoveUser("zed")
				f.Set("zoe", "password", people.HashPassword("pw"))
				f.Set("zoe", "groups", "dev")
			})
		}, func(wk *spacesTestWiki) bool {
			return sees(wk, access.SpacePlace("s0"), "zoe") && !sees(wk, place.Everyone(), "zed")
		}},
		{"a user removed", nil, func(t *testing.T, wk *spacesTestWiki) {
			changeUser(t, wk, func(f *settingsfile.File) { f.RemoveUser("zed") })
		}, func(wk *spacesTestWiki) bool {
			return !sees(wk, access.SpacePlace("s0"), "zed") && !sees(wk, place.Place{Kind: place.OfUser, Name: "zed"}, "zed")
		}},
		{"a role changed", nil, func(t *testing.T, wk *spacesTestWiki) {
			changeUser(t, wk, func(f *settingsfile.File) { f.Set("zed", "role", "admin") })
		}, func(wk *spacesTestWiki) bool { return sees(wk, access.SpacePlace("s2"), "zed") }},
		{"a space made", nil, func(t *testing.T, wk *spacesTestWiki) {
			if _, err := wk.MakeSpaceOnHost("fresh", []people.SpaceEntry{{Who: "zed", Role: people.SpaceOwns}}, false); err != nil {
				t.Fatal(err)
			}
		}, func(wk *spacesTestWiki) bool { return sees(wk, access.SpacePlace("fresh"), "zed") }},
		{"a space ended", nil, func(t *testing.T, wk *spacesTestWiki) {
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				yes := spacesEndSpaceYes(wk, access.AsUser("root"), "s2")
				if err := wk.EndSpaceOp(ph, access.AsUser("root"), "s2", yes); err != nil {
					t.Fatal(err)
				}
			})
		}, func(wk *spacesTestWiki) bool {
			// Closed: no one is in it.
			p := access.SpacePlace("s2")
			return wk.Closed(p) && !slices.ContainsFunc(peopleAskers(wk), func(a access.Asker) bool { return wk.Sees(p, a) || wk.Writes(p, a) || wk.OwnedBy(p, a) })
		}},
		{"the settings file reloaded", nil, func(t *testing.T, wk *spacesTestWiki) {
			b, err := spacesReadFile(t, wk, wk.ConfigPath())
			if err != nil {
				t.Fatal(err)
			}
			if err := settingsfile.Write(wk.ConfigPath(), strings.Replace(string(b), "[user zed]\n", "[user zed]\nrole = viewer\n", 1)); err != nil {
				t.Fatal(err)
			}
			wk.ReloadSettings()
		}, func(wk *spacesTestWiki) bool {
			return wk.Settings().Users["zed"].Role == people.RoleViewer && sees(wk, access.SpacePlace("s0"), "zed")
		}},
		{"a space's file edited by hand", nil, func(t *testing.T, wk *spacesTestWiki) {
			if err := os.WriteFile(wk.StatePath(people.SpaceFilesDir, "s0"), []byte("members = @sales:writes\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			wk.ReloadSettings()
		}, func(wk *spacesTestWiki) bool { return !sees(wk, access.SpacePlace("s0"), "zed") }},
		{"a space's file broken by hand", nil, func(t *testing.T, wk *spacesTestWiki) {
			spacesWriteSpace(t, wk, "s0", "members = @dev:writes\nbogus = 1\n")
		}, func(wk *spacesTestWiki) bool { return len(wk.PlaceSeers(access.SpacePlace("s0"))) == 0 }},
		{"a broken space's file mended by hand", func(t *testing.T, wk *spacesTestWiki) {
			spacesWriteSpace(t, wk, "s0", "members = @dev:writes\nbogus = 1\n")
		}, func(t *testing.T, wk *spacesTestWiki) {
			spacesWriteSpace(t, wk, "s0", "members = @dev:writes, @ops:writes\n")
		}, func(wk *spacesTestWiki) bool { return sees(wk, access.SpacePlace("s0"), "zed") }},
		{"the main space narrowed", nil, func(t *testing.T, wk *spacesTestWiki) {
			if err := wk.SetSpaceMembers("", place.MainSpaceFile, []people.SpaceEntry{{Who: "root", Role: people.SpaceOwns}}); err != nil {
				t.Fatal(err)
			}
		}, func(wk *spacesTestWiki) bool {
			return !sees(wk, place.Everyone(), "zed") && sees(wk, place.Everyone(), "root")
		}},
		{"the main space opened", func(t *testing.T, wk *spacesTestWiki) {
			if err := wk.SetSpaceMembers("", place.MainSpaceFile, []people.SpaceEntry{{Who: "root", Role: people.SpaceOwns}}); err != nil {
				t.Fatal(err)
			}
		}, func(t *testing.T, wk *spacesTestWiki) {
			if err := wk.SetSpaceMembers("", place.MainSpaceFile, []people.SpaceEntry{{Who: "everyone", Role: people.SpaceWrites}, {Who: "root", Role: people.SpaceOwns}}); err != nil {
				t.Fatal(err)
			}
		}, func(wk *spacesTestWiki) bool { return sees(wk, place.Everyone(), "zed") }},
		{"a group renamed", nil, func(t *testing.T, wk *spacesTestWiki) {
			if _, err := wk.RenameGroupOp(access.AsUser("root"), "dev", "", "build"); err != nil {
				t.Fatal(err)
			}
		}, func(wk *spacesTestWiki) bool {
			return sees(wk, access.SpacePlace("s0"), "zed") && slices.Contains(wk.Settings().GroupMembers("build"), "zed") &&
				len(wk.Settings().GroupMembers("dev")) == 0
		}},
		{"a user waiting for approval approved", func(t *testing.T, wk *spacesTestWiki) {
			changeUser(t, wk, func(f *settingsfile.File) { f.Set("zed", "pending", "yes") })
		}, func(t *testing.T, wk *spacesTestWiki) {
			changeUser(t, wk, func(f *settingsfile.File) { f.Unset("zed", "pending") })
		}, func(wk *spacesTestWiki) bool {
			return sees(wk, access.SpacePlace("s0"), "zed") && sees(wk, place.Place{Kind: place.OfUser, Name: "zed"}, "zed")
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			wk := changesWiki(t)
			if c.prepare != nil {
				c.prepare(t, wk)
			}
			before := peopleAnswers(wk, false)
			stop := make(chan struct{})
			var wg sync.WaitGroup
			for range 2 {
				wg.Go(func() {
					for {
						select {
						case <-stop:
							return
						default:
							_ = peopleAnswers(wk, false)
						}
					}
				})
			}
			c.change(t, wk)
			got := peopleAnswers(wk, false)
			close(stop)
			wg.Wait()
			if want := peopleAnswers(wk, true); got != want {
				t.Errorf("right after the change, once and anew differ:\n%s", firstDiff(got, want))
			}
			if got == before || !c.check(wk) {
				t.Errorf("the change didn't change what it should")
			}
		})
	}
}

// changesWiki: peopleWiki with a user to change, zed, in dev (so in eng
// and all) and named nowhere; root an admin in no group; s0 the space of
// dev, s1 biz's, s2 the admins'.
func changesWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := peopleWiki(t, 1)
	changeUser(t, wk, func(f *settingsfile.File) {
		f.Set("zed", "password", people.HashPassword("pw"))
		f.Set("zed", "groups", "dev")
		f.Set("root", "password", people.HashPassword("pw"))
		f.Set("root", "role", "admin")
	})
	spacesWriteSpace(t, wk, "s0", "members = @dev:writes\n")
	spacesWriteSpace(t, wk, "s1", "members = @biz:writes\n")
	spacesWriteSpace(t, wk, "s2", "members = admins:writes\n")
	_ = peopleAnswers(wk, false)
	return wk
}

// A change refused (a group made of itself by way of another) keeps the
// settings and so the answers: nothing worked out under the refused ones.
func TestWhoIsInWhatKeepsItsAnswersOnARefusedReload(t *testing.T) {
	t.Parallel()
	wk := changesWiki(t)
	before := peopleAnswers(wk, false)
	b, err := spacesReadFile(t, wk, wk.ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(b), "includes = dev, qa\n", "includes = dev, qa, all\n", 1)
	if err := settingsfile.Write(wk.ConfigPath(), strings.Replace(text, "[user zed]\n", "[user zed]\ndisabled = yes\n", 1)); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	if wk.SettingsError() == "" {
		t.Fatal("a group made of itself was taken")
	}
	if got := peopleAnswers(wk, false); got != before {
		t.Errorf("after a refused reload the answers changed:\n%s", firstDiff(got, before))
	}
}

// A copy of settings made to change them (TakeSpaces, signedIn) works out
// its own: never the people of the settings it was copied from (that
// nothing is kept for a place they don't know is held in package people:
// TestPeopleAreKeptForKnownPlacesAlone). Nor do
// settings changed in place the way the tests change them (their users,
// their groups of groups) answer from what was worked out before.
// anyUser: every user who can sign in, for UsersWhere.
func anyUser(access.Asker) bool { return true }

func TestSettingsPeopleAreTheirOwn(t *testing.T) {
	t.Parallel()
	wk := changesWiki(t)
	s := wk.Settings()
	if !slices.Contains(wk.PlaceSeers(access.SpacePlace("s0")), "zed") {
		t.Fatal("zed should be in s0")
	}
	copied := *s
	copied.Users = map[string]*people.User{"zed": {Name: "zed", Disabled: true}}
	if got := people.UsersWhere(&copied, anyUser); len(got) != 0 {
		t.Errorf("a copy whose users changed has the people of the settings before: %q", got)
	}
	if got := people.UsersWhere(s, anyUser); !slices.Contains(got, "zed") {
		t.Errorf("the settings copied from lost their people: %q", got)
	}
	// signedIn's copy, which has a disabled user sign in, has them among its people.
	changeUser(t, wk, func(f *settingsfile.File) { f.Set("zed", "disabled", "yes") })
	s = wk.Settings()
	if back := wk.SignedIn(s, "zed"); !slices.Contains(people.UsersWhere(back, anyUser), "zed") || slices.Contains(people.UsersWhere(s, anyUser), "zed") {
		t.Errorf("signedIn's copy: zed among its people %v, among the settings' %v", slices.Contains(people.UsersWhere(back, anyUser), "zed"), slices.Contains(people.UsersWhere(s, anyUser), "zed"))
	}
	s.Users["newcomer"] = &people.User{Name: "newcomer", Groups: []string{"dev"}}
	s.JoinGroups()
	if got := s.GroupMembers("dev"); !slices.Contains(got, "newcomer") {
		t.Errorf("a user added in place isn't in dev: %q", got)
	}
}

// What is handed out of what is kept is the caller's: a request that
// sorts, cuts or writes into a place's people or a group's doesn't change
// what the next is told.
func TestKeptPeopleAreHandedOutAsCopies(t *testing.T) {
	t.Parallel()
	wk := changesWiki(t)
	s, p := wk.Settings(), access.SpacePlace("s0")
	// What it was first told, kept apart from anything handed out.
	seers, dev := slices.Clone(wk.PlaceSeers(p)), slices.Clone(s.GroupMembers("dev"))
	if len(seers) < 2 || len(dev) < 2 {
		t.Fatalf("s0's people %q, dev's %q: too few to change", seers, dev)
	}
	for _, got := range [][]string{wk.PlaceSeers(p), s.GroupMembers("dev"), wk.SpacesOf(&shared.Req{User: access.AsUser("zed")})[0].People} {
		slices.Reverse(got)
		got[0] = "intruder"
	}
	if again := wk.PlaceSeers(p); !slices.Equal(again, seers) {
		t.Errorf("s0's people after a caller changed what it was handed: %q, want %q", again, seers)
	}
	if again := s.GroupMembers("dev"); !slices.Equal(again, dev) {
		t.Errorf("dev's people after a caller changed what it was handed: %q, want %q", again, dev)
	}
	if again := wk.PlacePeople(s, place.Everyone()).In(); slices.Contains(again, "intruder") {
		t.Errorf("the main space's people after a caller changed a row of the Spaces page: %q", again)
	}
}
