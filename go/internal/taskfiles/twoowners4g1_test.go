package taskfiles

import (
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/taskmodel"
)

// twoOwners4g1Owners: each task of tasks as "id owner" (the owner's
// String), in their order.
func twoOwners4g1Owners(tasks []*Task) []string {
	out := []string{}
	for _, t := range tasks {
		out = append(out, t.ID+" "+t.Owner.String())
	}
	return out
}

// A task in two owners' files (a move between them stopped after its
// new file and before its old one: today's barrier after a kill, a
// task moved across stores between its two rounds) is read per owner,
// each owner's files deduplicated on their own (unique) but not across
// owners: who sees both owners (alice: the shared tasks and her own)
// lists it twice, once as each owner's; who sees one (bob) once, as
// that owner's; Find gives the copy of the first owner it looks at.
// The next write of it by who sees both files it once, at the owner
// the write gives it, the other copy dropped.
func TestTaskInTwoOwnersFilesAsReadAndWritten(t *testing.T) {
	f := newStore(t, "alice", "bob")
	shared, mine := taskmodel.SharedOwner(), taskmodel.UserOwner("alice")
	s1, m1 := task("s1", shared, ""), task("m1", shared, "")
	if err := durableMovesWrite(f, []*Task{s1, m1}, nil); err != nil {
		t.Fatal(err)
	}
	f.putTasks(t, filepath.Join(f.Dir(mine), "tasks.json"), []*Task{task("m1", mine, "")})

	alice := twoOwners4g1Owners(f.Open(asker.User("alice")))
	if n := len(slices.DeleteFunc(slices.Clone(alice), func(s string) bool { return s[:2] != "m1" })); n != 2 {
		t.Errorf("alice lists %q: want m1 twice, once as each owner's", alice)
	}
	if bob := twoOwners4g1Owners(f.Open(asker.User("bob"))); !slices.Equal(bob, []string{"s1 " + shared.String(), "m1 " + shared.String()}) {
		t.Errorf("bob lists %q: want m1 once, the shared copy", bob)
	}
	if got := f.Find("m1"); got == nil {
		t.Error("Find: none")
	}

	m1 = task("m1", mine, "")
	m1.Title = "Task m1, moved"
	if err := durableMovesWrite(f, []*Task{s1, m1}, nil); err != nil {
		t.Fatal(err)
	}
	if got := twoOwners4g1Owners(f.Open(asker.User("alice"))); !slices.Equal(got, []string{"s1 " + shared.String(), "m1 " + mine.String()}) {
		t.Errorf("after the next write alice lists %q: want m1 once, hers", got)
	}
	if ids := f.ids(t, "main/_tasks/tasks.json"); !slices.Equal(ids, []string{"s1"}) {
		t.Errorf("the shared file holds %q after the next write", ids)
	}
}
