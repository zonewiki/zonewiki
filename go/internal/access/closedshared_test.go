package access

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// closedSharedAccess: garden (alice owns, bob writes, frank reads, vera, a
// viewer, owns too) with a page and a list, closed as ended says; dana is
// an admin outside it.
func closedSharedAccess(t *testing.T, ended string) *Access {
	t.Helper()
	ac := testAccess(t, map[string]string{"main/a": "# A\n"})
	configAccessTake(t, ac, storetest.EntriesUser("alice", "")+storetest.EntriesUser("bob", "")+storetest.EntriesUser("frank", "")+
		storetest.EntriesUser("vera", "role = viewer\n")+storetest.EntriesUser("dana", "role = admin\n"))
	putTestFile(t, ac, "garden/beds.md", "# Beds\n")
	putTestFile(t, ac, "garden/_tasks/lists.json", `{"lists": [{"name": "chores"}]}`+"\n")
	writeSpace(t, ac, "garden", "title = The garden\nmembers = alice:owns, bob:writes, frank:reads, vera:owns\n"+ended)
	return ac
}

// closedSharedOpen: what of garden is open to user, each door's question by
// its name.
func closedSharedOpen(ac *Access, user Asker) (open []string) {
	const page, file = "garden/beds", "garden/_assets/a.png"
	garden := SpacePlace("garden")
	seen, _ := ac.seenByName(user)
	for what, yes := range map[string]bool{
		"in it":     ac.Sees(garden, user) || ac.Finds(garden, user) || ac.OwnedBy(garden, user),
		"page":      ac.CanSee(user, page) || ac.CanFind(user, page) || ac.CanSeePath(user, page+".md"),
		"write":     ac.CanWrite(user, page) || ac.Writes(garden, user),
		"history":   ac.CanSeeInHistory(user, page+".md") || ac.CanSeeInHistoryAt(user, page+".md", "x"),
		"upload":    ac.CanSeePath(user, file),
		"tasks":     ac.SeesTasksAt(user, garden) || ac.MayWriteTasksAt(user, garden) == nil,
		"list":      ac.MayPutAt(user, taskmodel.SpaceOwner("garden")) == nil,
		"its lists": slices.Contains(ac.SpacesFor(user), "garden") || slices.Contains(ac.MenuSpaces(user), "garden"),
		"folder":    slices.Contains(seen, "garden"),
		"writers":   func() bool { _, ok := ac.WritersSaid(user)["garden"]; return ok }(),
		"clone":     ac.clonesStore(user, "garden").Verdict == Clones,
	} {
		if yes {
			open = append(open, what)
		}
	}
	slices.Sort(open)
	return open
}

// Nobody is in a closed shared space: every door is shut to its owner, its
// members, a reader, an admin, a visitor and a connection limited to it;
// open again, what each had is back. Who may reopen it is a question of
// its own: its owner and an admin, not a viewer who owns it, a connection
// that only reads or one given some spaces.
func TestAClosedSharedSpaceIsOpenToNoOne(t *testing.T) {
	t.Parallel()
	garden := SpacePlace("garden")
	ac := closedSharedAccess(t, "")
	if open := closedSharedOpen(ac, AsUser("bob")); len(open) < 8 {
		t.Fatalf("open, bob has only %v", open)
	}
	ac = closedSharedAccess(t, "ended = yes\n")
	reads := AsUser("alice")
	reads.ReadOnly = true
	narrowed := AsUser("alice").WithSpaces([]string{"garden"})
	for _, c := range []struct {
		who      string
		user     Asker
		reopens  bool
		isListed bool
	}{
		{"its owner", AsUser("alice"), true, true}, {"a member", AsUser("bob"), false, false}, {"a reader", AsUser("frank"), false, false},
		{"a viewer who owns it", AsUser("vera"), false, false}, {"an admin outside", AsUser("dana"), true, false},
		{"a visitor", AsUser("-"), false, false}, {"her connection that only reads", reads, false, false}, {"her connection given main", AsUser("alice").WithSpaces([]string{"main"}), false, false},
		{"her connection given it", narrowed, true, true},
	} {
		if open := closedSharedOpen(ac, c.user); len(open) > 0 {
			t.Errorf("%s: open are %v", c.who, open)
		}
		if got := ac.MayRestore(c.user, garden); got != c.reopens {
			t.Errorf("%s reopens it: %v", c.who, got)
		}
		if got := slices.Contains(ac.EndedPlaces(c.user), garden); got != c.isListed {
			t.Errorf("%s has it among the closed: %v", c.who, got)
		}
		// Told it is closed: who may reopen it, no one else.
		if got := strings.Contains(ac.WriteRefused(c.user, garden).String(), "is closed"); got != c.reopens {
			t.Errorf("%s is told %q", c.who, ac.WriteRefused(c.user, garden))
		}
	}
	if seers := ac.PlaceSeers(garden); len(seers) > 0 {
		t.Errorf("its people are %v", seers)
	}
	if stray, err := ac.StraySpaces(); err != nil || slices.Contains(stray, "garden") {
		t.Errorf("a closed space is said to be no one's: %v, %v", stray, err)
	}
}

// A closed space whose file was cut off in its ended line stays closed:
// every door is shut, and its owner and an admin are told what they are
// told of any file that can't be read.
func TestAClosedSpacesFileCutAtEndedStaysClosed(t *testing.T) {
	t.Parallel()
	garden := SpacePlace("garden")
	broken := closedSharedAccess(t, "nokey = 1\n")
	for _, cut := range []string{"ended =", "ended = ", "ended = \n", "ended = y"} {
		ac := closedSharedAccess(t, cut)
		for _, who := range []string{"alice", "bob", "frank", "vera", "dana", "-"} {
			user := AsUser(who)
			if open := closedSharedOpen(ac, user); len(open) > 0 {
				t.Errorf("%q: open to %s are %v", cut, who, open)
			}
			told := func(ac *Access) string {
				return fmt.Sprint(ac.WriteRefused(user, garden), ac.ClosedTo(garden, user), ac.MayRestore(user, garden), slices.Contains(ac.EndedPlaces(user), garden))
			}
			if got, want := told(ac), told(broken); got != want {
				t.Errorf("%q: %s is told %q, want %q", cut, who, got, want)
			}
		}
		if sp, ok := ac.Space("garden"); !ok || !strings.HasSuffix(sp.Broken, ".zone/spaces/garden line 3 can't be read") {
			t.Errorf("%q: the space reads %+v, %v", cut, sp, ok)
		}
	}
}

// A space closed for good (ended = private) is read by nobody, its owner
// neither, and nobody reopens it: every door is shut as in any closed space.
// Its owner and an admin are told it is closed for good, its owner has it
// among the closed; nobody else is told of it. One deleted for good (a
// tombstone) is said to be closed to nobody, an admin neither.
func TestASpaceClosedForGoodIsReadByNobody(t *testing.T) {
	t.Parallel()
	garden := SpacePlace("garden")
	ac := closedSharedAccess(t, "ended = private\n")
	reads := AsUser("alice")
	reads.ReadOnly = true
	for _, c := range []struct {
		who          string
		user         Asker
		told, listed bool
	}{
		{"its owner", AsUser("alice"), true, true}, {"an admin outside", AsUser("dana"), true, false},
		{"a member", AsUser("bob"), false, false}, {"a reader", AsUser("frank"), false, false},
		{"a viewer who owns it", AsUser("vera"), false, false}, {"a visitor", AsUser("-"), false, false},
		{"her connection that only reads", reads, false, false}, {"her connection given main", AsUser("alice").WithSpaces([]string{"main"}), false, false},
	} {
		if open := closedSharedOpen(ac, c.user); len(open) > 0 {
			t.Errorf("%s: open are %v", c.who, open)
		}
		if ac.MayRestore(c.user, garden) {
			t.Errorf("%s reopens it", c.who)
		}
		if got := slices.Contains(ac.EndedPlaces(c.user), garden); got != c.listed {
			t.Errorf("%s has it among the closed: %v", c.who, got)
		}
		got := ac.WriteRefused(c.user, garden).String()
		if (got == MsgSpaceEndedPrivate.With("The garden").String()) != c.told || strings.Contains(got, "Reopen it") {
			t.Errorf("%s is told %q", c.who, got)
		}
		if ac.ClosedTo(garden, c.user) != c.told {
			t.Errorf("%s is told of it: %v", c.who, !c.told)
		}
	}
	writeSpace(t, ac, "garden", "ended = "+people.EndedErased+"\n")
	for _, who := range []string{"alice", "dana"} {
		if ac.MayRestore(AsUser(who), garden) || ac.ClosedTo(garden, AsUser(who)) || ac.Sees(garden, AsUser(who)) {
			t.Errorf("%s is told of a space deleted for good", who)
		}
	}
	if ac.ClosedTo(place.Everyone(), AsUser("dana")) {
		t.Error("the main space is closed")
	}
}
