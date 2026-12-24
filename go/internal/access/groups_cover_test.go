package access

import (
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store/storetest"
)

// groupCoverWiki: a wiki with groups for the refusals of the group
// operations: dev owned by owner (member, viewer and the disabled gone in
// it too), lone with nobody owning it, all made of dev and owned by the
// admin root, seen owned by viewer, who may change nothing.
func groupCoverWiki(t *testing.T) *Access {
	t.Helper()
	ac, _ := configAccess(t, storetest.EntriesUser("root", "role = admin\n")+
		storetest.EntriesUser("owner", "groups = dev\n")+
		storetest.EntriesUser("member", "groups = dev, lone\n")+
		storetest.EntriesUser("other", "")+
		storetest.EntriesUser("viewer", "role = viewer\ngroups = dev, seen\n")+
		storetest.EntriesUser("gone", "groups = dev\ndisabled = yes\n")+
		"[group dev]\nowners = owner\n[group all]\nincludes = dev\nowners = root\n[group seen]\nowners = viewer\n")
	return ac
}

// groupCoverReadOnly: user as an asker who may only read (a read-only
// connection).
func groupCoverReadOnly(name string) Asker {
	a := AsUser(name)
	a.ReadOnly = true
	return a
}

// groupCoverErrText: err's text, "" for none.
func groupCoverErrText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// MayLeave: only one whose own groups name the group, who may write, of a
// group with owners that they don't manage.
func TestMayLeaveCover(t *testing.T) {
	t.Parallel()
	ac := groupCoverWiki(t)
	s := ac.Settings()
	for _, c := range []struct {
		user  Asker
		group string
		want  bool
	}{
		{AsUser("member"), "dev", true},
		{groupCoverReadOnly("member"), "dev", false},
		{AsUser("member"), "lone", false}, // no owners: the admin's to say
		{AsUser("member"), "all", false},  // in it by way of dev
		{AsUser("owner"), "dev", false},   // manages it
		{AsUser("viewer"), "dev", false},
		{AsUser("gone"), "dev", false},
		{AsUser("other"), "dev", false},
		{AsUser("ghost"), "dev", false},
		{AsUser("root"), "all", false},
	} {
		if got := ac.MayLeave(s, c.user, c.group); got != c.want {
			t.Errorf("MayLeave(%s read-only %v, %s) = %v, want %v", c.user.Name, c.user.ReadOnly, c.group, got, c.want)
		}
	}
}

// GroupsNamed takes only groups there are, and text that names groups.
func TestGroupsNamedCover(t *testing.T) {
	t.Parallel()
	known := []string{"dev", "ops"}
	if got, err := GroupsNamed("@dev, ops", known); err != nil || !slices.Equal(got, []string{"dev", "ops"}) {
		t.Errorf("known: %v %v", got, err)
	}
	if got, err := GroupsNamed("dev, ghost", known); got != nil || !strings.Contains(groupCoverErrText(err), "no group called ghost") {
		t.Errorf("unknown: %v %v", got, err)
	}
	if got, err := GroupsNamed("dev, a b!", known); got != nil || !refusedWith(err, refusal.RefusedInvalid) {
		t.Errorf("not a name: %v %v", got, err)
	}
}

// ReadersAmong: of those named, who is in the place to read alone, once.
func TestReadersAmongCover(t *testing.T) {
	t.Parallel()
	ac := groupCoverWiki(t)
	writeSpace(t, ac, "team", "members = owner:owns, member:writes, other:reads, @dev:reads\n")
	got := ac.ReadersAmong(ac.Settings(), SpacePlace("team"), []string{"other", "member", "ghost", "", "other", "owner", "viewer", "gone", "root"})
	if !slices.Equal(got, []string{"other", "viewer"}) {
		t.Errorf("readers: %v", got)
	}
}
