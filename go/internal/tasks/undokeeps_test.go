package tasks

import (
	"encoding/json"
	"slices"
	"testing"
	"zonewiki/internal/access"
)

// An undo sends the history back as its user had it: what others did since
// stays in it, and so does the closing of a task that is closed still.
func TestAnUndosHistoryKeepsWhatCameSince(t *testing.T) {
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	for name, c := range map[string]struct {
		since []string // by bob, but the ones with "own"
		own   bool
		undo  string
		want  []string
	}{
		"a date's, nothing since":          {nil, false, `"start_date": null`, []string{"created"}},
		"a date's, done by another":        {[]string{`{"completed": true}`}, false, `"start_date": null`, []string{"created", "done"}},
		"a date's, done by oneself":        {[]string{`{"completed": true}`}, true, `"start_date": null`, []string{"created", "done"}},
		"a date's, a date by another":      {[]string{`{"due_date": "2099-03-01"}`}, false, `"start_date": null`, []string{"created", "due"}},
		"a closing's, by another and open": {[]string{`{"completed": true}`, `{"completed": false}`}, false, `"completed": false, "takes_back": null`, []string{"created", "done", "reopened"}},
		"a closing's, naming none":         {[]string{`{"completed": true}`, `{"completed": false}`, `{"completed": true}`}, false, `"completed": false`, []string{"created", "done", "reopened", "done"}},
	} {
		cn, _ := taskWrittenContent(t)
		task, err := cn.CreateTask(alice, changeTaskData(`{"title": "Report", "list": "team"}`), "Add")
		if err != nil {
			t.Fatal(err)
		}
		before, err := json.Marshal(task.History)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = cn.UpdateTask(alice, task.ID, changeTaskData(`{"start_date": "2099-02-01"}`), ""); err != nil {
			t.Fatal(err)
		}
		by := bob
		if c.own {
			by = alice
		}
		for _, write := range c.since {
			if _, err = cn.UpdateTask(by, task.ID, changeTaskData(write), ""); err != nil {
				t.Fatal(err)
			}
		}
		if task, err = cn.UpdateTask(alice, task.ID, changeTaskData(`{`+c.undo+`, "history": `+string(before)+`}`), ""); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var got []string
		for _, e := range task.History {
			got = append(got, e.Event)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: history %q, want %q", name, got, c.want)
		}
	}
}
