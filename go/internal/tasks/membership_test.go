package tasks

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// membersWiki: a wiki whose users are in groups every way there is: alice
// in two (dev, ops) and, as dev is part of it, in product; bob in design
// and so in product; carol in dev but disabled; dana an admin in none; vera
// a viewer in ops; and the group old, which nobody is in.
func membersWiki(t *testing.T) *Tasks {
	t.Helper()
	cn := testTasks(t, nil)
	withGroups(t, cn, map[string][]string{"product": {"dev", "design"}, "old": {}}, "alice:dev,ops", "bob:design", "carol:dev", "dana", "vera:ops")
	cn.Settings().Users["dana"].Role = people.RoleAdmin
	cn.Settings().Users["vera"].Role = people.RoleViewer
	cn.Settings().Users["carol"].Disabled = true
	return cn
}

// Who sees a task is in the place of its files: before there is a task,
// who put the first file there, if their private place is there for them.
func TestWhoSeesATaskIsInItsFilesPlace(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	devList, err := cn.CreateListOp(ph, access.AsUser("alice"), "devwork", false, false, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	shared, private, devs := newTestTask(t, ph, cn, "alice", "Shared", false), newTestTask(t, ph, cn, "alice", "Hers", true), newTestTask(t, ph, cn, "alice", "Dev's", false, "list", devList)
	const unsaved = "0a1b2c3d-0000-4000-8000-00000000abcd"
	if !cn.ClaimUnsaved(access.AsUser("alice"), unsaved) {
		t.Fatal("no claim")
	}
	alice := access.AsUser("alice")
	for _, c := range []struct {
		name string
		user access.Asker
		in   string // the tasks whose files' place they are in
	}{
		{"alice", alice, "shared private devs unsaved"},
		{"bob", access.AsUser("bob"), "shared"},
		{"carol, disabled", access.AsUser("carol"), ""},
		{"a visitor", access.AsUser(store.Visitor), ""},
		{"alice's, without her private place", access.Asker{Name: "alice", NoPrivate: true}, "shared devs"},
		{"alice's, with no group", alice.WithSpaces([]string{"main"}), "shared private unsaved"},
	} {
		var got []string
		for _, f := range []struct{ name, id string }{{"shared", shared.ID}, {"private", private.ID}, {"devs", devs.ID}, {"unsaved", unsaved}} {
			p := place.PlaceOfTask(f.id)
			if cn.Member(p, c.user).In() != cn.SeesTaskFiles(c.user, f.id) || cn.Sees(p, c.user) != cn.SeesTaskFiles(c.user, f.id) || cn.Own(p, c.user) || cn.Theirs(p, c.user) {
				t.Errorf("%s, the files of %s: member, sees and SeesTaskFiles differ, or it is their own", c.name, f.name)
			}
			if cn.Member(p, c.user).In() {
				got = append(got, f.name)
			}
		}
		if strings.Join(got, " ") != c.in {
			t.Errorf("%s is in the files' place of %q, want %q", c.name, got, c.in)
		}
	}
}

// The start's mend looks at the claims an earlier run left (KeepUnsaved):
// one whose id a task has by then ends.
func TestTheStartsMendEndsAClaimOfATasksId(t *testing.T) {
	cn := membersWiki(t)
	const id = "0a1b2c3d-0000-4000-8000-00000000abce"
	if !cn.ClaimUnsaved(access.AsUser("alice"), id) {
		t.Fatal("no claim")
	}
	storeByHandAt(t, cn, cn.TaskFiles.OpenPath(taskmodel.SharedOwner()), `[{"id":"`+id+`","title":"Water","created_at":"2026-01-01T00:00:00Z"}]`)
	cn.MendTaskFiles()
	if by, err := cn.UnsavedBy(id); by != "" || err != nil {
		t.Errorf("still claimed by %q", by)
	}
}
