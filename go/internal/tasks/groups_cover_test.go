package tasks

// Who a task's files are for (PlaceSeers, WritesIn).

import (
	"slices"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// groupCoverWiki: a wiki with groups for the refusals of the group
// operations: dev owned by owner (member, viewer and the disabled gone in
// it too), lone with nobody owning it, all made of dev and owned by the
// admin root, seen owned by viewer, who may change nothing.
func groupCoverWiki(t *testing.T) *Tasks {
	t.Helper()
	cn, _ := configContent(t, storetest.EntriesUser("root", "role = admin\n")+
		storetest.EntriesUser("owner", "groups = dev\n")+
		storetest.EntriesUser("member", "groups = dev, lone\n")+
		storetest.EntriesUser("other", "")+
		storetest.EntriesUser("viewer", "role = viewer\ngroups = dev, seen\n")+
		storetest.EntriesUser("gone", "groups = dev\ndisabled = yes\n")+
		"[group dev]\nowners = owner\n[group all]\nincludes = dev\nowners = root\n[group seen]\nowners = viewer\n")
	return cn
}

// A task's files have no member list: their people are who sees the task,
// asked one by one (PlacePeople, UsersWhere); a private task's, its user.
func TestTaskFilesPeopleCover(t *testing.T) {
	t.Parallel()
	cn := groupCoverWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	own := newTestTask(t, ph, cn, "member", "mine", true)
	if got := cn.PlaceSeers(place.PlaceOfTask(own.ID, own.Owner)); !slices.Equal(got, []string{"member"}) {
		t.Errorf("a private task's files: %v", got)
	}
	if cn.WritesIn(cn.Settings(), place.PlaceOfTask(own.ID, own.Owner), "other") || !cn.WritesIn(cn.Settings(), place.PlaceOfTask(own.ID, own.Owner), "member") {
		t.Error("who writes at a private task's files")
	}
}
