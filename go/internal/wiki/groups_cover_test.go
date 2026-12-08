package wiki

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// groupCoverWiki: a wiki with groups for the refusals of the group
// operations: dev owned by owner (member, viewer and the disabled gone in
// it too), lone with nobody owning it, all made of dev and owned by the
// admin root, seen owned by viewer, who may change nothing.
func groupCoverWiki(t *testing.T) *Wiki {
	t.Helper()
	wk, _ := configWiki(t, entriesUser("root", "role = admin\n")+
		entriesUser("owner", "groups = dev\n")+
		entriesUser("member", "groups = dev, lone\n")+
		entriesUser("other", "")+
		entriesUser("viewer", "role = viewer\ngroups = dev, seen\n")+
		entriesUser("gone", "groups = dev\ndisabled = yes\n")+
		"[group dev]\nowners = owner\n[group all]\nincludes = dev\nowners = root\n[group seen]\nowners = viewer\n")
	return wk
}

// groupCoverReadOnly: user as an asker who may only read (a read-only
// connection).
func groupCoverReadOnly(name string) Asker {
	a := AsUser(name)
	a.ReadOnly = true
	return a
}

// Each group operation refuses who may not do it, and what it names that
// is no user or no group, with the refusal it is answered by, and the
// settings file is as it was.
func TestGroupOpsRefuseCover(t *testing.T) {
	t.Parallel()
	wk := groupCoverWiki(t)
	root, owner, member, viewer := AsUser("root"), AsUser("owner"), AsUser("member"), AsUser("viewer")
	for _, c := range []struct {
		name string
		op   func() error
		kind Refusal
		says string
	}{
		{"make by a viewer", func() error { _, err := wk.MakeGroupOp(viewer, "ops", ""); return err }, RefusedReadOnly, ""},
		{"make read-only", func() error { _, err := wk.MakeGroupOp(groupCoverReadOnly("owner"), "ops", ""); return err }, RefusedReadOnly, ""},
		{"make by the disabled", func() error { _, err := wk.MakeGroupOp(AsUser("gone"), "ops", ""); return err }, RefusedReadOnly, ""},
		{"make by no user", func() error { _, err := wk.MakeGroupOp(AsUser("ghost"), "ops", ""); return err }, RefusedReadOnly, ""},
		{"make two names", func() error { _, err := wk.MakeGroupOp(owner, "dev2, ops", ""); return err }, RefusedInvalid, "isn't a group's name"},
		{"make with no user", func() error { _, err := wk.MakeGroupOp(owner, "ops", "member, ghost"); return err }, RefusedInvalid, `"ghost" is not a user`},
		{"make with no name", func() error { _, err := wk.MakeGroupOp(owner, "ops", "member, a b!"); return err }, RefusedInvalid, "is not a user"},
		{"people by a member", func() error { _, err := wk.GroupPeopleOp(member, "dev", "member", "member"); return err }, RefusedNotFound, ""},
		{"people by a viewer owner", func() error { _, err := wk.GroupPeopleOp(viewer, "seen", "viewer", "viewer"); return err }, RefusedNotFound, ""},
		{"people of no group", func() error { _, err := wk.GroupPeopleOp(root, "nogroup", "root", "root"); return err }, RefusedNotFound, ""},
		{"people of no name", func() error { _, err := wk.GroupPeopleOp(root, "Bad!", "root", "root"); return err }, RefusedNotFound, ""},
		{"people no user", func() error { _, err := wk.GroupPeopleOp(owner, "dev", "member, ghost", "owner"); return err }, RefusedInvalid, `"ghost" is not a user`},
		{"owners no user", func() error { _, err := wk.GroupPeopleOp(owner, "dev", "member", "owner, ghost"); return err }, RefusedInvalid, `"ghost" is not a user`},
		{"no owner left", func() error { _, err := wk.GroupPeopleOp(owner, "dev", "member, owner", ""); return err }, RefusedInvalid, "keeps an owner"},
		{"leave as its owner", func() error { return wk.LeaveGroupOp(owner, "dev") }, RefusedNotFound, ""},
		{"leave as an admin owner", func() error { return wk.LeaveGroupOp(root, "all") }, RefusedNotFound, ""},
		{"leave not in it", func() error { return wk.LeaveGroupOp(AsUser("other"), "dev") }, RefusedNotFound, ""},
		{"leave as a viewer", func() error { return wk.LeaveGroupOp(viewer, "dev") }, RefusedNotFound, ""},
		{"leave as the disabled", func() error { return wk.LeaveGroupOp(AsUser("gone"), "dev") }, RefusedNotFound, ""},
		{"leave read-only", func() error { return wk.LeaveGroupOp(groupCoverReadOnly("member"), "dev") }, RefusedNotFound, ""},
		{"leave one without owners", func() error { return wk.LeaveGroupOp(member, "lone") }, RefusedNotFound, ""},
		{"leave one in by another", func() error { return wk.LeaveGroupOp(member, "all") }, RefusedNotFound, ""},
		{"leave no name", func() error { return wk.LeaveGroupOp(member, "Bad!") }, RefusedNotFound, ""},
		{"rename by a member", func() error { _, err := wk.RenameGroupOp(member, "dev", "ops"); return err }, RefusedNotFound, ""},
		{"rename by a viewer owner", func() error { _, err := wk.RenameGroupOp(viewer, "seen", "ops"); return err }, RefusedNotFound, ""},
		{"rename no group", func() error { _, err := wk.RenameGroupOp(root, "nogroup", "ops"); return err }, RefusedNotFound, ""},
		{"rename to itself", func() error { _, err := wk.RenameGroupOp(owner, "dev", "dev"); return err }, RefusedUnchanged, "called dev already"},
		{"remove by a member", func() error { return wk.RemoveGroupOp(member, "dev") }, RefusedNotFound, ""},
		{"remove by a viewer owner", func() error { return wk.RemoveGroupOp(viewer, "seen") }, RefusedNotFound, ""},
		{"remove no group", func() error { return wk.RemoveGroupOp(root, "nogroup") }, RefusedNotFound, ""},
		{"remove one included", func() error { return wk.RemoveGroupOp(owner, "dev") }, RefusedConflict, "made of dev"},
	} {
		before := groupCoverSettingsText(t, wk)
		err := c.op()
		if !refusedWith(err, c.kind) || !strings.Contains(groupCoverErrText(err), c.says) {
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
func groupCoverSettingsText(t *testing.T, wk *Wiki) string {
	t.Helper()
	b, err := os.ReadFile(wk.ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// MayLeave: only one whose own groups name the group, who may write, of a
// group with owners that they don't manage.
func TestMayLeaveCover(t *testing.T) {
	t.Parallel()
	wk := groupCoverWiki(t)
	s := wk.LatestSettings()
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
		if got := wk.MayLeave(s, c.user, c.group); got != c.want {
			t.Errorf("MayLeave(%s read-only %v, %s) = %v, want %v", c.user.Name, c.user.ReadOnly, c.group, got, c.want)
		}
	}
}

// Leaving a group takes its name off the one who leaves, and off nobody
// else.
func TestLeaveGroupOpCover(t *testing.T) {
	t.Parallel()
	wk := groupCoverWiki(t)
	if err := wk.LeaveGroupOp(AsUser("member"), "dev"); err != nil {
		t.Fatal(err)
	}
	s := wk.LatestSettings()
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
	if err := wk.GroupKept(wk.LatestSettings(), AsUser("owner"), "dev"); !refusedWith(err, RefusedConflict) {
		t.Fatalf("GroupKept for its owner: %v", err)
	}
	if err := wk.RemoveGroupOp(AsUser("root"), "dev"); err != nil {
		t.Fatal(err)
	}
	s := wk.LatestSettings()
	if slices.Contains(KnownGroups(s), "dev") || slices.Contains(s.Includes["all"], "dev") || s.MemberOf("member", "all") {
		t.Errorf("dev is left: known %v, all includes %v, member in %v", KnownGroups(s), s.Includes["all"], s.GroupsOf("member"))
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
	if got, err := GroupsNamed("dev, a b!", known); got != nil || !refusedWith(err, RefusedInvalid) {
		t.Errorf("not a name: %v %v", got, err)
	}
}

// MemberChoices: an admin is offered every user and group, another user
// the users a task can be given and their own groups, and nothing to who
// may not make a space or in sharing mode.
func TestMemberChoicesCover(t *testing.T) {
	t.Parallel()
	wk := groupCoverWiki(t)
	s := wk.Settings()
	admin := wk.MemberChoices(&Req{User: AsUser("root")})
	if !admin.All || !slices.Equal(admin.Users, entryUsers(s)) || !slices.Equal(admin.Groups, KnownGroups(s)) || !slices.Contains(admin.Groups, "seen") {
		t.Errorf("admin: %+v", admin)
	}
	mine := wk.MemberChoices(&Req{User: AsUser("member")})
	if mine.All || !slices.Equal(mine.Users, s.AssignableUsers()) || slices.Contains(mine.Users, "gone") ||
		!slices.Equal(mine.Groups, []string{"all", "dev", "lone"}) {
		t.Errorf("member: %+v", mine)
	}
	for _, rq := range []*Req{
		{User: AsUser("viewer")}, {User: AsUser("gone")}, {User: groupCoverReadOnly("member")},
		{User: AsUser(Visitor)}, {User: AsUser("root"), Sharing: true},
	} {
		if got := wk.MemberChoices(rq); got.All || got.Users != nil || got.Groups != nil {
			t.Errorf("%s (read-only %v, sharing %v): %+v", rq.User.Name, rq.User.ReadOnly, rq.Sharing, got)
		}
	}
}

// A task's files have no member list: their people are who sees the task,
// asked one by one (placePeople, usersWhere); a private task's, its user.
func TestTaskFilesPeopleCover(t *testing.T) {
	t.Parallel()
	wk := groupCoverWiki(t)
	own := newTestTask(t, wk, "member", "mine", true)
	if got := wk.PlaceSeers(PlaceOfTask(own.ID)); !slices.Equal(got, []string{"member"}) {
		t.Errorf("a private task's files: %v", got)
	}
	if wk.writesIn(wk.Settings(), PlaceOfTask(own.ID), "other") || !wk.writesIn(wk.Settings(), PlaceOfTask(own.ID), "member") {
		t.Error("who writes at a private task's files")
	}
}

// readersAmong: of those named, who is in the place to read alone, once.
func TestReadersAmongCover(t *testing.T) {
	t.Parallel()
	wk := groupCoverWiki(t)
	writeSpace(t, wk, "team", "members = owner:owns, member:writes, other:reads, @dev:reads\n")
	got := wk.readersAmong(wk.Settings(), spacePlace("team"), []string{"other", "member", "ghost", "", "other", "owner", "viewer", "gone", "root"})
	if !slices.Equal(got, []string{"other", "viewer"}) {
		t.Errorf("readers: %v", got)
	}
}

// A group's entry takes in who is in the group (by way of what it is made
// of too), never the disabled; an entry of no kind takes in no one.
func TestGroupEntryTakesInCover(t *testing.T) {
	t.Parallel()
	wk := groupCoverWiki(t)
	s := wk.Settings()
	for _, c := range []struct {
		e    memberEntry
		name string
		want bool
	}{
		{memberEntry{aGroup, "dev", SpaceReads}, "member", true},
		{memberEntry{aGroup, "all", SpaceReads}, "member", true},
		{memberEntry{aGroup, "dev", SpaceReads}, "other", false},
		{memberEntry{aGroup, "dev", SpaceReads}, "gone", false},
		{memberEntry{aGroup, "dev", SpaceReads}, "", false},
		{memberEntry{}, "member", false},
		{memberEntry{}, "root", false},
	} {
		if got := c.e.takesIn(s, c.name); got != c.want {
			t.Errorf("%+v takes in %q: %v, want %v", c.e, c.name, got, c.want)
		}
	}
}
