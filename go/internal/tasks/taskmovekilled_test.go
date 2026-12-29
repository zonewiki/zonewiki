package tasks

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// m1 moved from main to dev, killed after dev's part: the records search is
// made of name the copies the lists show, main's always and dev's while its
// file is there, for who reads both spaces and who reads main alone.
func TestTaskMoveKilledRecordsSayWhatTheListsDo(t *testing.T) {
	tk := listMove4g2Tasks(t)
	accesstest.Groups(t, tk.Access, nil, "alice:dev", "bob")
	write := func(m1 access.Owner) error {
		lockRead(tk.TaskFiles, "alice")
		defer tk.TaskFiles.Unlock()
		return tk.TaskFiles.WriteOpenLocked(access.AsUser("alice"), []*access.Task{
			{ID: "s1", Title: "Stays", Owner: taskmodel.SharedOwner()}, {ID: "m1", Title: "Moves", Owner: m1},
		}, "Move")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(write(taskmodel.SharedOwner()))
	tk.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			return errors.New("killed")
		}
		return nil
	}
	if err := write(taskmodel.SpaceOwner("dev")); err == nil {
		t.Fatal("the stopped move answers no error")
	}
	tk.Steps = nil
	path := filepath.Join(tk.Cfg.Data, "dev", "_tasks", "tasks.json")
	b, err := os.ReadFile(path)
	must(err)
	main, dev := "main's", "dev's"
	of := map[access.Owner]string{taskmodel.SharedOwner(): main, taskmodel.SpaceOwner("dev"): dev}
	for _, step := range []struct {
		when       string
		do         func()
		alice, bob string // whose copy of m1 they read, "" none
	}{
		{"killed", func() {}, "dev's main's", main},
		{"dev's gone", func() { must(os.Remove(path)) }, main, main},
		{"put back", func() { must(os.WriteFile(path, b, 0o644)) }, "dev's main's", main},
	} {
		step.do()
		for who, want := range map[string]string{"alice": step.alice, "bob": step.bob} {
			var list, recs []string
			for _, x := range tk.TaskFiles.Open(access.AsUser(who)) {
				if x.ID == "m1" {
					list = append(list, of[x.Owner])
				}
			}
			open, _ := tk.taskRecords(access.AsUser(who))
			for _, r := range open {
				if r.task.ID == "m1" {
					recs = append(recs, of[r.task.Owner])
				}
			}
			slices.Sort(list)
			slices.Sort(recs)
			if strings.Join(list, " ") != want || !slices.Equal(list, recs) {
				t.Errorf("%s: %s lists %q m1, searches %q; want %q", step.when, who, list, recs, want)
			}
		}
	}
}

// A file changed by hand to hold two tasks of one id, each another: the write
// that keeps one of them has both in the history first, on disk: while the
// branch can't be synced it is refused, the file as it was.
func TestATaskDroppedForItsTwinIsSyncedFirst(t *testing.T) {
	tk := listMove4g2Tasks(t)
	task := listMove4g2Board(t, sharedtest.HoldPages(t, tk), tk)
	path := filepath.Join(tk.Cfg.Data, "main", "_tasks", "lists", "board", "tasks.json")
	twins := `[{"id": "` + task.ID + `", "title": "Own", "list": "board"}, {"id": "` + task.ID + `", "title": "By hand", "list": "board"}]` + "\n"
	if err := os.WriteFile(path, []byte(twins), 0o644); err != nil {
		t.Fatal(err)
	}
	tk.Cfg.Sync = true
	branch := filepath.Join(tk.Cfg.Data, "main", ".git", listMove4g2Git(t, tk, "main", "symbolic-ref", "HEAD"))
	broken := errors.New("the disk refuses")
	real := atomicfile.SyncFile
	t.Cleanup(func() { atomicfile.SyncFile = real })
	atomicfile.SyncFile = func(f *os.File) error {
		if f.Name() == branch {
			return broken
		}
		return nil
	}
	edit := func() error {
		tk.TaskFiles.Lock()
		defer tk.TaskFiles.Unlock()
		alice := access.AsUser("alice")
		active, closed, err := tk.TaskFiles.ReadTaskForWriteLocked(alice, taskmodel.TaskRef{ID: task.ID})
		if err != nil {
			return err
		}
		for _, x := range active {
			if x.ID == task.ID {
				x.Description = "More"
			}
		}
		return tk.TaskFiles.WriteBothLocked(alice, active, closed, "Edit task")
	}
	if err := edit(); err == nil || plaintest.FileText(t, path) != twins {
		t.Errorf("not synced: %v, the file holds %s", err, plaintest.FileText(t, path))
	}
	broken = nil
	if err := edit(); err != nil {
		t.Fatal(err)
	}
	if now := plaintest.FileText(t, path); strings.Count(now, task.ID) != 1 {
		t.Errorf("the file holds %s, want the task once", now)
	}
	if sha := listMove4g2Git(t, tk, "main", "log", "--format=%H", "-SBy hand", "--", "_tasks/lists/board/tasks.json"); sha == "" {
		t.Error("the text by hand is in no commit")
	}
}
