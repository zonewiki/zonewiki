package access

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// taskMoveSettledFile: the file name of the tasks of the space key.
func taskMoveSettledFile(ac *Access, key, name string) string {
	return filepath.Join(ac.Cfg.Data, key, "_tasks", name)
}

// taskMoveSettledOps: m1 moved from dev to ops by alice, stopped after
// ops's part, then edited there and ops's history begun anew, so a start
// can't tell by it what became of the move. Bob reads dev, carol ops, alice
// both, root, an admin, neither; all read main.
func taskMoveSettledOps(t *testing.T) *Access {
	t.Helper()
	ac := taskMove4g1Access(t)
	withGroups(t, ac, nil, "alice:dev,ops", "bob:dev", "carol:ops", "root")
	ac.Settings().Users["root"].Role = people.RoleAdmin
	ac.SplitStores([]storage.StoreKey{"main", "dev", "ops"})
	storetest.GitOn(t, ac.Store)
	dev, ops := taskmodel.SpaceOwner("dev"), taskmodel.SpaceOwner("ops")
	write := func(m1 Owner) error {
		lockRead(ac.TaskFiles, "alice")
		defer ac.TaskFiles.Unlock()
		return ac.TaskFiles.WriteOpenLocked(AsUser("alice"), []*Task{
			{ID: "s1", Title: "Stays", Owner: dev}, {ID: "x1", Title: "Other", Owner: ops}, {ID: "m1", Title: "Moves", Owner: m1},
		}, "Move task")
	}
	mustDo(t, write(dev))
	taskMoveGone(t, ac, 1, func() error { return write(ops) })
	taskMoveGoneSub(t, taskMoveSettledFile(ac, "ops", "tasks.json"), "Moves", "Secret now")
	taskMove4g1Git(t, ac, "ops", "checkout", "-q", "--orphan", "fresh")
	taskMove4g1Git(t, ac, "ops", "add", "-A")
	taskMove4g1Git(t, ac, "ops", "-c", "user.name=a", "-c", "user.email=a@zone", "commit", "-q", "-m", "All")
	return ac
}

// A start found m1 in its new space; carol, who doesn't read the old one,
// then moves it on, or deletes it: no one reads the old copy again, not after
// the next start either, ops closed before it or not, and the write that drops
// it closes the record.
func TestTaskMoveSettledStaysHidden(t *testing.T) {
	for _, name := range []string{"moved on", "deleted", "moved on, closed", "deleted, closed"} {
		t.Run(name, func(t *testing.T) {
			deleted := strings.HasPrefix(name, "deleted")
			ac := taskMoveSettledOps(t)
			taskMove4g3Start(t, ac)
			ac.TaskFiles.Lock()
			active, closed, err := ac.TaskFiles.ReadTaskForWriteLocked(AsUser("carol"), taskmodel.TaskRef{ID: "m1"})
			mustDo(t, err)
			if i := slices.IndexFunc(active, func(x *Task) bool { return x.ID == "m1" }); deleted {
				active = slices.Delete(active, i, i+1)
			} else {
				active[i].Owner = taskmodel.SharedOwner()
			}
			err = ac.TaskFiles.WriteBothLocked(AsUser("carol"), active, closed, "Change m1")
			ac.TaskFiles.Unlock()
			mustDo(t, err)
			want := taskmodel.SharedOwner().String() + " Secret now"
			if deleted {
				want = ""
			}
			check := func(when string, records int) {
				t.Helper()
				for _, who := range []string{"alice", "bob", "carol", "root"} {
					if got := taskMoveGoneM1(ac, who); got != want {
						t.Errorf("%s: %s reads m1 as %q, want %q", when, who, got, want)
					}
				}
				if n := len(taskMove4g1Intents(t, ac)); n != records {
					t.Errorf("%s: %d records, want %d", when, n, records)
				}
			}
			check("changed", 1)
			if strings.HasSuffix(name, "closed") {
				writeSpaceFile(t, ac, "ops", "members = @ops:writes\nended = yes\n")
			}
			taskMove4g3Start(t, ac)
			check("the next start", 1)
			taskMove4g3Edit(t, ac, "Stays, retitled")
			check("dev written", 0)
			if got := taskMove4g1Ids(t, ac, "dev/_tasks/tasks.json"); got != "s1" {
				t.Errorf("dev's file holds %q, want s1 alone", got)
			}
		})
	}
}

// taskMoveSettledGone: m1 moved from main to dev, stopped after dev's part,
// and dev's file taken away by hand, its bytes returned.
func taskMoveSettledGone(t *testing.T) (*Access, []byte) {
	t.Helper()
	ac := taskMove4g1Access(t)
	taskMoveGone(t, ac, 1, func() error { return taskMove4g1Write(ac, taskmodel.SpaceOwner("dev"), "Moves") })
	path := taskMoveSettledFile(ac, "dev", "tasks.json")
	b, err := os.ReadFile(path)
	mustDo(t, err)
	mustDo(t, os.Remove(path))
	return ac, b
}

// A new copy a start didn't find shows the old one; put back by hand, both
// are read until the next start, which hides the old one for good, the new
// one taken away again or not.
func TestTaskMoveSettledOncePutBack(t *testing.T) {
	ac, b := taskMoveSettledGone(t)
	path := taskMoveSettledFile(ac, "dev", "tasks.json")
	main := taskmodel.SharedOwner().String() + " Moves"
	dev := taskmodel.SpaceOwner("dev").String() + " Moves"
	both := []string{main, dev}
	slices.Sort(both)
	for _, step := range []struct {
		when       string
		do         func()
		alice, bob string
	}{
		{"not found", func() { taskMove4g3Start(t, ac) }, main, main},
		{"put back", func() { mustDo(t, os.WriteFile(path, b, 0o644)) }, both[0] + ", " + both[1], main},
		{"found", func() { taskMove4g3Start(t, ac) }, dev, ""},
		{"gone again", func() { mustDo(t, os.Remove(path)) }, "", ""},
		{"gone, the next start", func() { taskMove4g3Start(t, ac) }, "", ""},
	} {
		step.do()
		if alice, bob := taskMoveGoneM1(ac, "alice"), taskMoveGoneM1(ac, "bob"); alice != step.alice || bob != step.bob {
			t.Errorf("%s: alice reads m1 as %q, bob as %q; want %q and %q", step.when, alice, bob, step.alice, step.bob)
		}
	}
}

// Taken out of dev on purpose, as dev's history tells the first start: main's
// copy, whose removal is left, stays hidden also once dev's file and history
// say nothing any more.
func TestTaskMoveSettledTakenOutOnPurpose(t *testing.T) {
	ac := taskMove4g1Access(t)
	taskMoveGone(t, ac, 1, func() error { return taskMove4g1Write(ac, taskmodel.SpaceOwner("dev"), "Moves") })
	taskMoveGoneSub(t, taskMoveSettledFile(ac, "main", "tasks.json"), "Stays", "Stays by hand")
	path := taskMoveSettledFile(ac, "dev", "tasks.json")
	mustDo(t, os.WriteFile(path, []byte(`[{"id":"d1","title":"Dev's"}]`+"\n"), 0o644))
	taskMoveGoneCommit(t, ac, "add", "-A")
	for _, when := range []string{"the first start", "dev's file gone"} {
		taskMove4g3Start(t, ac)
		if alice, bob := taskMoveGoneM1(ac, "alice"), taskMoveGoneM1(ac, "bob"); alice != "" || bob != "" {
			t.Errorf("%s: alice reads m1 as %q, bob as %q; want none", when, alice, bob)
		}
		if when == "the first start" {
			mustDo(t, os.Remove(path))
		}
	}
}

// Whether dev holds m1 can't be told at a start, as a file of it can't be
// read: what an earlier start noted stays, else main's copy is hidden; the
// next start that can read them settles it.
func TestTaskMoveSettledWaitsForAReadableFile(t *testing.T) {
	for name, noted := range map[string]bool{"nothing noted": false, "noted not there": true} {
		t.Run(name, func(t *testing.T) {
			ac, _ := taskMoveSettledGone(t)
			main := taskmodel.SharedOwner().String() + " Moves"
			if noted {
				taskMove4g3Start(t, ac)
			}
			closed := taskMoveSettledFile(ac, "dev", "closed.json")
			mustDo(t, os.WriteFile(closed, []byte("not a task list"), 0o644))
			taskMove4g3Start(t, ac)
			if got, want := taskMoveGoneM1(ac, "bob"), map[bool]string{true: main}[noted]; got != want {
				t.Errorf("unreadable: bob reads m1 as %q, want %q", got, want)
			}
			mustDo(t, os.Remove(closed))
			taskMove4g3Start(t, ac)
			if got := taskMoveGoneM1(ac, "bob"); got != main {
				t.Errorf("readable: bob reads m1 as %q, want %q", got, main)
			}
		})
	}
}

// Two tasks moved from main to dev one after the other, both moves stopped
// after dev's part: after a start each is dev's alone, and the next write of
// main leaves no record of either.
func TestTaskMoveSettledTwoOfOneFile(t *testing.T) {
	ac := taskMove4g1Access(t)
	shared, dev := taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")
	write := func(m1, m2 Owner) error {
		lockRead(ac.TaskFiles, "alice")
		defer ac.TaskFiles.Unlock()
		return ac.TaskFiles.WriteOpenLocked(AsUser("alice"), []*Task{
			{ID: "s1", Title: "Stays", Owner: shared}, {ID: "m1", Title: "One", Owner: m1}, {ID: "m2", Title: "Two", Owner: m2},
		}, "Move tasks")
	}
	mustDo(t, write(shared, shared))
	taskMoveGone(t, ac, 1, func() error { return write(dev, shared) })
	taskMoveGone(t, ac, 1, func() error { return write(dev, dev) })
	taskMove4g3Start(t, ac)
	bob := []string{"s1 " + shared.String() + " Stays"}
	if got := taskMoveStoppedReads(ac, "bob"); !slices.Equal(got, bob) {
		t.Errorf("bob reads %q, want %q", got, bob)
	}
	alice := []string{"m1 " + dev.String() + " One", "m2 " + dev.String() + " Two", bob[0]}
	if got := taskMoveStoppedReads(ac, "alice"); !slices.Equal(got, alice) {
		t.Errorf("alice reads %q, want %q", got, alice)
	}
	taskMove4g3Edit(t, ac, "Stays, retitled")
	if got, n := taskMove4g1Ids(t, ac, "main/_tasks/tasks.json"), len(taskMove4g1Intents(t, ac)); got != "s1" || n != 0 {
		t.Errorf("main's file holds %q, %d records; want s1 alone and none", got, n)
	}
}
