package tasklogic

import (
	"encoding/json"
	"os"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/taskmodel"
)

// The rule for a shared task's news, case by case (a private one has none:
// tasks.NewsFor's to say).
func TestNewsCases(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../testdata/news_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name string
		Task struct {
			Assignee  string
			CreatedBy string `json:"created_by"`
			Followers []string
			ClosedAt  string `json:"closed_at"`
			History   []taskmodel.HistoryEntry
			Comments  []taskmodel.Comment
		}
		Want string
		// Text: what NewsText says of all the task has (the cases that have it).
		Text *string
		// ListSince: anna follows the task's list since this minute.
		ListSince string `json:"list_since"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) < 30 {
		t.Fatalf("the cases: %v", err)
	}
	anna, texts := asker.Asker{Name: "anna"}, 0
	for _, c := range cases {
		task := &taskmodel.Task{Assignee: c.Task.Assignee, CreatedBy: c.Task.CreatedBy, Followers: c.Task.Followers, ClosedAt: c.Task.ClosedAt, History: c.Task.History, Comments: c.Task.Comments}
		if got := NewsIn(task, task.History, anna, c.ListSince).Kind; got != c.Want { // the looks are in the case's history
			t.Errorf("%s: %q, want %q", c.Name, got, c.Want)
		}
		if c.Text != nil {
			texts++
			if got := NewsText(NewsAllIn(task, task.History, anna, c.ListSince), "you", " · "); got != *c.Text {
				t.Errorf("%s: says %q, want %q", c.Name, got, *c.Text)
			}
		}
	}
	if texts < 8 {
		t.Errorf("%d cases say what all the news is", texts)
	}
}
