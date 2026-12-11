package tasksyntax

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/taskmodel"
)

// My tasks' rule, case by case: the cases the browser's rule runs through
// too (TasksCore.inMine, tests/test_tasks_core.py).
func TestInMineCases(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../testdata/mine_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name string
		Task struct {
			List, Assignee string
			Private        bool
		}
		Out, Assigns, Want bool
	}
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("the cases: %v", err)
	}
	// anna asks.
	for _, c := range cases {
		task := &taskmodel.Task{List: c.Task.List, Assignee: c.Task.Assignee}
		if c.Task.Private {
			task.Owner = "anna"
		}
		if got := InMine(task, c.Out, asker.User("anna"), c.Assigns); got != c.Want {
			t.Errorf("%s: %v, want %v", c.Name, got, c.Want)
		}
	}
}

// The manual order over several spaces, case by case: the cases the
// browser's rule runs through too (TasksCore.openOrder,
// tests/test_tasks_core.py). anna asks.
func TestOpenOrderCases(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../testdata/order_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name   string
		Spaces []string
		Tasks  []struct {
			ID        string
			SortOrder *float64 `json:"sort_order"`
			CreatedAt string   `json:"created_at"`
			Private   bool
			Space     string
			List      string // private/<space>/<name>: one of anna's private spaces'
		}
		Want []string
	}
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("the cases: %v", err)
	}
	for _, c := range cases {
		var tasks []*taskmodel.Task
		for _, x := range c.Tasks {
			task := &taskmodel.Task{ID: x.ID, SortOrder: x.SortOrder, CreatedAt: x.CreatedAt, Owner: taskmodel.SharedOwner}
			parts := strings.Split(x.List, "/")
			switch {
			case x.Private && len(parts) == 3:
				task.Owner = taskmodel.PrivateSpaceOwner("anna", parts[1])
			case x.Private:
				task.Owner = taskmodel.UserOwner("anna")
			case x.Space != "":
				task.Owner = taskmodel.SpaceOwner(x.Space)
			}
			tasks = append(tasks, task)
		}
		slices.SortStableFunc(tasks, OpenOrder(c.Spaces))
		var got []string
		for _, task := range tasks {
			got = append(got, task.ID)
		}
		if !slices.Equal(got, c.Want) {
			t.Errorf("%s: %v, want %v", c.Name, got, c.Want)
		}
	}
}
