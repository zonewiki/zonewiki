package tasklogic

import (
	"encoding/json"
	"slices"
	"testing"

	"zonewiki/internal/jsonobj"
	"zonewiki/internal/taskmodel"
)

// undoWrite: the write TakenBack makes of the undo of before → after on the
// task now, as JSON, and what it keeps.
func undoWrite(t *testing.T, before, after, now *taskmodel.Task) (string, []string) {
	t.Helper()
	undos := Undos{}
	undos.Note(before, after, nil, nil)
	data := jsonobj.Obj{}
	data.Set("undo", undos[after.ID].Undo)
	sent, _ := json.Marshal(data)
	data, _ = jsonobj.Parse(sent)
	write, kept, err := TakenBack(now, data)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(write)
	return string(b), kept
}

// The write an undo becomes names the fields still as the undone write left
// them, and the others are kept.
func TestTakenBack(t *testing.T) {
	alice, day := taskmodel.UserOwner("alice"), "2099-01-31"
	weekly := &taskmodel.Recurrence{Type: "weekly", Interval: 1, From: "due"}
	daily := &taskmodel.Recurrence{Type: "daily", Interval: 1, From: "due"}
	monthly := &taskmodel.Recurrence{Type: "monthly", Interval: 1, From: "due"}
	on31 := &taskmodel.Recurrence{Type: "monthly", Interval: 1, From: "due", Day: 31}
	due := taskmodel.HistoryEntry{At: "2099-01-01T10:00", Event: "due", By: "alice", To: "2099-02-02"}
	said := func(at string) taskmodel.HistoryEntry {
		return taskmodel.HistoryEntry{At: at, Event: "described", By: "alice"}
	}
	type task = taskmodel.Task
	for name, c := range map[string]struct {
		before, after, now task
		want               string
		kept               []string
	}{
		"nothing changed":  {task{Title: "A"}, task{Title: "A"}, task{Title: "B"}, `{"undo":null}`, nil},
		"as it was left":   {task{Title: "A"}, task{Title: "B", Keep: true}, task{Title: "B", Keep: true}, `{"keep":false,"title":"A"}`, nil},
		"changed since":    {task{Title: "A"}, task{Title: "B", Keep: true}, task{Title: "C", Keep: true}, `{"keep":false}`, []string{"title"}},
		"as it was before": {task{Title: "A"}, task{Title: "B"}, task{Title: "A"}, `{}`, nil},
		"shared, which stays": {task{Title: "A", List: "mine", Owner: alice}, task{Title: "B", List: "team"}, task{Title: "B", List: "team"},
			`{"title":"A"}`, nil},
		"a private list": {task{List: "mine", Owner: alice}, task{Owner: alice}, task{Owner: alice}, `{"list":"private/mine"}`, nil},
		"the history of a kept field": {task{DueDate: day}, task{DueDate: "2099-02-02", History: []taskmodel.HistoryEntry{due}},
			task{DueDate: "2099-03-03", History: []taskmodel.HistoryEntry{due}},
			`{"history":[{"at":"2099-01-01T10:00","event":"due","by":"alice","from":null,"to":"2099-02-02"}]}`, []string{"due_date"}},
		"an entry it replaced": {task{Description: "a", History: []taskmodel.HistoryEntry{said("2099-01-01T10:00")}},
			task{Description: "b", History: []taskmodel.HistoryEntry{said("2099-01-01T10:05")}},
			task{Description: "b", History: []taskmodel.HistoryEntry{said("2099-01-01T10:05"), due}},
			`{"description":"a","history":[{"at":"2099-01-01T10:00","event":"due","by":"alice","from":null,"to":"2099-02-02"},{"at":"2099-01-01T10:00","event":"described","by":"alice"}]}`, nil},
		"an entry it replaced, sent twice": {task{Description: "a", History: []taskmodel.HistoryEntry{said("2099-01-01T10:00")}},
			task{Description: "b", History: []taskmodel.HistoryEntry{said("2099-01-01T10:05")}},
			task{Description: "a", History: []taskmodel.HistoryEntry{said("2099-01-01T10:00")}},
			`{"history":[{"at":"2099-01-01T10:00","event":"described","by":"alice"}]}`, nil},
		"a second description in one minute": {task{Description: "a", History: []taskmodel.HistoryEntry{said("2099-01-01T10:00")}},
			task{Description: "b", History: []taskmodel.HistoryEntry{said("2099-01-01T10:00")}},
			task{Description: "b", History: []taskmodel.HistoryEntry{said("2099-01-01T10:00"), due}},
			`{"description":"a","history":[{"at":"2099-01-01T10:00","event":"described","by":"alice"},{"at":"2099-01-01T10:00","event":"due","by":"alice","from":null,"to":"2099-02-02"}]}`, nil},
		"shared, which its history says still": {task{Title: "A", List: "mine", Owner: alice},
			task{Title: "B", List: "team", History: []taskmodel.HistoryEntry{{At: "2099-01-01T10:00", Event: "shared", By: "alice"}, due}},
			task{Title: "B", List: "team", History: []taskmodel.HistoryEntry{{At: "2099-01-01T10:00", Event: "shared", By: "alice"}, due}},
			`{"history":[{"at":"2099-01-01T10:00","event":"shared","by":"alice"}],"title":"A"}`, nil},
		"a day of the series its dates can't bring back": {task{DueDate: "2099-02-28", Recurrence: on31}, task{DueDate: "2099-02-20", Recurrence: monthly},
			task{DueDate: "2099-02-20", StartDate: "2099-02-01", Recurrence: monthly}, `{"due_date":"2099-02-28"}`, []string{"recurrence"}},
		"a day of the series its date says": {task{DueDate: day, Recurrence: on31}, task{DueDate: "2099-02-20", Recurrence: monthly},
			task{DueDate: "2099-02-20", StartDate: "2099-02-01", Recurrence: monthly}, `{"due_date":"2099-01-31"}`, nil},
		"how it repeats, on a date moved since": {task{DueDate: day, Recurrence: weekly}, task{DueDate: day}, task{DueDate: "2099-02-01"},
			`{"rec_from":"due","rec_interval":1,"rec_type":"weekly"}`, nil},
		"how it repeats, changed since": {task{DueDate: day}, task{DueDate: day, Recurrence: weekly}, task{DueDate: day, Recurrence: daily}, `{}`, []string{"recurrence"}},
		"a keep task by now":            {task{Recurrence: weekly}, task{}, task{Keep: true}, `{}`, []string{"recurrence"}},
		"a tag respelled, as it is":     {task{Tags: []string{"a"}}, task{Tags: []string{"A"}}, task{Tags: []string{"A"}}, `{"add_tags":["a"],"remove_tags":["A"]}`, nil},
		"a tag respelled, back already": {task{Tags: []string{"a"}}, task{Tags: []string{"A"}}, task{Tags: []string{"a"}}, `{"add_tags":["a"]}`, nil},
		"a tag respelled, off since":    {task{Tags: []string{"a"}}, task{Tags: []string{"A"}}, task{}, `{}`, []string{"tags"}},
		"a tag put on, off since":       {task{}, task{Tags: []string{"a"}}, task{}, `{}`, nil},
	} {
		if got, kept := undoWrite(t, &c.before, &c.after, &c.now); got != c.want || !slices.Equal(kept, c.kept) {
			t.Errorf("%s: %s, kept %q; want %s, kept %q", name, got, kept, c.want, c.kept)
		}
	}
	for _, undo := range []string{`[]`, `{}`, `{"other": 1}`, `{"fields": {"other": {"back": "a", "left": "b"}}}`, `{"fields": {"title": null}}`,
		`{"fields": {"description": {"left": "words"}}}`, `{"fields": {"description": {"back": "words"}}}`, `{"gone": "x"}`, `{"add_tags": ["a"], "back": {}}`} {
		if write, _, err := TakenBack(&task{Description: "words"}, jsonobj.Obj{"undo": json.RawMessage(undo)}); err == nil {
			t.Errorf("%s, which no write answers, was taken: %v", undo, write)
		}
	}
	Undos(nil).Note(&task{}, &task{}, nil, nil) // nobody asks
}
