package access

import (
	"fmt"
	"strings"
	"testing"
	"zonewiki/internal/people"
)

// PageSeenBy and PageMark, which say a page's place by its slug, for each
// kind of place and spelling, with users and before them.
func TestWhoSeesAPageInWords(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	slugs := []string{"notes/x", "index", "spaces/~/alice/x", "spaces/~/alice/index", "Spaces/~/Alice/x", "spaces/~/bob/../alice/x",
		"spaces/~/bob/x", "spaces/~/zed/x", "spaces/~/x", "private", "spaces/dev/x", "spaces/dev/index", "Spaces/Dev/x",
		"spaces/ops/../dev/x", "spaces/ops/x", "spaces/nobody/x", "spaces/Not_A_Group/x", "spaces/x", "groups", "spaces/alice/x",
		"private/alice/x", "groups/dev/x",
		"_tasks/files/t1/_assets/a.png"}
	// Not named yet, a space's folder is said as one, whom no one is in.
	if title := ac.PageMark("spaces/dev/x", AsUser("alice")).Title; title != "dev: nobody sees this page" {
		t.Errorf("not named yet: %q", title)
	}

	withGroups(t, ac, nil, "alice:dev", "bob:ops", "carol:dev")
	const alices, devs = "\nseen by: only alice (a private page, in spaces/~/alice/)",
		"\nseen by: the space dev (@dev: alice and carol; its folder is spaces/dev/). Not for a page or task outside the space"
	const devTitle = "dev: alice and carol see this page"
	want := map[string][2]string{
		"spaces/~/alice/x": {alices, ""}, "spaces/~/alice/index": {alices, ""}, "Spaces/~/Alice/x": {alices, ""},
		"spaces/~/bob/../alice/x": {alices, ""},
		"spaces/~/bob/x":          {"\nseen by: only bob (a private page, in spaces/~/bob/)", ""},
		"spaces/dev/x":            {devs, devTitle}, "spaces/dev/index": {devs, devTitle}, "Spaces/Dev/x": {devs, devTitle},
		"spaces/ops/../dev/x": {devs, devTitle},
		"spaces/ops/x": {"\nseen by: the space ops (@ops: bob; its folder is spaces/ops/). Not for a page or task outside the space",
			"ops: bob sees this page"},
		"spaces/nobody/x": {"\nseen by: the space nobody (no entry: nobody; its folder is spaces/nobody/). Not for a page or task outside the space",
			"nobody: nobody sees this page"},
		// The group alice's folder, never the user alice's.
		"spaces/alice/x": {"\nseen by: the space alice (no entry: nobody; its folder is spaces/alice/). Not for a page or task outside the space",
			"alice: nobody sees this page"},
	}
	for _, slug := range slugs {
		if got := [2]string{ac.PageSeenBy(slug), ac.PageMark(slug, AsUser("alice")).Title}; got != want[slug] {
			t.Errorf("with users, %s: %q, want %q", slug, got, want[slug])
		}
	}
}

// PageMark of a space an entry reads: who reads and who writes, as its
// list writes them, the owners among who writes; a list without a reader
// still said by its people.
func TestTheMarkSaysWhoReadsAndWhoWrites(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	withGroups(t, ac, nil, "alice:dev", "bob:ops", "carol:dev")
	set := func(entries ...people.SpaceEntry) {
		t.Helper()
		if err := ac.SetSpaceMembers("", "dev", entries); err != nil {
			t.Fatal(err)
		}
	}
	set(people.SpaceEntry{Who: "everyone", Role: people.SpaceReads}, people.SpaceEntry{Who: "@dev", Role: people.SpaceOwns})
	if got, want := ac.PageMark("spaces/dev/x", AsUser("alice")).Title, "dev: everyone reads, @dev writes"; got != want {
		t.Errorf("a handbook: %q, want %q", got, want)
	}
	set(people.SpaceEntry{Who: "bob", Role: people.SpaceReads}, people.SpaceEntry{Who: "carol", Role: people.SpaceReads},
		people.SpaceEntry{Who: "alice", Role: people.SpaceOwns}, people.SpaceEntry{Who: "@ops", Role: people.SpaceWrites})
	if got, want := ac.PageMark("spaces/dev/x", AsUser("alice")).Title, "dev: bob and carol read, alice and @ops write"; got != want {
		t.Errorf("readers and writers: %q, want %q", got, want)
	}
	set(people.SpaceEntry{Who: "alice", Role: people.SpaceOwns}, people.SpaceEntry{Who: "bob", Role: people.SpaceWrites})
	if got, want := ac.PageMark("spaces/dev/x", AsUser("alice")).Title, "dev: alice and bob see this page"; got != want {
		t.Errorf("no reader: %q, want %q", got, want)
	}
}

// PageMark names up to three people; more are said by their number, their
// names in its tip, the first twenty and how many more where that leaves out more than one.
func TestTheMarkNamesFewAndCountsMany(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	team := func(n int) {
		t.Helper()
		users := make([]string, n)
		for i := range users {
			users[i] = fmt.Sprintf("u%02d:dev", i+1)
		}
		withGroups(t, ac, nil, users...)
	}
	mark := func() Mark { return ac.PageMark("spaces/dev/x", AsUser("u01")) }
	team(3)
	if got, want := mark(), (Mark{Label: "dev", Href: "/groups/dev", Title: "dev: u01, u02 and u03 see this page"}); got != want {
		t.Errorf("three: %+v, want %+v", got, want)
	}
	team(4)
	if got, want := mark(), (Mark{Label: "dev", Href: "/groups/dev", Title: "dev: 4 people see this page", Tip: "u01, u02, u03 and u04"}); got != want {
		t.Errorf("four: %+v, want %+v", got, want)
	}
	names := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("u%02d", i+1)
		}
		return out
	}
	for n, tip := range map[int]string{
		20: strings.Join(names(19), ", ") + " and u20",
		21: strings.Join(names(20), ", ") + " and u21", // never "and 1 others"
		22: strings.Join(names(20), ", ") + " and 2 others",
	} {
		team(n)
		if got, want := mark(), (Mark{Label: "dev", Href: "/groups/dev", Title: fmt.Sprintf("dev: %d people see this page", n), Tip: tip}); got != want {
			t.Errorf("%d: %+v, want %+v", n, got, want)
		}
	}
}
