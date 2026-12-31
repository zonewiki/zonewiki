package tasklogic

import (
	"encoding/json"
	"slices"
	"strings"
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
	data.Set("undo", undos.Of(after).Undo)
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
	alice, main, day := taskmodel.UserOwner("alice"), taskmodel.SharedOwner(), "2099-01-31"
	weekly := &taskmodel.Recurrence{Type: "weekly", Interval: 1, From: "due"}
	daily := &taskmodel.Recurrence{Type: "daily", Interval: 1, From: "due"}
	monthly := &taskmodel.Recurrence{Type: "monthly", Interval: 1, From: "due"}
	on31 := &taskmodel.Recurrence{Type: "monthly", Interval: 1, From: "due", Day: 31}
	due := taskmodel.HistoryEntry{At: "2099-01-01T10:00", Event: "due", By: "alice", To: "2099-02-02"}
	listed := taskmodel.HistoryEntry{At: "2099-01-01T10:00", Event: "listed", By: "alice"}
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
		"an entry it replaced, like one that stayed": {task{Description: "a", History: []taskmodel.HistoryEntry{said("2099-01-01T10:00"), due, said("2099-01-01T10:00")}},
			task{Description: "b", History: []taskmodel.HistoryEntry{said("2099-01-01T10:00"), due, said("2099-01-01T10:05")}},
			task{Description: "b", History: []taskmodel.HistoryEntry{said("2099-01-01T10:00"), due, said("2099-01-01T10:05")}},
			`{"description":"a","history":[{"at":"2099-01-01T10:00","event":"described","by":"alice"},{"at":"2099-01-01T10:00","event":"due","by":"alice","from":null,"to":"2099-02-02"},{"at":"2099-01-01T10:00","event":"described","by":"alice"}]}`, nil},
		"a second description in one minute": {task{Description: "a", History: []taskmodel.HistoryEntry{said("2099-01-01T10:00")}},
			task{Description: "b", History: []taskmodel.HistoryEntry{said("2099-01-01T10:00")}},
			task{Description: "b", History: []taskmodel.HistoryEntry{said("2099-01-01T10:00"), due}},
			`{"description":"a","history":[{"at":"2099-01-01T10:00","event":"described","by":"alice"},{"at":"2099-01-01T10:00","event":"due","by":"alice","from":null,"to":"2099-02-02"}]}`, nil},
		"shared, which its history says still": {task{Title: "A", List: "mine", Owner: alice},
			task{Title: "B", List: "team", History: []taskmodel.HistoryEntry{{At: "2099-01-01T10:00", Event: "shared", By: "alice"}, due}},
			task{Title: "B", List: "team", History: []taskmodel.HistoryEntry{{At: "2099-01-01T10:00", Event: "shared", By: "alice"}, due}},
			`{"history":[{"at":"2099-01-01T10:00","event":"shared","by":"alice"}],"title":"A"}`, nil},
		"shared, which stays, as its way into the list": {task{Title: "A", List: "mine", Owner: alice},
			task{Title: "B", List: "team", History: []taskmodel.HistoryEntry{listed}}, task{Title: "B", List: "team", History: []taskmodel.HistoryEntry{listed}},
			`{"title":"A"}`, nil},
		"moved to another list": {task{List: "a", Owner: main}, task{List: "b", Owner: main, History: []taskmodel.HistoryEntry{listed}}, task{List: "b", Owner: main, History: []taskmodel.HistoryEntry{listed}},
			`{"history":[],"list":"a"}`, nil},
		"moved, and on since": {task{List: "a", Owner: main}, task{List: "b", Owner: main, History: []taskmodel.HistoryEntry{listed}}, task{List: "c", Owner: main, History: []taskmodel.HistoryEntry{listed}},
			`{"history":[{"at":"2099-01-01T10:00","event":"listed","by":"alice"}]}`, []string{"list"}},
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

// A comment comes back after the one it followed; that one gone, by its time.
func TestADeletedCommentGoesBackToItsPlace(t *testing.T) {
	t.Parallel()
	c := func(id, at string) taskmodel.Comment { return taskmodel.Comment{ID: id, At: at, Text: id} }
	const early, late = "2026-01-02T10:00", "2026-01-02T11:00"
	for name, tc := range map[string]struct {
		cs   []taskmodel.Comment // the second or first of these is deleted
		at   int
		now  []taskmodel.Comment
		want string
	}{
		"the first, of an older time after it": {[]taskmodel.Comment{c("a", late), c("b", early)}, 0, []taskmodel.Comment{c("b", early)}, "a b"},
		"after its neighbour":                  {[]taskmodel.Comment{c("a", early), c("b", early), c("c", early)}, 1, []taskmodel.Comment{c("a", early), c("c", early), c("d", late)}, "a b c d"},
		"its neighbour gone":                   {[]taskmodel.Comment{c("a", early), c("b", early), c("c", late)}, 1, []taskmodel.Comment{c("c", late)}, "b c"},
		"all gone":                             {[]taskmodel.Comment{c("a", early), c("b", "")}, 1, nil, "b"},
		"one of two alike by id":               {[]taskmodel.Comment{c("a", early), c("b", early)}, 1, []taskmodel.Comment{c("b", late)}, "b"},
	} {
		_, off := TakeOff(slices.Clone(tc.cs), tc.at)
		now := &taskmodel.Task{Comments: tc.now}
		back := off.PutBack(now)
		var ids []string
		for _, c := range now.Comments {
			ids = append(ids, c.ID)
		}
		if got := strings.Join(ids, " "); got != tc.want || back != (name != "one of two alike by id") {
			t.Errorf("%s: %s, %v; want %s", name, got, back, tc.want)
		}
	}
}

// The undo of a comment's delete is a write of its own.
func TestCommentUndo(t *testing.T) {
	t.Parallel()
	for data, want := range map[string]string{
		`{"title": "A"}`: "none", `{"undo": null}`: "none", `{"undo": "x"}`: "none", `{"undo": {"add_tags": ["a"]}}`: "none",
		`{"id": "t", "undo": {"comment": {"id": "c"}}}`:             "c",
		`{"list": "a", "undo": {"comment": {"id": "c"}}}`:           "refused",
		`{"undo": {"comment": {"id": "c"}, "add_tags": ["a"]}}`:     "refused",
		`{"undo": {"comment": {"id": "c"}}, "history": []}`:         "refused",
		`{"undo": {"comment": {"id": "c"}, "gone": [{"at": "x"}]}}`: "refused",
	} {
		o, _ := jsonobj.As[jsonobj.Obj](json.RawMessage(data))
		c, err := CommentUndo(o)
		got := "none"
		if err != nil {
			got = "refused"
		} else if c != nil {
			got = c.ID
		}
		if got != want {
			t.Errorf("%s: %s, want %s", data, got, want)
		}
		if _, _, err := TakenBack(&taskmodel.Task{}, o); want != "none" && err == nil {
			t.Errorf("%s: taken as an undo of fields", data)
		}
	}
}

// Of two owners' tasks of one id each has its own undo.
func TestUndosTellTwoTasksOfOneIDApart(t *testing.T) {
	inDev, inOps := &taskmodel.Task{ID: "x", Owner: taskmodel.SpaceOwner("dev")}, &taskmodel.Task{ID: "x", Owner: taskmodel.SpaceOwner("ops")}
	undos := Undos{}
	undos.NoteDeleted(inDev, DeletedComment{ID: "c"})
	if u := undos.Of(inDev).Undo; u == nil || u.Comment == nil || u.Comment.ID != "c" {
		t.Errorf("dev's: %+v, want its comment", u)
	}
	if u := undos.Of(inOps).Undo; u != nil {
		t.Errorf("ops's: %+v, want none", u)
	}
	Undos(nil).NoteDeleted(inDev, DeletedComment{}) // nobody asks
}
