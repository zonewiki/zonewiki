package wiki_test

import (
	"encoding/json"
	"os"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/tasklogic"
)

// What is for today and what is overdue, case by case: the cases the
// browser's rule runs through too (TasksCore.isFocus, isOverdue).
func TestFocusCases(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../testdata/focus_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Today string
		Task        struct {
			StartDate string `json:"start_date"`
			DueDate   string `json:"due_date"`
		}
		Focus, Overdue bool
	}
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) < 10 {
		t.Fatalf("the cases: %v (%d)", err, len(cases))
	}
	for _, c := range cases {
		task := &access.Task{StartDate: c.Task.StartDate, DueDate: c.Task.DueDate}
		if f, o := tasklogic.TaskFocus(task, c.Today), tasklogic.TaskOverdue(task, c.Today); f != c.Focus || o != c.Overdue {
			t.Errorf("%s: focus %v overdue %v, want %v %v", c.Name, f, o, c.Focus, c.Overdue)
		}
	}
}
