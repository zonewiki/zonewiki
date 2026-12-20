package access

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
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
	active, closed, err := ac.TaskFiles.ReadTaskForWriteLocked(AsUser("alice"), "s1")
	mustDo(t, err)
	for _, task := range active {
		if task.ID == "s1" {
			task.Title = title
		}
	}
	mustDo(t, ac.TaskFiles.WriteBothLocked(AsUser("alice"), active, closed, "Edit task"))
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
	for _, c := range []struct {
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
	} {
		t.Run(c.name, func(t *testing.T) {
			ac := taskMove4g1Access(t)
			ac.Steps = func(step store.Step, _ store.Landing) error {
				if step == store.StepPart && taskMove4g1Ids(t, ac, "dev/_tasks/tasks.json") == "m1" {
					c.stop(t, ac)
					ac.Steps = nil
				}
				return nil
			}
			err := taskMove4g1Write(ac, taskmodel.SpaceOwner("dev"), "Moved and retitled")
			mustDo(t, os.Chmod(filepath.Join(ac.Cfg.Data, "main", "_tasks"), 0o755))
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
