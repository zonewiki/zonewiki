package access

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// taskMoveKilledStart: what a start does with .zone/sequences, under the task
// lock.
func taskMoveKilledStart(t *testing.T, ac *Access) {
	t.Helper()
	ac.TaskFiles.Lock()
	defer ac.TaskFiles.Unlock()
	mustDo(t, ac.DropSequences())
}

// taskMoveKilledEdit: an edit of s1 alone by bob, who reads main alone,
// retitled title, as a door makes it: every task read written back.
func taskMoveKilledEdit(t *testing.T, ac *Access, title string) {
	t.Helper()
	ac.TaskFiles.Lock()
	defer ac.TaskFiles.Unlock()
	active, closed, err := ac.TaskFiles.ReadTaskForWriteLocked(AsUser("bob"), taskmodel.TaskRef{ID: "s1"})
	mustDo(t, err)
	for _, task := range active {
		if task.ID == "s1" {
			task.Title = title
		}
	}
	mustDo(t, ac.TaskFiles.WriteBothLocked(AsUser("bob"), active, closed, "Edit task"))
}

// taskMoveKilled: m1 moved to dev by alice, killed once dev's part is in
// place and committed.
func taskMoveKilled(t *testing.T) *Access {
	t.Helper()
	ac := taskMove4g1Access(t)
	killed := errors.New("killed")
	ac.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			return killed
		}
		return nil
	}
	if err := taskMove4g1Write(ac, taskmodel.SpaceOwner("dev"), "Moves"); !errors.Is(err, killed) {
		t.Fatalf("the move answers %v, want it stopped", err)
	}
	ac.Steps = nil
	return ac
}

// taskMoveKilledSub: from in the file path made to, by hand.
func taskMoveKilledSub(t *testing.T, path, from, to string) {
	t.Helper()
	b, err := os.ReadFile(path)
	mustDo(t, err)
	now := strings.Replace(string(b), from, to, 1)
	if now == string(b) {
		t.Fatalf("%q not in %s", from, b)
	}
	mustDo(t, os.WriteFile(path, []byte(now), 0o644))
}

// taskMoveKilledCommit: git's args run in dev, then a commit there.
func taskMoveKilledCommit(t *testing.T, ac *Access, args ...string) {
	t.Helper()
	taskMove4g1Git(t, ac, "dev", args...)
	taskMove4g1Git(t, ac, "dev", "-c", "user.name=alice", "-c", "user.email=alice@zone", "commit", "-q", "-m", "By hand")
}

// taskMoveKilledM1: the copies of m1 who reads open, as "owner title", sorted.
func taskMoveKilledM1(ac *Access, who string) []string {
	var out []string
	for _, x := range ac.TaskFiles.Open(AsUser(who)) {
		if x.ID == "m1" {
			out = append(out, x.Owner.String()+" "+x.Title)
		}
	}
	slices.Sort(out)
	return out
}

// m1's move to dev killed after dev's part, whatever then becomes of dev's
// copy: main's is never taken away nor hidden. Bob, who reads main alone,
// reads it, alice it and dev's where that is there, before the start and after,
// also after bob's write of another task of main's file; no record is kept.
func TestTaskMoveKilledKeepsTheOldCopy(t *testing.T) {
	const moves = "Moves"
	for name, c := range map[string]struct {
		hand func(t *testing.T, ac *Access, dir string) // dir: dev's task folder
		dev  string                                     // the title of dev's copy alice reads; "": none
		main string                                     // main's, where it isn't moves
	}{
		"nothing more": {func(*testing.T, *Access, string) {}, moves, ""},
		"not committed": {func(t *testing.T, ac *Access, _ string) {
			taskMove4g1Git(t, ac, "dev", "reset", "-q", "HEAD~1")
		}, moves, ""},
		"history back": {func(t *testing.T, ac *Access, _ string) {
			taskMove4g1Git(t, ac, "dev", "reset", "-q", "--hard", "HEAD~1")
		}, "", ""},
		"gone by hand": {func(t *testing.T, _ *Access, dir string) {
			mustDo(t, os.Remove(filepath.Join(dir, "tasks.json")))
		}, "", ""},
		"gone by a commit": {func(t *testing.T, ac *Access, _ string) {
			taskMoveKilledCommit(t, ac, "rm", "-q", "_tasks/tasks.json")
		}, "", ""},
		"new edited, history anew": {func(t *testing.T, ac *Access, dir string) {
			taskMoveKilledSub(t, filepath.Join(dir, "tasks.json"), moves, "Edited in dev")
			taskMove4g1Git(t, ac, "dev", "checkout", "-q", "--orphan", "fresh")
			taskMoveKilledCommit(t, ac, "add", "-A")
		}, "Edited in dev", ""},
		"old edited": {func(t *testing.T, ac *Access, _ string) {
			taskMoveKilledSub(t, filepath.Join(ac.Cfg.Data, "main", "_tasks", "tasks.json"), moves, "Edited in main")
		}, moves, "Edited in main"},
		"closed there": {func(t *testing.T, _ *Access, dir string) {
			mustDo(t, os.Remove(filepath.Join(dir, "tasks.json")))
			mustDo(t, os.WriteFile(filepath.Join(dir, "closed.json"), []byte(`[{"id":"m1","title":"Moves","closed_at":"2026-12-20T10:00:00"}]`+"\n"), 0o644))
		}, "", ""},
		"unreadable": {func(t *testing.T, _ *Access, dir string) {
			mustDo(t, os.WriteFile(filepath.Join(dir, "tasks.json"), []byte("not a task list"), 0o644))
		}, "", ""},
		"dev's folder away": {func(t *testing.T, ac *Access, _ string) {
			mustDo(t, os.Rename(filepath.Join(ac.Cfg.Data, "dev"), filepath.Join(t.TempDir(), "dev")))
		}, "", ""},
		"dev closed": {func(t *testing.T, ac *Access, _ string) {
			writeSpaceFile(t, ac, "dev", "members = @dev:writes\nended = yes\n")
		}, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			ac := taskMoveKilled(t)
			c.hand(t, ac, filepath.Join(ac.Cfg.Data, "dev", "_tasks"))
			title := c.main
			if title == "" {
				title = moves
			}
			bob := []string{taskmodel.SharedOwner().String() + " " + title}
			alice := slices.Clone(bob)
			if c.dev != "" {
				alice = append(alice, taskmodel.SpaceOwner("dev").String()+" "+c.dev)
				slices.Sort(alice)
			}
			check := func(when string) {
				t.Helper()
				for who, want := range map[string][]string{"alice": alice, "bob": bob} {
					if got := taskMoveKilledM1(ac, who); !slices.Equal(got, want) {
						t.Errorf("%s: %s reads m1 as %q, want %q", when, who, got, want)
					}
				}
				if got := taskMove4g1Ids(t, ac, "main/_tasks/tasks.json"); got != "s1 m1" {
					t.Errorf("%s: main's file holds %q, want s1 and m1", when, got)
				}
				if es := taskMove4g1Intents(t, ac); len(es) != 0 {
					t.Errorf("%s: records %v, want none", when, es)
				}
			}
			check("before the start")
			taskMoveKilledStart(t, ac)
			check("after the start")
			taskMoveKilledEdit(t, ac, "Stays, retitled")
			check("after a write of s1")
			taskMoveKilledStart(t, ac)
			check("after the next start")
		})
	}
}

// After such a kill a door that moves either copy to where the other is, as the
// move made again or back, is refused, as the space has a task of that id, both
// left as they are; either copy deleted leaves the other, in its file alone.
func TestTaskMoveKilledThenMovedOrDeleted(t *testing.T) {
	shared, dev := taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")
	for name, c := range map[string]struct {
		of        Owner  // whose copy is written
		to        *Owner // nil: deleted
		main, dev string // the ids each file holds after it
	}{
		"moved again":     {shared, &dev, "s1 m1", "m1"},
		"moved back":      {dev, &shared, "s1 m1", "m1"},
		"the old deleted": {shared, nil, "s1", "m1"},
		"the new deleted": {dev, nil, "s1 m1", ""},
	} {
		t.Run(name, func(t *testing.T) {
			ac := taskMoveKilled(t)
			ac.TaskFiles.Lock()
			active, closed, err := ac.TaskFiles.ReadTaskForWriteLocked(AsUser("alice"), taskmodel.TaskRef{ID: "m1"})
			mustDo(t, err)
			i := slices.IndexFunc(active, func(x *Task) bool { return x.ID == "m1" && x.Owner == c.of })
			if i < 0 {
				t.Fatalf("alice's write reads %+v, want m1 of %v", active, c.of)
			}
			if c.to == nil {
				active = slices.Delete(active, i, i+1)
			} else {
				active[i].Owner = *c.to
			}
			err = ac.TaskFiles.WriteBothLocked(AsUser("alice"), active, closed, "Change m1")
			ac.TaskFiles.Unlock()
			if c.to != nil && !errors.Is(err, taskfiles.ErrIDTaken) || c.to == nil && err != nil {
				t.Errorf("answered %v, want it refused %v", err, c.to != nil)
			}
			if main, dev := taskMove4g1Ids(t, ac, "main/_tasks/tasks.json"), taskMove4g1Ids(t, ac, "dev/_tasks/tasks.json"); main != c.main || dev != c.dev {
				t.Errorf("main's file holds %q, dev's %q; want %q and %q", main, dev, c.main, c.dev)
			}
		})
	}
}
