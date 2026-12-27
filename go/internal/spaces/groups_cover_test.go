package spaces

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// groupCoverWiki: a wiki with groups for the refusals of the group
// operations: dev owned by owner (member, viewer and the disabled gone in
// it too), lone with nobody owning it, all made of dev and owned by the
// admin root, seen owned by viewer, who may change nothing.
func groupCoverWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk, _ := spacesConfig(t, spacesEntriesUser("root", "role = admin\n")+
		spacesEntriesUser("owner", "groups = dev\n")+
		spacesEntriesUser("member", "groups = dev, lone\n")+
		spacesEntriesUser("other", "")+
		spacesEntriesUser("viewer", "role = viewer\ngroups = dev, seen\n")+
		spacesEntriesUser("gone", "groups = dev\ndisabled = yes\n")+
		"[group dev]\nowners = owner\n[group all]\nincludes = dev\nowners = root\n[group seen]\nowners = viewer\n")
	return wk
}

// groupCoverReadOnly: user as an asker who may only read (a read-only
// connection).
func groupCoverReadOnly(name string) access.Asker {
	a := access.AsUser(name)
	a.ReadOnly = true
	return a
}

// Each group operation refuses who may not do it, and what it names that
// is no user or no group, with the refusal it is answered by, and the
// settings file is as it was.
func TestGroupOpsRefuseCover(t *testing.T) {
	t.Parallel()
	wk := groupCoverWiki(t)
	root, owner, member, viewer := access.AsUser("root"), access.AsUser("owner"), access.AsUser("member"), access.AsUser("viewer")
	for _, c := range []struct {
		name string
		op   func() error
		kind refusal.Refusal
		says string
	}{
		{"make by a viewer", func() error { _, err := wk.MakeGroupOp(viewer, "ops", ""); return err }, refusal.RefusedReadOnly, ""},
		{"make read-only", func() error { _, err := wk.MakeGroupOp(groupCoverReadOnly("owner"), "ops", ""); return err }, refusal.RefusedReadOnly, ""},
		{"make by the disabled", func() error { _, err := wk.MakeGroupOp(access.AsUser("gone"), "ops", ""); return err }, refusal.RefusedReadOnly, ""},
		{"make by no user", func() error { _, err := wk.MakeGroupOp(access.AsUser("ghost"), "ops", ""); return err }, refusal.RefusedReadOnly, ""},
		{"make two names", func() error { _, err := wk.MakeGroupOp(owner, "dev2, ops", ""); return err }, refusal.RefusedInvalid, "isn't a group's name"},
		{"make with no user", func() error { _, err := wk.MakeGroupOp(owner, "ops", "member, ghost"); return err }, refusal.RefusedInvalid, `"ghost" is not a user`},
		{"make with no name", func() error { _, err := wk.MakeGroupOp(owner, "ops", "member, a b!"); return err }, refusal.RefusedInvalid, "is not a user"},
		{"people by a member", func() error { _, err := wk.GroupPeopleOp(member, "dev", GroupShown{}, "member", "member"); return err }, refusal.RefusedNotFound, ""},
		{"people by a viewer owner", func() error { _, err := wk.GroupPeopleOp(viewer, "seen", GroupShown{}, "viewer", "viewer"); return err }, refusal.RefusedNotFound, ""},
		{"people of no group", func() error { _, err := wk.GroupPeopleOp(root, "nogroup", GroupShown{}, "root", "root"); return err }, refusal.RefusedNotFound, ""},
		{"people of no name", func() error { _, err := wk.GroupPeopleOp(root, "Bad!", GroupShown{}, "root", "root"); return err }, refusal.RefusedNotFound, ""},
		{"people no user", func() error {
			_, err := wk.GroupPeopleOp(owner, "dev", GroupShown{}, "member, ghost", "owner")
			return err
		}, refusal.RefusedInvalid, `"ghost" is not a user`},
		{"owners no user", func() error {
			_, err := wk.GroupPeopleOp(owner, "dev", GroupShown{}, "member", "owner, ghost")
			return err
		}, refusal.RefusedInvalid, `"ghost" is not a user`},
		{"no owner left", func() error { _, err := wk.GroupPeopleOp(owner, "dev", GroupShown{}, "member, owner", ""); return err }, refusal.RefusedInvalid, "keeps an owner"},
		{"leave as its owner", func() error { return wk.LeaveGroupOp(owner, "dev") }, refusal.RefusedNotFound, ""},
		{"leave as an admin owner", func() error { return wk.LeaveGroupOp(root, "all") }, refusal.RefusedNotFound, ""},
		{"leave not in it", func() error { return wk.LeaveGroupOp(access.AsUser("other"), "dev") }, refusal.RefusedNotFound, ""},
		{"leave as a viewer", func() error { return wk.LeaveGroupOp(viewer, "dev") }, refusal.RefusedNotFound, ""},
		{"leave as the disabled", func() error { return wk.LeaveGroupOp(access.AsUser("gone"), "dev") }, refusal.RefusedNotFound, ""},
		{"leave read-only", func() error { return wk.LeaveGroupOp(groupCoverReadOnly("member"), "dev") }, refusal.RefusedNotFound, ""},
		{"leave one without owners", func() error { return wk.LeaveGroupOp(member, "lone") }, refusal.RefusedNotFound, ""},
		{"leave one in by another", func() error { return wk.LeaveGroupOp(member, "all") }, refusal.RefusedNotFound, ""},
		{"leave no name", func() error { return wk.LeaveGroupOp(member, "Bad!") }, refusal.RefusedNotFound, ""},
		{"rename by a member", func() error { _, err := wk.RenameGroupOp(member, "dev", "", "ops"); return err }, refusal.RefusedNotFound, ""},
		{"rename by a viewer owner", func() error { _, err := wk.RenameGroupOp(viewer, "seen", "", "ops"); return err }, refusal.RefusedNotFound, ""},
		{"rename no group", func() error { _, err := wk.RenameGroupOp(root, "nogroup", "", "ops"); return err }, refusal.RefusedNotFound, ""},
		{"rename to itself", func() error { _, err := wk.RenameGroupOp(owner, "dev", "", "dev"); return err }, refusal.RefusedUnchanged, "called dev already"},
		{"remove by a member", func() error { return wk.RemoveGroupOp(member, "dev", "") }, refusal.RefusedNotFound, ""},
		{"remove by a viewer owner", func() error { return wk.RemoveGroupOp(viewer, "seen", "") }, refusal.RefusedNotFound, ""},
		{"remove no group", func() error { return wk.RemoveGroupOp(root, "nogroup", "") }, refusal.RefusedNotFound, ""},
		{"includes by an owner", func() error { _, _, err := wk.GroupIncludesOp(owner, "ops", "dev", nil); return err }, refusal.RefusedNotFound, ""},
		{"includes of no name", func() error { _, _, err := wk.GroupIncludesOp(root, "Bad!", "dev", nil); return err }, refusal.RefusedInvalid, "isn't a group's name"},
		{"includes no group", func() error { _, _, err := wk.GroupIncludesOp(root, "ops", "dev, nogroup", nil); return err }, refusal.RefusedInvalid, "nogroup"},
		{"includes, the new name taken", func() error { _, _, err := wk.GroupIncludesOp(root, "all", "seen", nil); return err }, refusal.RefusedExists, "There is a group all already"},
		{"includes of a group gone", func() error {
			_, _, err := wk.GroupIncludesOp(root, "nogroup", "dev", &GroupShown{})
			return err
		}, refusal.RefusedConflict, "the group nogroup isn't as it was"},
		{"a user's groups by an owner", func() error { return wk.UserGroupsOp(owner, "other", "", "dev") }, refusal.RefusedNotFound, ""},
		{"a user's groups, no user", func() error { return wk.UserGroupsOp(root, "ghost", "", "dev") }, refusal.RefusedNotFound, ""},
		{"a user's groups, no group", func() error { return wk.UserGroupsOp(root, "other", "", "dev, nogroup") }, refusal.RefusedInvalid, "nogroup"},
		{"a user's groups by names alone", func() error { return wk.UserGroupsOp(root, "member", "dev, lone", "dev") }, refusal.RefusedConflict, "the groups of member aren't those"},
		{"remove one included", func() error { return wk.RemoveGroupOp(owner, "dev", "") }, refusal.RefusedConflict, "made of dev"},
	} {
		before := groupCoverSettingsText(t, wk)
		err := c.op()
		if !spacesRefusedWith(err, c.kind) || !strings.Contains(groupCoverErrText(err), c.says) {
			t.Errorf("%s: %v, want a refusal of kind %v saying %q", c.name, err, c.kind, c.says)
		}
		if after := groupCoverSettingsText(t, wk); after != before {
			t.Errorf("%s: the settings changed:\n%s", c.name, after)
		}
	}
}

// groupCoverErrText: err's text, "" for none.
func groupCoverErrText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// groupCoverSettingsText: the settings file as it is now.
func groupCoverSettingsText(t *testing.T, wk *spacesTestWiki) string {
	t.Helper()
	b, err := spacesReadFile(t, wk, wk.ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Leaving a group takes its name off the one who leaves, and off nobody
// else.
func TestLeaveGroupOpCover(t *testing.T) {
	t.Parallel()
	wk := groupCoverWiki(t)
	if err := wk.LeaveGroupOp(access.AsUser("member"), "dev"); err != nil {
		t.Fatal(err)
	}
	s := wk.Settings()
	if !slices.Equal(s.Users["member"].Groups, []string{"lone"}) || s.MemberOf("member", "dev") || s.MemberOf("member", "all") {
		t.Errorf("member after leaving dev: %v, in %v", s.Users["member"].Groups, s.GroupsOf("member"))
	}
	if !slices.Equal(s.Users["owner"].Groups, []string{"dev"}) || !slices.Equal(s.Users["viewer"].Groups, []string{"dev", "seen"}) ||
		!slices.Equal(s.Owners["dev"], []string{"owner"}) {
		t.Errorf("the others changed: owner %v, viewer %v, owners %v", s.Users["owner"].Groups, s.Users["viewer"].Groups, s.Owners["dev"])
	}
}

// An admin may end a group another group is made of (GroupKept), which
// takes it out of that group too.
func TestAdminRemovesIncludedGroupCover(t *testing.T) {
	t.Parallel()
	wk := groupCoverWiki(t)
	if err := wk.GroupKept(wk.Settings(), access.AsUser("owner"), "dev"); !spacesRefusedWith(err, refusal.RefusedConflict) {
		t.Fatalf("GroupKept for its owner: %v", err)
	}
	if err := wk.RemoveGroupOp(access.AsUser("root"), "dev", ""); err != nil {
		t.Fatal(err)
	}
	s := wk.Settings()
	if slices.Contains(access.KnownGroups(s), "dev") || slices.Contains(s.Includes["all"], "dev") || s.MemberOf("member", "all") {
		t.Errorf("dev is left: known %v, all includes %v, member in %v", access.KnownGroups(s), s.Includes["all"], s.GroupsOf("member"))
	}
}

// MemberChoices: an admin is offered every user and group, another user
// the users a task can be given and their own groups (none to who is in
// no group), and nothing to who may not make a space.
func TestMemberChoicesCover(t *testing.T) {
	t.Parallel()
	wk := groupCoverWiki(t)
	s := wk.Settings()
	admin := wk.MemberChoices(&shared.Req{User: access.AsUser("root")})
	if !admin.All || !slices.Equal(admin.Users, entryUsers(s)) || !slices.Equal(admin.Groups, access.KnownGroups(s)) || !slices.Contains(admin.Groups, "seen") {
		t.Errorf("admin: %+v", admin)
	}
	if sharing := wk.MemberChoices(&shared.Req{User: access.AsUser("root"), Sharing: true}); !reflect.DeepEqual(sharing, admin) {
		t.Errorf("admin, sharing: %+v", sharing)
	}
	mine := wk.MemberChoices(&shared.Req{User: access.AsUser("member")})
	if mine.All || !slices.Equal(mine.Users, s.AssignableUsers()) || slices.Contains(mine.Users, "gone") ||
		!slices.Equal(mine.Groups, []string{"all", "dev", "lone"}) {
		t.Errorf("member: %+v", mine)
	}
	if none := wk.MemberChoices(&shared.Req{User: access.AsUser("other")}); none.All || !slices.Equal(none.Users, s.AssignableUsers()) || len(none.Groups) != 0 {
		t.Errorf("in no group: %+v", none)
	}
	for _, rq := range []*shared.Req{
		{User: access.AsUser("viewer")}, {User: access.AsUser("gone")}, {User: groupCoverReadOnly("member")},
		{User: access.AsUser(store.Visitor)},
	} {
		if got := wk.MemberChoices(rq); got.All || got.Users != nil || got.Groups != nil {
			t.Errorf("%s (read-only %v): %+v", rq.User.Name, rq.User.ReadOnly, got)
		}
	}
}

// MemberChoices offers nothing to an asker with no name, on a wiki with
// users or without them yet: MayMakeSpace refuses them, the wiki's users
// aside.
func TestMemberChoicesOfNoName(t *testing.T) {
	t.Parallel()
	wk := groupCoverWiki(t)
	if got := wk.MemberChoices(&shared.Req{User: access.AsUser("")}); got.All || got.Users != nil || got.Groups != nil {
		t.Errorf("no name, with users: %+v", got)
	}
	bare := testSpaces(t, nil)
	if got := bare.MemberChoices(&shared.Req{User: access.AsUser("")}); got.All || got.Users != nil || got.Groups != nil {
		t.Errorf("no name, without users: %+v", got)
	}
}
