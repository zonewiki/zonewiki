package access

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/said"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// Temporary, for the change that decides a write and words its refusal in
// one walk: Writes, WriteRefused and refusedAs as they were before it
// (was…), compared with today's in every cell of role, connection, place,
// state and settings. Run it with -count=1: go test's cache keeps a log of
// every file opened, gigabytes here.

// wasWrites: Writes as it was.
func wasWrites(ac *Access, p place.Place, user Asker) bool {
	return ac.UnderBoth(user, func(u Asker) bool { return !ac.ChangesNothing(u) && ac.Member(p, u).Writes() })
}

// wasWriteRefused: WriteRefused as it was, and which of its ten answers.
func wasWriteRefused(ac *Access, user Asker, p place.Place) (said.Said, int) {
	user = wasRefusedAs(ac, user, p)
	p = ac.listedAs(p, user)
	s := ac.SettingsUnder(user)
	user.Under = s
	switch {
	case ac.ClosedTo(p, user) && ac.closedForGood(p):
		return MsgSpaceEndedPrivate.With(spaceTitleIn(s, p)), 1
	case ac.ClosedTo(p, user):
		return MsgSpaceEndedClosed.With(spaceTitleIn(s, p)), 2
	case ac.archivedTo(p, user):
		return msgSpaceArchived.With(spaceTitleIn(s, p)), 3
	case user.Name == store.Visitor:
		return MsgVisitor.With(), 4
	case s.Users != nil && AccountGone(s, user.Name):
		return msgAccountGone.With(), 5
	case ac.IsViewer(s, user.Name):
		return MsgReadOnly.With(), 6
	case user.ReadOnly:
		return MsgReadOnlyConnection.With(), 7
	case p.WikiGuide():
		return MsgGuide.With(), 8
	case !ac.Member(p, user).In():
		return MsgReadOnly.With(), 9
	}
	return MsgSpaceReadsOnly.With(spaceTitleIn(s, p)), 10
}

// wasRefusedAs: refusedAs as it was.
func wasRefusedAs(ac *Access, user Asker, p place.Place) Asker {
	as := user
	if s := since(user); s != nil && user.Under == nil {
		was := user
		was.Under = s
		if (p == place.Place{}) || ac.Member(p, was).In() {
			as = was
		}
	}
	ac.UnderBoth(user, func(u Asker) bool {
		writes := u.Name != store.Visitor && !ac.ChangesNothing(u) && !ac.ClosedTo(p, u) && (p == place.Place{} || wasWrites(ac, p, u))
		if !writes && (p == place.Place{} || ac.Member(p, u).In() || ac.ClosedTo(p, u)) {
			as = u
		}
		return writes
	})
	if s := wasGoneFrom(ac, user); s != nil && p == (place.Place{}) {
		as.Under = s
	}
	return as
}

// wasGoneFrom: goneFrom as it was.
func wasGoneFrom(ac *Access, user Asker) *people.Settings {
	if s := ac.Settings(); user.Under == nil && s != nil && s.Users != nil && AccountGone(s, user.Name) {
		return s
	}
	return nil
}

// wasMayWriteTasksAt: MayWriteTasksAt on the functions as they were.
func wasMayWriteTasksAt(ac *Access, user Asker, p place.Place) error {
	if user.Name == store.Visitor || !wasWrites(ac, p, user) {
		why, _ := wasWriteRefused(ac, user, p)
		return refusal.RefuseSaid(refusal.RefusedReadOnly, why)
	}
	if !ac.UnderBoth(user, func(u Asker) bool { return !ac.SettingsUnder(u).SpaceGoneIn(p) }) {
		return refusal.RefuseSaid(refusal.RefusedInvalid, goneSaid(p))
	}
	return nil
}

// wasCapRefused: CapRefused on the functions as they were.
func wasCapRefused(ac *Access, user Asker, p place.Place) error {
	if !ac.UnderBoth(user, func(u Asker) bool { return u.Name != store.Visitor && !ac.ChangesNothing(u) && !ac.ClosedTo(p, u) }) {
		why, _ := wasWriteRefused(ac, user, p)
		return refusal.RefuseSaid(refusal.RefusedReadOnly, why)
	}
	return nil
}

// verdictStates: how garden's file ends in each state it can be in.
var verdictStates = map[string]string{"open": "", "archived": "archived = yes\n", "closed": "ended = yes\n", "closed for good": "ended = private\n",
	"broken": "nokey = 1\n", "deleted for good": "ended = " + people.EndedErased + "\n"}

// verdictChanges: every change a request can run across: each state into
// each other, and a change of who someone is, in each state that has a list.
func verdictChanges() map[string][2]verdictWorld {
	out := map[string][2]verdictWorld{}
	for from, was := range verdictStates {
		for to, now := range verdictStates {
			if from == to {
				out[from] = [2]verdictWorld{{state: was}, {state: now}}
			}
			out[from+" to "+to+", retitled"] = [2]verdictWorld{{state: was}, {state: now, title: "Secret plan"}}
		}
	}
	user := func(name, line string) verdictWorld { return verdictWorld{users: map[string]string{name: line}} }
	in := func(name, how string) verdictWorld { return verdictWorld{in: map[string]string{name: how}} }
	open := verdictWorld{}
	viewerOff, bobOff := user("bob", "role = viewer\n"), in("bob", "")
	viewerOff.in, bobOff.title = bobOff.in, "Secret plan"
	twice := map[string]bool{"bob a viewer, off it": true, "bob off it, retitled": true, "alice off it": true, "alice disabled": true, "dana no admin": true} // with a change of the state in the same moment too
	for name, c := range map[string][2]verdictWorld{
		"bob a viewer": {open, user("bob", "role = viewer\n")}, "vera an editor": {open, user("vera", "")},
		"bob a viewer, off it": {open, viewerOff}, "frank a viewer": {open, user("frank", "role = viewer\n")},
		"bob off it": {open, in("bob", "")}, "bob off it, retitled": {open, bobOff}, "gus added": {open, in("gus", "writes")},
		"gus added to read": {open, in("gus", "reads")}, "bob lowered in it": {open, in("bob", "reads")}, "frank raised in it": {open, in("frank", "writes")},
		"alice an owner no more": {open, in("alice", "writes")}, "alice off it": {open, in("alice", "")}, "bob an owner": {open, in("bob", "owns")},
		"alice disabled": {open, user("alice", "disabled = yes\n")}, "bob disabled": {open, user("bob", "disabled = yes\n")},
		"bob removed": {open, user("bob", "removed")}, "carl enabled": {open, user("carl", "")}, "ghost a user": {open, user("ghost", "")},
		"dana no admin": {open, user("dana", "")}, "gus an admin": {open, user("gus", "role = admin\n")}, "dana added": {open, in("dana", "owns")},
		"main read alone": {open, {main: "members = everyone:reads, admins:owns\n"}}, "main broken": {open, {main: "nokey = 1\n"}},
		"main alice's": {open, {main: "members = alice:owns, frank:reads\n"}},
	} {
		for _, st := range []string{"open", "archived", "closed", "closed for good"} {
			for i, across := range [][2]string{{verdictStates[st], verdictStates[st]}, {"", verdictStates[st]}, {verdictStates[st], ""}} {
				if i > 0 && (st == "open" || !twice[name]) {
					continue
				}
				was, now := c[0], c[1]
				was.state, now.state = across[0], across[1]
				out[fmt.Sprintf("%s, %s %d", name, st, i)] = [2]verdictWorld{was, now}
				out[fmt.Sprintf("%s, %s %d, the other way", name, st, i)] = [2]verdictWorld{now, was}
			}
		}
	}
	return out
}

// verdictAskers: who asks, through each connection, under each settings.
func verdictAskers(before, after *people.Settings) map[string]Asker {
	out := map[string]Asker{}
	for _, name := range []string{"alice", "bob", "frank", "gus", "dana", "vera", "carl", "ghost", store.Visitor, ""} {
		whole := AsUser(name)
		reads, noPrivate := whole, whole
		reads.ReadOnly, noPrivate.NoPrivate = true, true
		for conn, a := range map[string]Asker{"whole": whole, "reads": reads, "no private": noPrivate, "garden": whole.WithSpaces([]string{"garden"}),
			"main": whole.WithSpaces([]string{"main"})} {
			for set, s := range map[string][2]*people.Settings{"no request": {}, "since now": {after}, "across": {before}, "under before": {nil, before},
				"under after": {nil, after}, "across, under after": {before, after}} {
				u := a
				if s[0] != nil {
					u.Since = s[0]
				}
				if s[1] != nil {
					u.Under = s[1]
				}
				out[name+"/"+conn+"/"+set] = u
			}
		}
	}
	return out
}

// verdictPlaces: where they ask to write.
var verdictPlaces = map[string]place.Place{
	"no place": {}, "main": place.Everyone(), "guide": {Kind: place.OfGuide}, "bob's own": {Kind: place.OfUser, Name: "bob"},
	"alice's own": {Kind: place.OfUser, Name: "alice"}, "bob's journal": {Kind: place.OfUser, Name: "bob", Space: "journal"},
	"bob's, no file": {Kind: place.OfUser, Name: "bob", Space: "gone"}, "garden": SpacePlace("garden"), "no space": SpacePlace("nowhere"),
	"garden's task": place.PlaceOfTask(verdictGardenTask), "alice's task": place.PlaceOfTask(verdictAlicesTask),
	"unsaved task": place.PlaceOfTask(verdictUnsavedTask), "no task": place.PlaceOfTask("0a1b2c3d-0000-4000-8000-00000000dddd"),
}

// verdictTally: which of the ten answers and of the two verdicts came up.
type verdictTally struct {
	sync.Mutex
	rows     map[int]int
	verdicts map[bool]int
}

// verdictCompare: every cell of one wiki, as it was and as it is.
func verdictCompare(t *testing.T, what string, ac *Access, before, after *people.Settings, tally *verdictTally) {
	rows, verdicts := map[int]int{}, map[bool]int{}
	for who, user := range verdictAskers(before, after) {
		modes := []string{""}
		if user.Name == store.Visitor {
			modes = []string{"", store.PublicView, store.PublicEdit}
		}
		for _, mode := range modes {
			ac.Cfg.Public = mode
			for at, p := range verdictPlaces {
				if p.Kind == place.OfTask && !strings.HasSuffix(who, "/across") && !strings.HasSuffix(who, "/whole/no request") {
					continue // who sees a task is read from the disk each time: the other settings are asked at its place
				}
				why, row := wasWriteRefused(ac, user, p)
				writes := wasWrites(ac, p, user)
				rows[row]++
				verdicts[writes]++
				was := fmt.Sprint(writes, "|", why, "|", wasMayWriteTasksAt(ac, user, p), "|", wasCapRefused(ac, user, p))
				is := fmt.Sprint(ac.Writes(p, user), "|", ac.WriteRefused(user, p), "|", ac.MayWriteTasksAt(user, p), "|", ac.CapRefused(user, p))
				if was != is {
					t.Errorf("%s: %s (public %q) at %s:\nwas %s\nis  %s", what, who, mode, at, was, is)
				}
			}
		}
	}
	tally.Lock()
	defer tally.Unlock()
	for row, n := range rows {
		tally.rows[row] += n
	}
	for v, n := range verdicts {
		tally.verdicts[v] += n
	}
}

// Who writes where, and what a refusal says, is as it was in every cell;
// each of the ten answers came up, and both verdicts.
func TestTheWriteVerdictIsAsItWas(t *testing.T) {
	t.Parallel()
	if storetest.KeptWhole() {
		t.Skip("who writes where is asked of no store")
	}
	tally := &verdictTally{rows: map[int]int{}, verdicts: map[bool]int{}}
	t.Run("changes", func(t *testing.T) {
		changes := verdictChanges()
		names := slices.Sorted(maps.Keys(changes))
		const wikis = 8 // each wiki takes its share of the changes, one after the other
		for i := range wikis {
			t.Run(fmt.Sprint(i), func(t *testing.T) {
				t.Parallel()
				ac, _, _ := verdictAccess(t, verdictWorld{}, verdictWorld{})
				for n := i; n < len(names); n += wikis {
					c := changes[names[n]]
					verdictPut(t, ac, verdictWorld{})
					if !ac.Sees(place.PlaceOfTask(verdictGardenTask), AsUser("bob")) || !ac.Sees(place.PlaceOfTask(verdictUnsavedTask), AsUser("bob")) {
						t.Fatalf("before %q bob doesn't see garden's task, or his unsaved one's files", names[n])
					}
					verdictPut(t, ac, c[0])
					before := ac.Settings()
					verdictPut(t, ac, c[1])
					verdictCompare(t, names[n], ac, before, ac.Settings(), tally)
				}
			})
		}
		t.Run("the wiki named", func(t *testing.T) { // from no users to users
			t.Parallel()
			ac := testAccess(t, nil)
			before := ac.Settings()
			verdictCompare(t, "no users", ac, before, before, tally)
			verdictPut(t, ac, verdictWorld{})
			verdictCompare(t, "the wiki named", ac, before, ac.Settings(), tally)
		})
	})
	t.Logf("answers %v, verdicts %v", tally.rows, tally.verdicts)
	for row := 1; row <= 10; row++ {
		if tally.rows[row] == 0 {
			t.Errorf("answer %d never came up", row)
		}
	}
	if tally.verdicts[true] == 0 || tally.verdicts[false] == 0 {
		t.Errorf("one verdict alone came up: %v", tally.verdicts)
	}
}
