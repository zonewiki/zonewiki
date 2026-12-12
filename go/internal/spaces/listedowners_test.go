package spaces

import (
	"slices"
	"testing"
	"zonewiki/internal/people"
)

// A listed space's owners as shown to who isn't in it: the users its
// owning entries name who can sign in, each once, A–Z, then "admins" and
// "a group" once each, whatever the file's order and case: a disabled,
// a waiting or a removed user, an entry that can't be read, one that
// doesn't own and whom a group or admins takes in are not shown, nor how
// many groups or admins entries own it.
func TestListedOwnersNameEachOwnerOnceAndNoOneBehindAnEntry(t *testing.T) {
	t.Parallel()
	f, err := people.ParseConfig(userSection("alice", "") + userSection("bob", "") +
		userSection("carol", "disabled = yes\n") + userSection("dana", "role = admin\n") +
		userSection("erin", "pending = yes\n") + userSection("gina", "groups = dev\n"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	sp := people.ParseSpace("garden", "members = @dev:owns, admins:owns, Bob:owns, alice:owns, carol:owns, zed:owns, erin:owns, "+
		"@ops:owns, ADMINS:owns, alice:owns, everyone:owns, everyone:writes, gina:writes, dana:reads, alice owns\n")
	if got, want := listedOwners(s, sp), []string{"alice", "bob", "admins", "a group"}; !slices.Equal(got, want) {
		t.Errorf("listedOwners: %q, want %q", got, want)
	}
	if got := listedOwners(s, people.ParseSpace("garden", "members = @dev:owns, gina:writes\n")); !slices.Equal(got, []string{"a group"}) {
		t.Errorf("owned by a group alone: %q", got)
	}
}
