package access

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/said"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// verdictGardenTask: the task in garden's list of verdictAccess.
const verdictGardenTask = "0a1b2c3d-0000-4000-8000-00000000aaaa"

// verdictWorld: the settings a refusal is worded from, as what they say
// other than verdictPut's own: users' lines ("removed": no account), who is
// in the space garden and how ("" not at all), its title, how its file ends
// (its state), and the main space's file.
type verdictWorld struct {
	users, in          map[string]string
	title, state, main string
}

// verdictPut: w in effect in ac: alice, bob, frank and gus, dana an admin,
// vera a viewer and carl disabled; garden, which alice and vera own, bob,
// carl and ghost (no user) write in and frank reads.
func verdictPut(t *testing.T, ac *Access, w verdictWorld) {
	t.Helper()
	users := map[string]string{"alice": "", "bob": "", "frank": "", "gus": "", "dana": "role = admin\n", "vera": "role = viewer\n", "carl": "disabled = yes\n"}
	in := map[string]string{"alice": "owns", "vera": "owns", "bob": "writes", "carl": "writes", "ghost": "writes", "frank": "reads"}
	maps.Copy(users, w.users)
	maps.Copy(in, w.in)
	config, members := "", ""
	for _, name := range slices.Sorted(maps.Keys(users)) {
		if users[name] != "removed" {
			config += storetest.EntriesUser(name, users[name])
		}
	}
	for _, name := range slices.Sorted(maps.Keys(in)) {
		if in[name] != "" {
			members += ", " + name + ":" + in[name]
		}
	}
	title, main := w.title, w.main
	if title == "" {
		title = "The garden"
	}
	if main == "" {
		main = "members = everyone:writes, admins:owns\n"
	}
	configAccessTake(t, ac, config)
	writeSpace(t, ac, place.MainSpaceFile, main)
	writeSpace(t, ac, "garden", "title = "+title+"\nmembers = "+members[2:]+"\n"+w.state)
}

// verdictAccess: an access layer in which now followed was; the settings
// of each.
func verdictAccess(t *testing.T, was, now verdictWorld) (ac *Access, before, after *people.Settings) {
	t.Helper()
	ac = testAccess(t, nil)
	verdictPut(t, ac, verdictWorld{})
	writeTasks(t, ac, taskmodel.SpaceOwner("garden"), &Task{ID: verdictGardenTask, Title: "Water"})
	verdictPut(t, ac, was)
	before = ac.Settings()
	verdictPut(t, ac, now)
	return ac, before, ac.Settings()
}

// verdictRow: who asks to write where, and what WriteRefused says.
type verdictRow struct {
	user Asker
	at   place.Place
	want said.Said
}

// verdictRows: each of a refusal's ten answers and their order, in requests
// running across no change (now alone) and across one.
func verdictRows() map[string]struct {
	was, now verdictWorld
	rows     []verdictRow
} {
	garden, guide, task := SpacePlace("garden"), place.Place{Kind: place.OfGuide}, place.PlaceOfTask(verdictGardenTask)
	alice, bob, frank, gus, dana, vera, visitor := AsUser("alice"), AsUser("bob"), AsUser("frank"), AsUser("gus"), AsUser("dana"), AsUser("vera"), AsUser(store.Visitor)
	reads := func(u Asker) Asker { u.ReadOnly = true; return u }
	only := func(u Asker, space string) Asker { return u.WithSpaces([]string{space}) }
	noPrivate := bob
	noPrivate.NoPrivate = true
	const title, retitled = "The garden", "Secret plan"
	archived, closed := "archived = yes\n", "ended = yes\n"
	return map[string]struct {
		was, now verdictWorld
		rows     []verdictRow
	}{
		"open": {rows: []verdictRow{
			{frank, garden, MsgSpaceReadsOnly.With(title)}, {frank, task, MsgSpaceReadsOnly.With(title)},
			{bob, garden, MsgSpaceReadsOnly.With(title)}, // he writes there: words all the same
			{gus, garden, MsgReadOnly.With()}, {gus, task, MsgReadOnly.With()}, {dana, garden, MsgReadOnly.With()},
			{vera, garden, MsgReadOnly.With()}, {reads(vera), garden, MsgReadOnly.With()}, {vera, guide, MsgReadOnly.With()},
			{reads(alice), garden, MsgReadOnlyConnection.With()}, {reads(bob), guide, MsgReadOnlyConnection.With()}, {reads(bob), place.Place{}, MsgReadOnlyConnection.With()},
			{bob, guide, MsgGuide.With()}, {bob, place.Place{}, MsgReadOnly.With()},
			{only(bob, "main"), garden, MsgReadOnly.With()}, {only(bob, "main"), task, MsgReadOnly.With()}, {noPrivate, place.Place{Kind: place.OfUser, Name: "bob"}, MsgReadOnly.With()}, // not told of what the connection wasn't given
			{only(frank, "garden"), garden, MsgSpaceReadsOnly.With(title)}, {only(frank, "main"), garden, MsgReadOnly.With()},
			{AsUser("carl"), garden, msgAccountGone.With()}, {reads(AsUser("ghost")), garden, msgAccountGone.With()},
			{visitor, garden, MsgVisitor.With()}, {visitor, place.Everyone(), MsgVisitor.With()}, {visitor, place.Place{}, MsgVisitor.With()},
		}},
		"archived": {verdictWorld{state: archived}, verdictWorld{state: archived}, []verdictRow{
			{alice, garden, msgSpaceArchived.With(title)}, {reads(bob), garden, msgSpaceArchived.With(title)}, {vera, garden, msgSpaceArchived.With(title)}, {gus, garden, MsgReadOnly.With()},
		}},
		"closed": {verdictWorld{state: closed}, verdictWorld{state: closed}, []verdictRow{
			{alice, garden, MsgSpaceEndedClosed.With(title)}, {dana, garden, MsgSpaceEndedClosed.With(title)}, {bob, garden, MsgReadOnly.With()}, {reads(alice), garden, MsgReadOnlyConnection.With()},
			{only(alice, "main"), garden, MsgReadOnly.With()}, {only(dana, "main"), garden, MsgReadOnly.With()},
		}},
		"closed for good": {verdictWorld{state: "ended = private\n"}, verdictWorld{state: "ended = private\n"}, []verdictRow{
			{alice, garden, MsgSpaceEndedPrivate.With(title)}, {dana, garden, MsgSpaceEndedPrivate.With(title)}, {frank, garden, MsgReadOnly.With()},
		}},
		"retitled, bob off it, gus added": {now: verdictWorld{title: retitled, in: map[string]string{"bob": "", "gus": "writes"}}, rows: []verdictRow{
			{only(bob, "main"), garden, MsgReadOnly.With()}, {only(gus, "main"), garden, MsgReadOnly.With()},
			{bob, garden, MsgSpaceReadsOnly.With(title)}, {gus, garden, MsgSpaceReadsOnly.With(retitled)}, {dana, garden, MsgReadOnly.With()},
		}},
		"archived and retitled": {now: verdictWorld{title: retitled, state: archived}, rows: []verdictRow{
			{bob, garden, msgSpaceArchived.With(retitled)}, {frank, garden, MsgSpaceReadsOnly.With(title)},
		}},
		"unarchived and retitled": {verdictWorld{state: archived}, verdictWorld{title: retitled}, []verdictRow{{bob, garden, msgSpaceArchived.With(title)}}},
		"closed and retitled": {now: verdictWorld{title: retitled, state: closed}, rows: []verdictRow{
			{alice, garden, MsgSpaceEndedClosed.With(retitled)}, {bob, garden, MsgSpaceReadsOnly.With(title)},
		}},
		"reopened and retitled": {verdictWorld{state: closed}, verdictWorld{title: retitled}, []verdictRow{
			{alice, garden, MsgSpaceEndedClosed.With(title)}, {bob, garden, MsgSpaceReadsOnly.With(retitled)},
		}},
		"bob a viewer, alice disabled": {now: verdictWorld{users: map[string]string{"bob": "role = viewer\n", "alice": "disabled = yes\n"}}, rows: []verdictRow{
			{bob, garden, MsgReadOnly.With()}, {bob, place.Place{}, MsgReadOnly.With()},
			{alice, garden, msgAccountGone.With()}, {reads(alice), garden, msgAccountGone.With()}, {alice, task, msgAccountGone.With()}, {alice, guide, msgAccountGone.With()}, {alice, place.Place{}, msgAccountGone.With()},
		}},
		// nor that it is closed, which an owner and an admin are told else; who had no account is told what they were
		"closed and retitled, alice removed, dana disabled": {now: verdictWorld{title: retitled, state: closed, users: map[string]string{"alice": "removed", "dana": "disabled = yes\n"}}, rows: []verdictRow{
			{alice, garden, msgAccountGone.With()}, {dana, garden, msgAccountGone.With()}, {bob, garden, MsgSpaceReadsOnly.With(title)},
			{AsUser("ghost"), garden, msgAccountGone.With()}, {visitor, garden, MsgVisitor.With()}, {visitor, place.Place{}, MsgVisitor.With()},
		}},
		"archived, alice removed": {verdictWorld{state: archived}, verdictWorld{state: archived, users: map[string]string{"alice": "removed"}}, []verdictRow{
			{alice, garden, msgAccountGone.With()}, {bob, garden, msgSpaceArchived.With(title)},
		}},
	}
}

// What a refused write is told, in each of its ten answers and in their
// order: of the settings that refuse it, or, across a change, of those that
// still take the asker in; the verdict beside it (writeAsked) is Writes'. A space's
// title is said only to who is in it, or is told it is closed, under
// settings that give it that title, and in sharing mode (Unlisted) to no one.
func TestARefusedWriteIsToldWhy(t *testing.T) {
	t.Parallel()
	for name, c := range verdictRows() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ac, before, after := verdictAccess(t, c.was, c.now)
			for _, r := range c.rows {
				r.user.Since = before
				if got := ac.WriteRefused(r.user, r.at); got.String() != r.want.String() {
					t.Errorf("%s (only reads: %v) at %+v is told %q, want %q", r.user.Name, r.user.ReadOnly, r.at, got, r.want)
				}
				// Of the rows, bob alone writes, where nothing changed, but for the guide, and through no connection given less.
				may, nowhere := name == "open" && r.user.Name == "bob" && !r.user.ReadOnly && !r.user.Narrowed() && r.at != place.Place{Kind: place.OfGuide}, r.at == place.Place{}
				if _, ok := ac.writeAsked(r.user, r.at); ok != may {
					t.Errorf("%s (only reads: %v) at %+v is asked whether they write: %v, want %v", r.user.Name, r.user.ReadOnly, r.at, ok, may)
				}
				if got := ac.Writes(r.at, r.user); got != (may && !nowhere) { // with no place no one does
					t.Errorf("%s (only reads: %v) at %+v writes: %v", r.user.Name, r.user.ReadOnly, r.at, got)
				}
			}
			garden := SpacePlace("garden")
			for _, who := range []string{"alice", "bob", "frank", "gus", "dana", "vera", "carl", "ghost", store.Visitor, ""} {
				user := AsUser(who)
				user.Since = before
				refused, titles := ac.WriteRefused(user, garden), map[string]bool{}
				told, sharing := refused.String(), refused.Unlisted().String()
				for _, s := range []*people.Settings{before, after} {
					under := user
					under.Under = s
					title := spaceTitleIn(s, garden)
					titles[title] = titles[title] || ac.Sees(garden, under) || ac.ClosedTo(garden, under)
				}
				for title, theirs := range titles {
					if !theirs && strings.Contains(told, title) {
						t.Errorf("%q, who has no part in %q, is told %q", who, title, told)
					}
					if strings.Contains(sharing, title) {
						t.Errorf("%q is told %q in sharing mode", who, sharing)
					}
				}
			}
		})
	}
}

// Settings that have no users say of no account that it is gone: who was
// let in under the ones before is told what they read there.
func TestSettingsWithoutUsersCallNoAccountGone(t *testing.T) {
	t.Parallel()
	ac, before, _ := verdictAccess(t, verdictWorld{}, verdictWorld{})
	ac.Settings().Users = nil
	alice := AsUser("alice")
	alice.Since = before
	if ac.Writes(SpacePlace("garden"), alice) {
		t.Error("alice writes under settings without users")
	}
	if got, want := ac.WriteRefused(alice, SpacePlace("garden")), MsgSpaceReadsOnly.With("The garden"); got.String() != want.String() {
		t.Errorf("alice is told %q, want %q", got, want)
	}
}

// Where the wiki is public to edit a visitor writes in the main space, and
// with no place known is still told to sign in.
func TestAVisitorWithNoPlaceSignsInFirst(t *testing.T) {
	t.Parallel()
	ac, _, _ := verdictAccess(t, verdictWorld{}, verdictWorld{})
	ac.Cfg.Public = store.PublicEdit
	for p, want := range map[place.Place]bool{place.Everyone(): true, {}: false} {
		told, ok := ac.writeAsked(AsUser(store.Visitor), p)
		if why := ac.whyNotAt(p, told); ok != want || why.String() != MsgVisitor.With().String() {
			t.Errorf("a visitor at %+v writes: %v, and is told %q", p, ok, why)
		}
	}
}
