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
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// m1 moved from main to dev, stopped after dev's part: as dev's file goes and
// comes back between starts, the records search is made of name the copies
// the lists show, for who reads both spaces and who reads main alone.
func TestTaskMoveSettledRecordsSayWhatTheListsDo(t *testing.T) {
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
	start := func() {
		tk.TaskFiles.Lock()
		defer tk.TaskFiles.Unlock()
		must(tk.FinishSequences(t.Context()))
	}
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
		{"gone, a start", func() { must(os.Remove(path)); start() }, main, main},
		{"put back, a start", func() { must(os.WriteFile(path, b, 0o644)); start() }, dev, ""},
		{"gone again", func() { must(os.Remove(path)) }, "", ""},
		{"gone again, a start", start, "", ""},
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
