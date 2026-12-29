package access

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// taskMove4g3Edit: an edit of s1 alone, retitled title, as a door makes
// it: what alice's write of s1 reads (ReadTaskForWriteLocked), s1
// changed, every task read written back.
func taskMove4g3Edit(t *testing.T, ac *Access, title string) {
	t.Helper()
	ac.TaskFiles.Lock()
	defer ac.TaskFiles.Unlock()
	active, closed, err := ac.TaskFiles.ReadTaskForWriteLocked(AsUser("alice"), taskmodel.TaskRef{ID: "s1"})
	mustDo(t, err)
	for _, task := range active {
		if task.ID == "s1" {
			task.Title = title
		}
	}
	mustDo(t, ac.TaskFiles.WriteBothLocked(AsUser("alice"), active, closed, "Edit task"))
}

// taskMove4g3Stops: the two ways a move's loss in main stays open: left
// (main's file edited by hand between the parts) or pending (main's
// folder unwritable then).
var taskMove4g3Stops = []struct {
	name string
	stop func(t *testing.T, ac *Access)
}{
	{"left", func(t *testing.T, ac *Access) {
		edited := filepath.Join(ac.Cfg.Data, "main", "_tasks", "tasks.json")
		b, err := os.ReadFile(edited)
		mustDo(t, err)
		mustDo(t, os.WriteFile(edited, append(b, '\n'), 0o644))
	}},
	{"pending", func(t *testing.T, ac *Access) {
		dir := filepath.Join(ac.Cfg.Data, "main", "_tasks")
		t.Cleanup(func() { os.Chmod(dir, 0o755) })
		mustDo(t, os.Chmod(dir, 0o555))
	}},
}

// taskMove4g3Moved: m1 moved to dev by alice, retitled, with stop
// between the parts: its loss in main left or pending.
func taskMove4g3Moved(t *testing.T, stop func(t *testing.T, ac *Access)) (*Access, error) {
	t.Helper()
	ac := taskMove4g1Access(t)
	ac.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart && taskMove4g1Ids(t, ac, "dev/_tasks/tasks.json") == "m1" {
			stop(t, ac)
			ac.Steps = nil
		}
		return nil
	}
	err := taskMove4g1Write(ac, taskmodel.SpaceOwner("dev"), "Moved and retitled")
	mustDo(t, os.Chmod(filepath.Join(ac.Cfg.Data, "main", "_tasks"), 0o755))
	return ac, err
}

// A task move across stores whose loss in main is left (main's file
// edited by hand between the parts) or pending (main's folder
// unwritable then) is saved: while its intent is open the copy in dev's
// file, the gaining part's, is the one read (new owner, new title), by
// Find and by a write; main's is no one's task, bob no longer lists it.
// An edit of s1 alone before the start then files m1 once, dev's copy,
// main's old one dropped; the start after it changes nothing: m1 in
// dev's file alone, as the move titled it, s1 as edited.
func TestTaskMoveGainingCopyWinsUntilTheStart(t *testing.T) {
	for _, c := range taskMove4g3Stops {
		t.Run(c.name, func(t *testing.T) {
			ac, err := taskMove4g3Moved(t, c.stop)
			if err != nil {
				t.Errorf("the move answers %v, want it saved: the gaining copy is read", err)
			}
			if dev, main := taskMove4g1Ids(t, ac, "dev/_tasks/tasks.json"), taskMove4g1Ids(t, ac, "main/_tasks/tasks.json"); dev != "m1" || main != "s1 m1" {
				t.Fatalf("dev's file holds %q, main's %q; want m1 in both", dev, main)
			}
			shared, dev := taskmodel.SharedOwner().String(), taskmodel.SpaceOwner("dev").String()
			check := func(when, s1 string) {
				t.Helper()
				if m1 := ac.TaskFiles.Find("m1"); m1 == nil || m1.Owner != taskmodel.SpaceOwner("dev") || m1.Title != "Moved and retitled" {
					t.Errorf("%s: Find reads m1 as %+v, want dev's copy", when, m1)
				}
				if got := taskMove4g1Lists(ac, "alice"); !slices.Equal(got, []string{"s1 " + shared, "m1 " + dev}) {
					t.Errorf("%s: alice lists %q, want m1 once, dev's", when, got)
				}
				if got := taskMove4g1Lists(ac, "bob"); !slices.Equal(got, []string{"s1 " + shared}) {
					t.Errorf("%s: bob lists %q, want s1 alone", when, got)
				}
				if s := ac.TaskFiles.Find("s1"); s == nil || s.Title != s1 {
					t.Errorf("%s: s1 read as %+v", when, s)
				}
			}
			check("moved", "Stays")
			taskMove4g3Edit(t, ac, "Stays, edited")
			if dev, main := taskMove4g1Ids(t, ac, "dev/_tasks/tasks.json"), taskMove4g1Ids(t, ac, "main/_tasks/tasks.json"); dev != "m1" || main != "s1" {
				t.Errorf("edited: dev's file holds %q, main's %q; want m1 in dev's alone", dev, main)
			}
			check("edited", "Stays, edited")
			ac.TaskFiles.Lock()
			err = ac.FinishSequences(t.Context())
			ac.TaskFiles.Unlock()
			mustDo(t, err)
			if dev, main := taskMove4g1Ids(t, ac, "dev/_tasks/tasks.json"), taskMove4g1Ids(t, ac, "main/_tasks/tasks.json"); dev != "m1" || main != "s1" {
				t.Errorf("after the start: dev's file holds %q, main's %q", dev, main)
			}
			check("after the start", "Stays, edited")
		})
	}
}

// taskMove4g3Change: m1 in dev's files changed as change says (closed:
// into dev's closed tasks, or deleted), by hand, so no write of the
// task store reads main's file on the way (one would drop the old copy).
func taskMove4g3Change(t *testing.T, ac *Access, change string) {
	t.Helper()
	dir := filepath.Join(ac.Cfg.Data, "dev", "_tasks")
	mustDo(t, os.WriteFile(filepath.Join(dir, "tasks.json"), []byte("[]\n"), 0o644))
	if change == "closed" {
		mustDo(t, os.WriteFile(filepath.Join(dir, "closed.json"), []byte(`[{"id":"m1","title":"Moved and retitled","closed_at":"2026-12-20T10:00:00"}]`+"\n"), 0o644))
	}
}

// A moved task closed or deleted in its new space (by hand) while its
// move's loss in main is left or pending: main's old copy stays no one's, as the
// move's intent recorded what it moved (never as dev's file is now). No
// one lists it open, Find never reads it as main's, and a write of
// main's file (s1 edited) doesn't bring it back: it drops it.
func TestTaskMoveOldCopyStaysHiddenAfterTheNewChanges(t *testing.T) {
	for _, c := range taskMove4g3Stops {
		for _, change := range []string{"closed", "deleted"} {
			t.Run(c.name+" "+change, func(t *testing.T) {
				ac, err := taskMove4g3Moved(t, c.stop)
				mustDo(t, err)
				taskMove4g3Change(t, ac, change)
				shared := taskmodel.SharedOwner().String()
				check := func(when string) {
					t.Helper()
					if m1 := ac.TaskFiles.Find("m1"); m1 != nil && (m1.Owner != taskmodel.SpaceOwner("dev") || m1.IsOpen()) {
						t.Errorf("%s: Find reads m1 as %+v, want none or dev's closed one", when, m1)
					}
					for _, who := range []string{"alice", "bob"} {
						if got := taskMove4g1Lists(ac, who); !slices.Equal(got, []string{"s1 " + shared}) {
							t.Errorf("%s: %s lists %q, want s1 alone", when, who, got)
						}
					}
				}
				check(change)
				taskMove4g3Edit(t, ac, "Stays, edited")
				if main := taskMove4g1Ids(t, ac, "main/_tasks/tasks.json"); main != "s1" {
					t.Errorf("main's file written: holds %q, want s1 alone", main)
				}
				check("main written")
			})
		}
	}
}

// A task moved back (dev to main) while its first move's loss in main
// is pending, main's file still holding the old copy the start is to
// take away, is refused, nothing written, in words that say the next
// start finishes the first move (never "try again"); m1 stays in dev,
// read once. After the start the move back is made.
func TestTaskMoveBackWhileTheFirstLossIsPending(t *testing.T) {
	ac, err := taskMove4g3Moved(t, taskMove4g3Stops[1].stop)
	mustDo(t, err)
	back := func() error { return taskMove4g1Write(ac, taskmodel.SharedOwner(), "Back") }
	err = back()
	if rf, ok := refusal.RefusalOf(err); !ok || !strings.Contains(rf.Text(), "start") || strings.Contains(rf.Text(), "ry again") {
		t.Errorf("the move back answers %v, want it refused until the next start, said so", err)
	}
	if dev, main := taskMove4g1Ids(t, ac, "dev/_tasks/tasks.json"), taskMove4g1Ids(t, ac, "main/_tasks/tasks.json"); dev != "m1" || main != "s1 m1" {
		t.Errorf("refused: dev's file holds %q, main's %q; want them as the first move left them", dev, main)
	}
	if got := taskMove4g1Lists(ac, "alice"); !slices.Equal(got, []string{"s1 " + taskmodel.SharedOwner().String(), "m1 " + taskmodel.SpaceOwner("dev").String()}) {
		t.Errorf("refused: alice lists %q, want m1 once, dev's", got)
	}
	taskMove4g3Start(t, ac)
	mustDo(t, back())
	taskMove4g3Back(t, ac, "moved back after the start")
}

// taskMove4g3Start: the start's FinishSequences, under the task lock.
func taskMove4g3Start(t *testing.T, ac *Access) {
	t.Helper()
	ac.TaskFiles.Lock()
	defer ac.TaskFiles.Unlock()
	mustDo(t, ac.FinishSequences(t.Context()))
}

// taskMove4g3Back: m1 read once, main's as moved back, by Find and
// alice's list, in main's file alone.
func taskMove4g3Back(t *testing.T, ac *Access, when string) {
	t.Helper()
	if m1 := ac.TaskFiles.Find("m1"); m1 == nil || m1.Owner != taskmodel.SharedOwner() || m1.Title != "Back" {
		t.Errorf("%s: m1 read as %+v, want main's", when, m1)
	}
	if dev, main := taskMove4g1Ids(t, ac, "dev/_tasks/tasks.json"), taskMove4g1Ids(t, ac, "main/_tasks/tasks.json"); dev != "" || main != "s1 m1" {
		t.Errorf("%s: dev's file holds %q, main's %q; want m1 in main's alone", when, dev, main)
	}
	if got := taskMove4g1Lists(ac, "alice"); !slices.Equal(got, []string{"s1 " + taskmodel.SharedOwner().String(), "m1 " + taskmodel.SharedOwner().String()}) {
		t.Errorf("%s: alice lists %q, want m1 once, main's", when, got)
	}
}

// A first move's loss in main left, never to be finished by a start:
// main's file edited by hand between the parts (the old copy still in
// it), or the loss pending and main's file written before the start (s1
// edited: the old copy dropped), which the start then leaves. Moving
// m1 back to main is made, not locked out for good: m1 read once,
// main's, and it stays so after a write of main's file and another
// start (the first move's intent no longer hides it).
func TestTaskMoveBackAfterTheFirstLossIsLeft(t *testing.T) {
	for _, c := range taskMove4g3Stops {
		t.Run(c.name, func(t *testing.T) {
			ac, err := taskMove4g3Moved(t, c.stop)
			mustDo(t, err)
			if c.name == "pending" {
				taskMove4g3Edit(t, ac, "Stays")
				taskMove4g3Start(t, ac)
			}
			mustDo(t, taskMove4g1Write(ac, taskmodel.SharedOwner(), "Back"))
			taskMove4g3Back(t, ac, "moved back")
			taskMove4g3Edit(t, ac, "Stays, edited")
			taskMove4g3Back(t, ac, "main written")
			taskMove4g3Start(t, ac)
			taskMove4g3Back(t, ac, "after the start")
		})
	}
}

// The same move back made as an undo makes it (PlanBothLocked: a
// planned landing the caller lands): the tasks given back as it lands,
// m1 read once, main's, and the first move, whose file it took over,
// closed after.
func TestTaskMoveBack4b6PlannedAsAnUndo(t *testing.T) {
	for _, c := range taskMove4g3Stops {
		t.Run(c.name, func(t *testing.T) {
			ac, err := taskMove4g3Moved(t, c.stop)
			mustDo(t, err)
			if c.name == "pending" {
				taskMove4g3Edit(t, ac, "Stays")
				taskMove4g3Start(t, ac)
			}
			func() {
				lockRead(ac.TaskFiles, "alice")
				defer ac.TaskFiles.Unlock()
				tl, err := ac.TaskFiles.PlanBothLocked(AsUser("alice"), []*Task{{ID: "s1", Title: "Stays", Owner: taskmodel.SharedOwner()}, {ID: "m1", Title: "Back", Owner: taskmodel.SharedOwner()}}, nil)
				mustDo(t, err)
				d, err := ac.commitTasks("alice", "Undo", nil, nil, storage.Landing{User: "alice", Message: "Undo", Writes: tl.Writes, Expect: tl.Expect, Placing: tl.Placing})
				tl.Settle(d, err)
				mustDo(t, err)
			}()
			taskMove4g3Back(t, ac, "undone")
			if es, _ := os.ReadDir(ac.StatePath("sequences")); len(es) != 0 {
				t.Errorf("intents left after the undo: %v", es)
			}
			taskMove4g3Start(t, ac)
			taskMove4g3Back(t, ac, "after the start")
		})
	}
}
