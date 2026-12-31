package tasklogic

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/render"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// tlObj: a write's JSON object, as a request's body gives it.
func tlObj(t *testing.T, s string) jsonobj.Obj {
	t.Helper()
	var o jsonobj.Obj
	if err := json.Unmarshal([]byte(s), &o); err != nil {
		t.Fatalf("%s: %v", s, err)
	}
	return o
}

// tlSays: err is a refusal of kind whose text has want in it.
func tlSays(err error, kind refusal.Refusal, want string) bool {
	r, ok := refusal.RefusalOf(err)
	return ok && r.Kind == kind && strings.Contains(r.Text(), want)
}

// What a user gave to others: their open tasks of a shared or made space
// that someone else has; not one they have themselves or no one has,
// not one someone else made, and never a private one, given or not.
func TestGivenToOthers(t *testing.T) {
	t.Parallel()
	anna := asker.User("anna")
	main, dev := taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")
	for _, c := range []struct {
		name string
		task taskmodel.Task
		in   bool
	}{
		{"shared, given to bo", taskmodel.Task{Owner: main, CreatedBy: "anna", Assignee: "bo"}, true},
		{"a space's, given to bo", taskmodel.Task{Owner: dev, CreatedBy: "anna", Assignee: "bo"}, true},
		{"her own to do", taskmodel.Task{Owner: main, CreatedBy: "anna", Assignee: "anna"}, false},
		{"no one's", taskmodel.Task{Owner: main, CreatedBy: "anna"}, false},
		{"bo's, given to cy", taskmodel.Task{Owner: main, CreatedBy: "bo", Assignee: "cy"}, false},
		{"bo's, given to anna", taskmodel.Task{Owner: main, CreatedBy: "bo", Assignee: "anna"}, false},
		{"private, given to bo", taskmodel.Task{Owner: taskmodel.UserOwner("anna"), CreatedBy: "anna", Assignee: "bo"}, false},
	} {
		task := c.task
		want := 0
		if c.in {
			want = 1
		}
		if got := GivenToOthers(anna, []*taskmodel.Task{&task}); got != want {
			t.Errorf("%s: %d, want %d", c.name, got, want)
		}
	}
	all := []*taskmodel.Task{
		{Owner: main, CreatedBy: "anna", Assignee: "bo"}, {Owner: dev, CreatedBy: "anna", Assignee: "cy"},
		{Owner: main, CreatedBy: "bo", Assignee: "cy"},
	}
	if got := GivenToOthers(anna, all); got != 2 {
		t.Errorf("of three: %d, want 2", got)
	}
	if got := GivenToOthers(asker.User("bo"), all); got != 1 {
		t.Errorf("bo's: %d, want 1", got)
	}
}

// Whole days between two days, a day either clock change made 23 or 25
// hours long counted as one.
func TestDaysBetween(t *testing.T) {
	t.Parallel()
	vienna, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Skip("no zone data:", err)
	}
	day := func(s string) time.Time {
		d, err := time.ParseInLocation("2006-01-02", s, vienna)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"2026-01-10", "2026-01-10", 0},
		{"2026-01-10", "2026-01-13", 3},
		{"2026-01-13", "2026-01-10", -3},
		{"2026-10-24", "2026-10-26", 2}, // the 25th has 25 hours
		{"2026-10-25", "2026-10-26", 1},
		{"2025-12-31", "2026-01-31", 31},
		{"2026-03-29", "2026-03-30", 1}, // the 29th has 23 hours
		{"2026-03-30", "2026-03-29", -1},
		{"2026-03-26", "2026-04-02", 7},
		{"2026-03-29", "2026-03-29", 0},
		{"2026-10-22", "2026-10-29", 7},
		{"2026-10-29", "2026-10-22", -7},
		{"2026-03-01", "2026-11-01", 245},  // both changes
		{"2028-04-01", "2025-10-01", -913}, // six changes
	} {
		if got := DaysBetween(day(c.a), day(c.b)); got != c.want {
			t.Errorf("%s to %s: %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

// A spawn may go when its task is reopened only as the spawn made it: its
// history ending with the repeat, not kept, its title, notes, tags,
// importance as the task's and no comment the task hasn't, and in no list
// somebody may have chosen for it alone.
func TestUntouchedSpawn(t *testing.T) {
	t.Parallel()
	c1 := taskmodel.Comment{ID: "c1", At: "2026-01-01T10:00", By: "anna", Text: "hi"}
	task := taskmodel.Task{Title: "Water", Description: "the plants", Tags: []string{"home"}, Importance: "high", Comments: []taskmodel.Comment{c1},
		Recurrence: &taskmodel.Recurrence{Type: "monthly", Interval: 1, From: "due"}, Followers: []string{"anna"}}
	// Its list went to another space and was deleted into one there since.
	withList := []taskmodel.HistoryEntry{{At: "2026-01-02T10:00", Event: "moved", By: "anna"}, {At: "2026-01-02T11:00", Event: "listed", By: "anna"}}
	// Its private list was made shared before that, which gave it to anna.
	withList = append([]taskmodel.HistoryEntry{{At: "2026-01-02T09:00", Event: "shared", By: "anna"}, {At: "2026-01-02T09:00", Event: "assigned", By: "anna", To: "anna"}}, withList...)
	task.History = append([]taskmodel.HistoryEntry{{Event: "created"}, {Event: "done"}}, withList...)
	task.List, task.Assignee = "garden", "anna"
	spawned := func(change func(*taskmodel.Task)) *taskmodel.Task {
		s := task
		s.Tags = slices.Clone(task.Tags)
		s.History = []taskmodel.HistoryEntry{{Event: "created"}, {Event: "repeat"}}
		change(&s)
		return &s
	}
	for _, c := range []struct {
		name   string
		change func(*taskmodel.Task)
		want   bool
	}{
		{"as made", func(*taskmodel.Task) {}, true},
		{"no comments", func(s *taskmodel.Task) { s.Comments = nil }, true},
		{"no history", func(s *taskmodel.Task) { s.History = nil }, false},
		{"changed since", func(s *taskmodel.Task) { s.History = append(s.History, taskmodel.HistoryEntry{Event: "due"}) }, false},
		{"on the day it was made for", func(s *taskmodel.Task) { s.DueDate, s.History[1].To = "2026-02-01", "2026-02-01" }, true},
		{"on another day, by an edited file, which logs nothing", func(s *taskmodel.Task) { s.DueDate, s.History[1].To = "2026-02-03", "2026-02-01" }, false},
		{"its only date the start", func(s *taskmodel.Task) { s.StartDate, s.History[1].To = "2026-02-01", "2026-02-01" }, true},
		{"moved with its list, or as that was deleted", func(s *taskmodel.Task) {
			s.History = append(s.History, withList...)
		}, true},
		{"moved with its list, then alone in its space", func(s *taskmodel.Task) {
			s.History = append(append(s.History, withList...), taskmodel.HistoryEntry{At: "2026-01-02T12:00", Event: "listed", By: "anna"})
		}, false},
		{"shared with its list, given to nobody", func(s *taskmodel.Task) { s.History = append(s.History, withList[0]) }, true},
		{"shared alone", func(s *taskmodel.Task) {
			s.History = append(s.History, taskmodel.HistoryEntry{At: "2026-01-02T09:05", Event: "shared", By: "anna"}, taskmodel.HistoryEntry{At: "2026-01-02T09:05", Event: "assigned", By: "anna", To: "anna"})
		}, false},
		{"given as the task was, by hand", func(s *taskmodel.Task) { s.History = append(s.History, withList[1]) }, false},
		{"shared as the task was, into another list", func(s *taskmodel.Task) {
			s.List = "board"
			s.History = append(s.History, withList...)
		}, false},
		{"in a private list the task isn't in", func(s *taskmodel.Task) { s.Owner = taskmodel.UserOwner("anna") }, false},
		{"in the list the task was moved from alone", func(s *taskmodel.Task) { s.List = "board" }, true},
		{"changed, then moved with its list", func(s *taskmodel.Task) {
			s.History = append(s.History, taskmodel.HistoryEntry{Event: "due"}, withList[2])
		}, false},
		{"moved alone to another space", func(s *taskmodel.Task) {
			s.Owner = taskmodel.UserOwner("anna")
			s.History = append(s.History, withList...)
		}, false},
		{"kept", func(s *taskmodel.Task) { s.Keep = true }, false},
		{"title", func(s *taskmodel.Task) { s.Title = "Water!" }, false},
		{"notes", func(s *taskmodel.Task) { s.Description = "" }, false},
		{"tags", func(s *taskmodel.Task) { s.Tags = append(s.Tags, "x") }, false},
		{"importance", func(s *taskmodel.Task) { s.Importance = "" }, false},
		{"its day of month and lead", func(s *taskmodel.Task) {
			s.Recurrence = &taskmodel.Recurrence{Type: "monthly", Interval: 1, From: "due", Day: 31, Lead: new(int)}
		}, true},
		{"repeats otherwise", func(s *taskmodel.Task) {
			s.Recurrence = &taskmodel.Recurrence{Type: "weekly", Interval: 1, From: "due"}
		}, false},
		{"repeats less", func(s *taskmodel.Task) {
			s.Recurrence = &taskmodel.Recurrence{Type: "monthly", Interval: 2, From: "due"}
		}, false},
		{"repeats from its completion", func(s *taskmodel.Task) {
			s.Recurrence = &taskmodel.Recurrence{Type: "monthly", Interval: 1, From: "completion"}
		}, false},
		{"repeats no more", func(s *taskmodel.Task) { s.Recurrence = nil }, false},
		{"followed", func(s *taskmodel.Task) { s.Followers = []string{"anna", "bob"} }, false},
		{"the task followed since", func(s *taskmodel.Task) { s.Followers = nil }, true},
		{"a new comment", func(s *taskmodel.Task) { s.Comments = append(s.Comments, taskmodel.Comment{ID: "c2", Text: "new"}) }, false},
	} {
		if got := UntouchedSpawn(spawned(c.change), &task, &task); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	// Nothing says that the task went since it was closed: the next one may have, before "listed" was logged.
	for _, history := range [][]taskmodel.HistoryEntry{task.History[:2], {{Event: "created"}, {Event: "listed"}, {Event: "done"}}} {
		task.History = history
		for list, want := range map[string]bool{"garden": true, "board": false} {
			if got := UntouchedSpawn(spawned(func(s *taskmodel.Task) { s.List = list }), &task, &task); got != want {
				t.Errorf("in %s, the task's history %v: %v, want %v", list, history, got, want)
			}
		}
	}
}

// A comment found by its id, after the comments are cleaned; an id no
// comment has is not found.
func TestTaskComment(t *testing.T) {
	t.Parallel()
	task := &taskmodel.Task{Comments: []taskmodel.Comment{
		{ID: "a1", At: "2026-01-01T10:00:59", Text: "one"},
		{ID: "x", At: "2026-01-01T10:01", Text: "  "}, // no text: cleaned away
		{ID: "b2", Text: " "},                         // nor does it take another's id
		{ID: "b2", At: "2026-01-01T10:02", Text: " two "},
	}}
	if i, err := TaskComment(task, "b2"); err != nil || i != 1 || task.Comments[i].Text != "two" {
		t.Errorf("b2: %d %v %+v", i, err, task.Comments)
	}
	if task.Comments[0].At != "2026-01-01T10:00" {
		t.Errorf("not cleaned: %+v", task.Comments)
	}
	for _, id := range []string{"x", "", "zz"} {
		if _, err := TaskComment(task, id); fmt.Sprint(err) != string(msgTaskCommentChanged) {
			t.Errorf("%q: %v, want not there", id, err)
		}
	}
}

// A comment without an id in its file is changed by the id it was read with,
// and by that alone: changed in the file since, alike with another, or one's
// id taken by another by now, it is refused, no other taken for it, and the
// task stays as read.
func TestTaskCommentWithoutAnID(t *testing.T) {
	t.Parallel()
	const at = "2026-01-01T10:00:30"
	hand := taskmodel.Comment{At: at, Text: " by hand\n"}
	bobs, other := hand, taskmodel.Comment{At: at, Text: "other"}
	bobs.By = "bob"
	cid := NamedComments([]taskmodel.Comment{hand})[0].ID
	stored := func(id, text string) taskmodel.Comment { return taskmodel.Comment{ID: id, At: at, Text: text} }
	for name, tc := range map[string]struct {
		cs   []taskmodel.Comment
		i    int
		want string
	}{
		"alone":                           {[]taskmodel.Comment{hand}, 0, ""},
		"beside one with an id":           {[]taskmodel.Comment{stored("a", hand.Text), hand}, 1, ""},
		"the order changed":               {[]taskmodel.Comment{other, bobs, stored("a", "x")}, 1, ""},
		"written with its id since":       {[]taskmodel.Comment{other, stored(cid, "changed")}, 1, ""},
		"another text":                    {[]taskmodel.Comment{{At: at, Text: "by hand, more"}, other}, 0, string(msgTaskCommentChanged)},
		"another time":                    {[]taskmodel.Comment{{Text: hand.Text}}, 0, string(msgTaskCommentChanged)},
		"it has another id by now":        {[]taskmodel.Comment{stored("a", hand.Text)}, 0, string(msgTaskCommentChanged)},
		"two alike":                       {[]taskmodel.Comment{hand, other, bobs}, 0, string(msgTaskCommentTwice)},
		"two alike, one edited":           {[]taskmodel.Comment{{At: at, Text: "edited"}, bobs}, 1, ""},
		"its id is another's in the file": {[]taskmodel.Comment{stored(cid, "changed"), hand}, 0, string(msgTaskCommentTwice)},
	} {
		task := &taskmodel.Task{Comments: slices.Clone(tc.cs)}
		i, err := TaskComment(task, cid)
		if said := fmt.Sprint(err); i != tc.i || said != tc.want && (err != nil || tc.want != "") {
			t.Errorf("%s: %d %v, want %d %q", name, i, err, tc.i, tc.want)
		}
		if err == nil && (task.Comments[i].ID != cid || task.Comments[i].Text != strings.TrimSpace(tc.cs[i].Text)) {
			t.Errorf("%s: %+v", name, task.Comments)
		}
		if err != nil && !slices.Equal(task.Comments, tc.cs) {
			t.Errorf("%s: refused, and changed: %+v", name, task.Comments)
		}
	}
}

// Reading names the comments the same each time and leaves them as they are;
// a write keeps the name one went by, but where two went by it: there it is
// neither's afterwards.
func TestCommentsKeepTheIDTheyWereReadWith(t *testing.T) {
	t.Parallel()
	hand, other := taskmodel.Comment{At: "2026-01-01T10:00:30", Text: "one "}, taskmodel.Comment{Text: "two"}
	cs := []taskmodel.Comment{hand, {ID: "a", Text: "two"}, other}
	named := NamedComments(cs)
	if cs[0] != hand || !slices.Equal(named, NamedComments(cs)) || !SnapshotRefRE.MatchString(named[0].ID) || named[0].ID == named[2].ID || named[1] != cs[1] {
		t.Fatalf("%+v of %+v", named, cs)
	}
	for i, c := range CleanCommentList(cs) {
		if c.ID != named[i].ID {
			t.Errorf("written as %q, read as %q", c.ID, named[i].ID)
		}
	}
	// An id several had names none of them afterwards, a stored one neither.
	alike := &taskmodel.Task{Comments: CleanCommentList([]taskmodel.Comment{hand, hand, {ID: named[2].ID, Text: "stored"}, other})}
	ids := map[string]bool{}
	for _, c := range alike.Comments {
		ids[c.ID] = true
	}
	if len(ids) != 4 {
		t.Errorf("alike: %+v", alike.Comments)
	}
	for _, cid := range []string{named[0].ID, named[2].ID} {
		if i, err := TaskComment(alike, cid); err == nil {
			t.Errorf("%s, which two had, names %+v", cid, alike.Comments[i])
		}
	}
}

// The tasks keep passes, in their order; none passing, none.
func TestSelectTasks(t *testing.T) {
	t.Parallel()
	tasks := []*taskmodel.Task{{ID: "a", Assignee: "bo"}, {ID: "b"}, {ID: "c", Assignee: "bo"}}
	got := SelectTasks(tasks, func(x *taskmodel.Task) bool { return x.Assignee == "bo" })
	if len(got) != 2 || got[0] != tasks[0] || got[1] != tasks[2] {
		t.Errorf("%v", got)
	}
	got = SelectTasks(tasks, func(*taskmodel.Task) bool { return false })
	if got != nil {
		t.Errorf("none: %v", got)
	}
}

// Of two tasks of one id, Without takes out the one given, and FirstOfIDs
// gives the first that may be changed, else the first; one of each id.
func TestTwoTasksOfOneIDAreToldApart(t *testing.T) {
	t.Parallel()
	a, b, other := &taskmodel.Task{ID: "x", Title: "a"}, &taskmodel.Task{ID: "x", Title: "b"}, &taskmodel.Task{ID: "y"}
	tasks := []*taskmodel.Task{a, other, b}
	if got := Without(tasks, b); !slices.Equal(got, []*taskmodel.Task{a, other}) {
		t.Errorf("without b: %v", got)
	}
	for title, want := range map[string]*taskmodel.Task{"a": a, "b": b, "none": a} {
		got := FirstOfIDs(tasks, RefSet([]string{"x", "z"}), func(x *taskmodel.Task) bool { return x.Title == title })
		if !slices.Equal(got, []*taskmodel.Task{want}) {
			t.Errorf("may change %s: %v, want %s", title, got, want.Title)
		}
	}
}

// A position as a write sends it, read and written back the same way;
// anything else is refused, and no position or null is none.
func TestPositionField(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		body string
		want OrderPos
		has  bool
	}{
		{`{}`, OrderPos{}, false},
		{`{"position": null}`, OrderPos{}, false},
		{`{"position": "top"}`, OrderPos{At: "top"}, true},
		{`{"position": "bottom"}`, OrderPos{At: "bottom"}, true},
		{`{"position": {"after": "t1"}}`, OrderPos{At: "after", Task: "t1"}, true},
		{`{"position": {"before": "t2"}}`, OrderPos{At: "before", Task: "t2"}, true},
	} {
		pos, has, err := PositionField(tlObj(t, c.body))
		if err != nil || pos != c.want || has != c.has {
			t.Errorf("%s: %+v %v %v", c.body, pos, has, err)
		}
		if !has {
			continue
		}
		raw, _ := json.Marshal(map[string]any{"position": pos.Field()})
		if back, _, err := PositionField(tlObj(t, string(raw))); err != nil || back != pos {
			t.Errorf("%s written back as %s: %+v %v", c.body, raw, back, err)
		}
	}
	for _, body := range []string{`{"position": "middle"}`, `{"position": ""}`, `{"position": 3}`, `{"position": {}}`,
		`{"position": {"after": ""}}`, `{"position": {"after": 1}}`, `{"position": {"under": "t1"}}`,
		`{"position": {"after": "t1", "before": "t2"}}`, `{"position": ["top"]}`} {
		if pos, has, err := PositionField(tlObj(t, body)); !tlSays(err, refusal.RefusedInvalid, "position must be") || has || pos != (OrderPos{}) {
			t.Errorf("%s: %+v %v %v, want refused", body, pos, has, err)
		}
	}
}

// keep and importance as a write sets them; importance's null is normal;
// a word not high, normal or low and a keep not true or false are
// refused.
func TestApplyOrder(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		body, was, want string
		keep            bool
	}{
		{`{}`, "high", "high", false},
		{`{"keep": true}`, "", "", true},
		{`{"importance": " HIGH "}`, "", "high", false},
		{`{"importance": "low", "keep": false}`, "high", "low", false},
		{`{"importance": "normal"}`, "high", "", false},
		{`{"importance": ""}`, "low", "", false},
		{`{"importance": null}`, "high", "", false},
	} {
		task := &taskmodel.Task{Importance: c.was, Keep: !c.keep && strings.Contains(c.body, "keep")}
		if err := ApplyOrder(task, tlObj(t, c.body)); err != nil || task.Importance != c.want || task.Keep != c.keep {
			t.Errorf("%s: %q %v %v", c.body, task.Importance, task.Keep, err)
		}
	}
	for body, want := range map[string]string{
		`{"importance": "urgent"}`: "importance must be", `{"importance": 3}`: "importance must be",
		`{"keep": "yes"}`: "keep must be true or false",
	} {
		task := &taskmodel.Task{Importance: "low"}
		if err := ApplyOrder(task, tlObj(t, body)); !tlSays(err, refusal.RefusedInvalid, want) || task.Importance != "low" {
			t.Errorf("%s: %v, want refused", body, err)
		}
	}
}

// A whole number, or a string of one; anything else is refused by name.
func TestAsInt(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]int{`12`: 12, `-3`: -3, `"12"`: 12, `" -3 "`: -3, `0`: 0} {
		if n, err := AsInt(json.RawMessage(raw), "limit"); err != nil || n != want {
			t.Errorf("%s: %d %v", raw, n, err)
		}
	}
	for _, raw := range []string{`1.5`, `"1.5"`, `"x"`, `""`, `true`, `null`, `[1]`} {
		if _, err := AsInt(json.RawMessage(raw), "limit"); !tlSays(err, refusal.RefusedInvalid, "limit must be an integer") {
			t.Errorf("%s: %v, want refused", raw, err)
		}
	}
}

// A write that says what text it started from goes through while the
// task's text is still that, and is refused as a conflict when someone
// changed it meanwhile; a was that isn't an object is refused.
func TestTextUnchanged(t *testing.T) {
	t.Parallel()
	task := &taskmodel.Task{Title: "Buy milk", Description: "two"}
	for _, body := range []string{
		`{}`, `{"title": "x"}`,
		`{"title": "x", "was": {"title": " Buy milk "}}`,
		`{"title": "x", "description": "y", "was": {"title": "Buy milk", "description": "two"}}`,
		`{"description": "y", "was": {"title": "Old"}}`, // the title isn't written
		`{"title": "x", "was": {"description": "old"}}`, // the notes aren't written
	} {
		if err := TextUnchanged(task, tlObj(t, body)); err != nil {
			t.Errorf("%s: %v", body, err)
		}
	}
	for body, want := range map[string]string{
		`{"title": "x", "was": {"title": "Buy bread"}}`:       "changed this task's title",
		`{"description": "y", "was": {"description": "one"}}`: "changed this task's description",
	} {
		if err := TextUnchanged(task, tlObj(t, body)); !tlSays(err, refusal.RefusedConflict, want) {
			t.Errorf("%s: %v, want a conflict", body, err)
		}
	}
	if err := TextUnchanged(task, tlObj(t, `{"title": "x", "was": "Buy milk"}`)); !tlSays(err, refusal.RefusedInvalid, "was must be an object") {
		t.Errorf("was a string: %v", err)
	}
	// A text kept with other line ends or blanks around it (the API, a file
	// edited by hand) is what the dialog's fields make of it; one changed
	// within is not.
	for _, c := range []struct {
		field, kept, was string
		conflict         bool
	}{
		{"description", "a\r\nb", "a\nb", false},
		{"description", "a\rb", "a\nb", false},
		{"description", "\r\n  lead\nend \n", "lead\nend", false},
		{"description", "a\nb", "a\r\nb", false},
		{"description", "", " \r\n", false},
		{"title", " Buy\r\n milk\n", "Buy milk", false},
		{"description", "a\r\nb", "a\nc", true},
		{"description", "a\r\n\r\nb", "a\nb", true},
		{"description", "a\nb", "a b", true},
		{"description", "a  b", "a b", true},
		{"description", "a\n  b", "a\nb", true},
		{"description", "a  \nb", "a\nb", true},
		{"description", "", "a", true},
		{"title", "Buy  milk", "Buy milk", true},
		{"title", "Buy\nmilk", "Buy milk", true},
	} {
		task := &taskmodel.Task{Title: "T", Description: "D"}
		if c.field == "title" {
			task.Title = c.kept
		} else {
			task.Description = c.kept
		}
		err := TextUnchanged(task, tlObj(t, fmt.Sprintf(`{%q: "x", "was": {%q: %q}}`, c.field, c.field, c.was)))
		if (err != nil) != c.conflict || err != nil && !tlSays(err, refusal.RefusedConflict, "changed this task's "+c.field) {
			t.Errorf("%s kept %q, was %q: %v, conflict wanted: %v", c.field, c.kept, c.was, err, c.conflict)
		}
	}
}

// A history from a request or snapshot: entries with a time and an event
// Zonewiki knows, the time to the minute, who by only if it could be a
// user's name, a dated event's days only if they are days, a named one's
// users only if they are names; the rest left out, and capped.
func TestCleanHistory(t *testing.T) {
	t.Parallel()
	raw := `[
		{"at": "2026-01-01T10:00:59Z", "event": "created", "by": "anna"},
		{"at": "2026-01-01T10:01", "event": "hacked", "by": "anna"},
		{"at": 5, "event": "done"},
		{"at": "2026-01-01T10:02", "event": 7},
		5,
		{"at": "2026-01-01T10:03", "event": "done", "by": "Anna <a@b>", "from": "2026-01-01", "to": "x"},
		{"at": "2026-01-01T10:04", "event": "due", "by": "bo", "from": "2026-01-01", "to": "2026-13-45x"},
		{"at": "2026-01-01T10:05", "event": "assigned", "from": "bo", "to": "<script>"}
	]`
	want := []taskmodel.HistoryEntry{
		{At: "2026-01-01T10:00", Event: "created", By: "anna"},
		{At: "2026-01-01T10:03", Event: "done"},
		{At: "2026-01-01T10:04", Event: "due", By: "bo", From: "2026-01-01"},
		{At: "2026-01-01T10:05", Event: "assigned", From: "bo"},
	}
	if got := CleanHistory(json.RawMessage(raw)); !slices.Equal(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	for _, raw := range []string{`null`, `{}`, `"x"`, `[]`} {
		if got := CleanHistory(json.RawMessage(raw)); got == nil || len(got) != 0 {
			t.Errorf("%s: %#v, want none", raw, got)
		}
	}
	// Forty date moves after the making: the oldest go, the making stays.
	entries := []map[string]string{{"at": "2026-01-01T09:00", "event": "created", "by": "anna"}}
	for i := range 40 {
		entries = append(entries, map[string]string{"at": fmt.Sprintf("2026-01-02T10:%02d", i), "event": "due", "by": "anna"})
	}
	b, _ := json.Marshal(entries)
	if got := CleanHistory(b); len(got) != historyLimit+1 || got[0].Event != "created" {
		t.Errorf("capped to %d, first %+v", len(got), got[0])
	}
}

// Moves between lists push no other entry out of a full history: the last
// two ways into a list stay beside the cap, and those before them go first.
// So a write that moves the task drops no last entry of the history it
// found, by which the later of two copies is told (taskfiles, goesOn),
// whatever else the write logs.
func TestAWayIntoAListTakesNoEntrysPlaceInTheHistory(t *testing.T) {
	t.Parallel()
	entry := func(day, event string) taskmodel.HistoryEntry {
		return taskmodel.HistoryEntry{At: "2026-01-" + day + "T10:00", Event: event, By: "anna"}
	}
	full := []taskmodel.HistoryEntry{entry("01", "created")}
	for range historyLimit {
		full = append(full, entry("02", "due"))
	}
	h := full
	for _, day := range []string{"03", "04", "05"} {
		h = CapHistory(append(slices.Clone(h), entry(day, "listed")))
	}
	if want := append(slices.Clone(full), entry("04", "listed"), entry("05", "listed")); !slices.Equal(h, want) {
		t.Errorf("%d entries after three moves, want %d: %+v", len(h), len(want), h)
	}
	for _, writes := range [][]string{{"listed"}, {"due", "listed"}, {"listed", "described"}, {"moved", "listed", "assigned"}, {"done"}} {
		now := h
		for _, event := range writes {
			now = CapHistory(append(slices.Clone(now), entry("01", event))) // the clock set back
		}
		if last := h[len(h)-1]; !slices.Contains(now, last) {
			t.Errorf("a write of %v dropped the last entry before it, %+v: %+v", writes, last, now)
		}
	}
	roomy := append(slices.Clone(full[:10]), entry("03", "listed"), entry("04", "listed"))
	if got := CapHistory(roomy); !slices.Equal(got, roomy) {
		t.Errorf("a history with room lost a way in: %+v", got)
	}
}

// Comments from a request or snapshot: text needed, a time not (one written
// by hand has none), an id kept only if it could be one and isn't taken
// already, who by only a user's name.
func TestCleanComments(t *testing.T) {
	t.Parallel()
	raw := `[
		{"id": "c1", "at": "2026-01-01T10:00:59", "by": "anna", "text": " hello "},
		{"id": "c1", "at": "2026-01-01T10:01", "by": "bo", "text": "again"},
		{"id": "bad id!", "at": "2026-01-01T10:02", "by": "Bo Smith", "text": "x"},
		{"id": "c4", "by": "anna", "text": "no time"},
		{"id": "c5", "at": "2026-01-01T10:03", "text": 5},
		{"id": "c6", "at": "2026-01-01T10:04", "text": "   "},
		"x"
	]`
	got := CleanComments(json.RawMessage(raw))
	if len(got) != 4 {
		t.Fatalf("%+v", got)
	}
	if got[3] != (taskmodel.Comment{ID: "c4", By: "anna", Text: "no time"}) {
		t.Errorf("one without a time: %+v", got[3])
	}
	if got[0] != (taskmodel.Comment{ID: got[0].ID, At: "2026-01-01T10:00", By: "anna", Text: "hello"}) {
		t.Errorf("first: %+v", got[0])
	}
	if got[1].By != "bo" || got[1].Text != "again" {
		t.Errorf("second: %+v", got[1])
	}
	if a, b := got[0].ID, got[1].ID; a == "c1" || b == "c1" || a == b || len(a) != 8 || len(b) != 8 {
		t.Errorf("an id two have: %s and %s", a, b)
	}
	if got[2].ID == "bad id!" || got[2].ID == "" || got[2].By != "" || got[2].ID == got[1].ID {
		t.Errorf("a bad id and author: %+v", got[2])
	}
	if got := CleanComments(json.RawMessage(`null`)); got == nil || len(got) != 0 {
		t.Errorf("none: %#v", got)
	}
}

// The open tasks whose title or notes link to a page, by a wikilink (its
// name or slug) or a markdown link, with the first section linked; not a
// link to another page, or a page whose slug starts the same.
func TestFindTaskBacklinks(t *testing.T) {
	t.Parallel()
	open := []*taskmodel.Task{
		{ID: "t1", Title: "Read [[/main/Garden Plan]]", List: "home", Owner: taskmodel.UserOwner("anna")},
		{ID: "t2", Title: "Dig", Description: "see [[garden-plan#Soil Prep]] and [[garden-plan#Water]]", Comments: []taskmodel.Comment{{ID: "c"}}, Owner: taskmodel.SharedOwner()},
		{ID: "t3", Title: "Plant", Description: "[how](/page/main/garden-plan#seed-depth)", Owner: taskmodel.SharedOwner()},
		{ID: "t4", Title: "[[Other]] and [x](/page/main/garden-planner)", Owner: taskmodel.SharedOwner()},
		{ID: "t5", Title: "[[garden-plan|the plan]]", Owner: taskmodel.SharedOwner()},
		{ID: "t6", Title: "Nothing", Owner: taskmodel.SharedOwner()},
	}
	from := func(t *taskmodel.Task) place.From { return place.FromOwner(t.Owner) }
	got := FindTaskBacklinks(open, "main/garden-plan", from, func(string) bool { return false })
	var ids []string
	for _, l := range got {
		ids = append(ids, l.ID)
	}
	if !slices.Equal(ids, []string{"t1", "t2", "t3", "t5"}) {
		t.Fatalf("%v", ids)
	}
	if got[0].Section != "" || got[0].List != "home" || got[0].Owner != taskmodel.UserOwner("anna") || got[0].Title != open[0].Title {
		t.Errorf("t1: %+v", got[0])
	}
	if got[1].Section != "Soil Prep" || got[1].Anchor != render.SectionAnchor("Soil Prep") || got[1].Comments != 1 {
		t.Errorf("t2: %+v", got[1])
	}
	if got[2].Section != "seed depth" || got[2].Anchor != render.HeadingID("seed-depth") {
		t.Errorf("t3: %+v", got[2])
	}
	if FindTaskBacklinks(open, "main/other-page", from, func(string) bool { return false }) != nil {
		t.Error("a page none links to has backlinks")
	}
}

// A write's recurrence: its type, interval (at least one, at most
// RecIntervalMax) and what it counts from; the series' day of month and
// a start's lead kept while the dates stay, dropped when they move; an
// undo's whole recurrence as sent, null none, one without a type refused.
func TestApplyRecurrence(t *testing.T) {
	t.Parallel()
	lead := 2
	monthly := func() *taskmodel.Recurrence {
		l := lead
		return &taskmodel.Recurrence{Type: "monthly", Interval: 1, From: "due", Day: 31, Lead: &l}
	}
	for _, c := range []struct {
		name, body, due, start string
		want                   taskmodel.Recurrence
		none                   bool
	}{
		{"weekly", `{"rec_type": "weekly"}`, "2026-01-31", "", taskmodel.Recurrence{Type: "weekly", Interval: 1, From: "due"}, false},
		{"every 3 from completion", `{"rec_type": "daily", "rec_interval": "3", "rec_from": "completion"}`, "2026-01-31", "", taskmodel.Recurrence{Type: "daily", Interval: 3, From: "completion"}, false},
		{"interval 0 is 1", `{"rec_type": "yearly", "rec_interval": 0}`, "2026-01-31", "", taskmodel.Recurrence{Type: "yearly", Interval: 1, From: "due"}, false},
		{"the most", `{"rec_type": "daily", "rec_interval": 999}`, "2026-01-31", "", taskmodel.Recurrence{Type: "daily", Interval: 999, From: "due"}, false},
		{"resent: day and lead kept", `{"rec_type": "monthly"}`, "2026-01-31", "2026-01-29", taskmodel.Recurrence{Type: "monthly", Interval: 1, From: "due", Day: 31, Lead: &lead}, false},
		{"another type: lead kept, day not", `{"rec_type": "weekly"}`, "2026-01-31", "2026-01-29", taskmodel.Recurrence{Type: "weekly", Interval: 1, From: "due", Lead: &lead}, false},
		{"due moved: both dropped", `{"rec_type": "monthly"}`, "2026-02-27", "2026-01-29", taskmodel.Recurrence{Type: "monthly", Interval: 1, From: "due"}, false},
		{"start moved: lead dropped", `{"rec_type": "monthly"}`, "2026-01-31", "2026-01-20", taskmodel.Recurrence{Type: "monthly", Interval: 1, From: "due", Day: 31}, false},
		{"no rec_type, due moved", `{}`, "2026-02-27", "2026-01-29", taskmodel.Recurrence{Type: "monthly", Interval: 1, From: "due"}, false},
		{"no rec_type, nothing moved", `{}`, "2026-01-31", "2026-01-29", *monthly(), false},
		{"rec_type none", `{"rec_type": "none"}`, "2026-01-31", "2026-01-29", taskmodel.Recurrence{}, true},
		{"the interval alone", `{"rec_interval": 4}`, "2026-01-31", "2026-01-29", taskmodel.Recurrence{Type: "monthly", Interval: 4, From: "due", Day: 31, Lead: &lead}, false},
		{"from alone", `{"rec_from": "completion"}`, "2026-01-31", "2026-01-29", taskmodel.Recurrence{Type: "monthly", Interval: 1, From: "completion", Day: 31, Lead: &lead}, false},
		{"an undo's", `{"recurrence": {"type": "daily", "interval": 2, "day": 5, "lead": 2}}`, "2026-03-01", "", taskmodel.Recurrence{Type: "daily", Interval: 2, From: "due", Day: 5, Lead: &lead}, false},
		{"an undo's null", `{"recurrence": null}`, "2026-01-31", "2026-01-29", taskmodel.Recurrence{}, true},
	} {
		task := &taskmodel.Task{DueDate: c.due, StartDate: c.start, Recurrence: monthly()}
		err := ApplyRecurrence(task, tlObj(t, c.body), "2026-01-31", "2026-01-29", monthly())
		switch {
		case err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.none != (task.Recurrence == nil):
			t.Errorf("%s: %+v", c.name, task.Recurrence)
		case !c.none && !tlSameRec(*task.Recurrence, c.want):
			t.Errorf("%s: %+v, want %+v", c.name, *task.Recurrence, c.want)
		}
	}
	for body, want := range map[string]string{
		`{"rec_type": "daily", "rec_interval": 1000}`: "rec_interval must be at most 999",
		`{"rec_type": "daily", "rec_interval": "x"}`:  "rec_interval must be an integer",
		`{"recurrence": {"type": "hourly"}}`:          "recurrence must be null or have a type",
	} {
		task := &taskmodel.Task{DueDate: "2026-01-31"}
		if err := ApplyRecurrence(task, tlObj(t, body), "2026-01-31", "", &taskmodel.Recurrence{}); !tlSays(err, refusal.RefusedInvalid, want) {
			t.Errorf("%s: %v, want refused", body, err)
		}
	}
}

// What a write doesn't send of a recurrence stays the task's own; on a task
// that doesn't repeat, an interval or a from without a type is none.
func TestApplyRecurrenceKeepsWhatIsntSent(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, body string
		old        *taskmodel.Recurrence
		want       *taskmodel.Recurrence
	}{
		{"the type alone", `{"rec_type": "daily"}`, &taskmodel.Recurrence{Type: "weekly", Interval: 2, From: "completion"}, &taskmodel.Recurrence{Type: "daily", Interval: 2, From: "completion"}},
		{"back to due", `{"rec_from": "due"}`, &taskmodel.Recurrence{Type: "weekly", Interval: 2, From: "completion"}, &taskmodel.Recurrence{Type: "weekly", Interval: 2, From: "due"}},
		{"no series", `{"rec_interval": 3, "rec_from": "completion"}`, nil, nil},
	} {
		old := &taskmodel.Recurrence{}
		if c.old != nil {
			old = c.old
		}
		task := &taskmodel.Task{DueDate: "2026-01-31", Recurrence: c.old}
		if err := ApplyRecurrence(task, tlObj(t, c.body), "2026-01-31", "", old); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if got := task.Recurrence; (got == nil) != (c.want == nil) || got != nil && !tlSameRec(*got, *c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// tlSameRec: two recurrences alike, their leads by value.
func tlSameRec(a, b taskmodel.Recurrence) bool {
	if (a.Lead == nil) != (b.Lead == nil) || a.Lead != nil && *a.Lead != *b.Lead {
		return false
	}
	a.Lead, b.Lead = nil, nil
	return a == b
}

// A task put between two whose places are used up gets room made there:
// only the tasks of its space around that place are numbered anew, each
// in the order it had, those further off and another space's left as they
// were.
func TestMakeRoomRenumbersOnlyAround(t *testing.T) {
	t.Parallel()
	place := func(f float64) *float64 { return &f }
	dev := taskmodel.SpaceOwner("dev")
	var active []*taskmodel.Task
	for i := range 20 {
		f := float64(i)
		if i >= 11 {
			f = float64(i - 1)
		}
		if i == 11 {
			f = 10 + 1e-7 // crowded against 10
		}
		active = append(active, &taskmodel.Task{ID: string(rune('a' + i)), Owner: dev, SortOrder: place(f)})
	}
	x := &taskmodel.Task{ID: "x", Owner: dev, SortOrder: place(50)}
	other := &taskmodel.Task{ID: "Z", Owner: taskmodel.SharedOwner(), SortOrder: place(10.00000005)}
	active = append(active, x, other)
	before := map[string]float64{}
	for _, task := range active {
		before[task.ID] = *task.SortOrder
	}
	PlaceTasks(active, []tasksyntax.TaskMove{{ID: "x", After: "k", Before: "l"}})
	ranked := slices.Clone(active[:21])
	slices.SortStableFunc(ranked, func(a, b *taskmodel.Task) int {
		switch {
		case *a.SortOrder < *b.SortOrder:
			return -1
		case *a.SortOrder > *b.SortOrder:
			return 1
		}
		return 0
	})
	var order string
	for _, task := range ranked {
		order += task.ID
	}
	if order != "abcdefghijkxlmnopqrst" {
		t.Errorf("order %s", order)
	}
	for i, task := range ranked[:len(ranked)-1] {
		if next := *ranked[i+1].SortOrder; next-*task.SortOrder < orderStep {
			t.Errorf("%s and %s: %v apart", task.ID, ranked[i+1].ID, next-*task.SortOrder)
		}
	}
	changed := ""
	for _, task := range active {
		if *task.SortOrder != before[task.ID] {
			changed += task.ID
		}
	}
	if changed != "hijklmnox" {
		t.Errorf("numbered anew: %s, want those around the place and x", changed)
	}
}

// tlOrder: the ids of owner's tasks among active in their manual order,
// "-" for each with no place.
func tlOrder(active []*taskmodel.Task, owner taskmodel.Owner) string {
	var placed []*taskmodel.Task
	unplaced := ""
	for _, task := range active {
		switch {
		case task.Owner != owner:
		case task.SortOrder == nil:
			unplaced += "-"
		default:
			placed = append(placed, task)
		}
	}
	slices.SortStableFunc(placed, func(a, b *taskmodel.Task) int {
		switch {
		case *a.SortOrder < *b.SortOrder:
			return -1
		case *a.SortOrder > *b.SortOrder:
			return 1
		}
		return 0
	})
	out := ""
	for _, task := range placed {
		out += task.ID
	}
	return out + unplaced
}

// Tasks that came into a space go on top there, themselves: another owner's
// of one's id keeps its place.
func TestPutOnTopTakesTheTasksThemselves(t *testing.T) {
	t.Parallel()
	dev, main := taskmodel.SpaceOwner("dev"), taskmodel.SharedOwner()
	one, two := 1.0, 2.0
	came := &taskmodel.Task{ID: "x", Owner: dev, SortOrder: &two}
	other := &taskmodel.Task{ID: "x", Owner: main, SortOrder: &two}
	PutOnTop([]*taskmodel.Task{{ID: "a", Owner: dev, SortOrder: &one}, came, {ID: "s", Owner: main, SortOrder: &one}, other}, []*taskmodel.Task{came})
	if *came.SortOrder >= one || *other.SortOrder != two {
		t.Errorf("the one that came is at %v, the other at %v", *came.SortOrder, *other.SortOrder)
	}
}

// The tasks a move's write is about: those moved, and the one they are put
// beside where there is one; the ids given stay as they are.
func TestAMovesTasksAreThoseMovedAndTheOneBeside(t *testing.T) {
	ids := append(make([]string, 0, 3), "a", "b") // room for one more: an append in place would show
	for _, c := range []struct {
		pos  OrderPos
		want string
	}{
		{OrderPos{}, "a b"},
		{OrderPos{At: "top"}, "a b"},
		{OrderPos{At: "after", Task: "c"}, "a b c"},
		{OrderPos{At: "before", Task: "d"}, "a b d"},
	} {
		var got []string
		for _, ref := range c.pos.Refs(ids) {
			got = append(got, ref.ID)
		}
		if slices.Sort(got); strings.Join(got, " ") != c.want {
			t.Errorf("%+v: %q, want %q", c.pos, got, c.want)
		}
	}
}

// Tasks put at a position in their space's manual order: on top, at the
// bottom, after or before a task, several in the order asked; refused with
// nothing changed when a task is not open, the task to put them by is
// gone, is one of them or is in another space, or the position is none.
// Unplaced tasks of the space moved in are placed first, newest on top;
// another space's are left alone.
func TestMoveTo(t *testing.T) {
	t.Parallel()
	dev, main := taskmodel.SpaceOwner("dev"), taskmodel.SharedOwner()
	tasks := func() []*taskmodel.Task {
		var out []*taskmodel.Task
		for i, id := range []string{"a", "b", "c", "d"} {
			f := float64(i + 1)
			out = append(out, &taskmodel.Task{ID: id, Owner: dev, SortOrder: &f})
		}
		one := 1.0
		return append(out, &taskmodel.Task{ID: "s", Owner: main, SortOrder: &one})
	}
	for _, c := range []struct {
		ids  string
		pos  OrderPos
		want string
	}{
		{"d", OrderPos{At: "top"}, "dabc"},
		{"a", OrderPos{At: "bottom"}, "bcda"},
		{"a", OrderPos{At: "after", Task: "c"}, "bcad"},
		{"d", OrderPos{At: "before", Task: "b"}, "adbc"},
		{"d a", OrderPos{At: "after", Task: "b"}, "bdac"},
		{"c a", OrderPos{At: "top"}, "cabd"},
	} {
		active := tasks()
		if err := MoveTo(active, strings.Fields(c.ids), c.pos); err != nil || tlOrder(active, dev) != c.want || tlOrder(active, main) != "s" {
			t.Errorf("%s at %+v: %s %v, want %s", c.ids, c.pos, tlOrder(active, dev), err, c.want)
		}
	}
	for _, c := range []struct {
		ids  string
		pos  OrderPos
		want string
	}{
		{"x", OrderPos{At: "top"}, "Only an open task"},
		{"a", OrderPos{At: "after", Task: "zz"}, "is closed or not there"},
		{"a b", OrderPos{At: "after", Task: "b"}, "can't be put after or before itself"},
		{"a", OrderPos{At: "before", Task: "s"}, "is in another space"},
		{"a s", OrderPos{At: "after", Task: "b"}, "is in another space"},
		{"a", OrderPos{At: "middle"}, "A position is top, bottom"},
	} {
		active := tasks()
		if err := MoveTo(active, strings.Fields(c.ids), c.pos); !tlSays(err, refusal.RefusedInvalid, c.want) || tlOrder(active, dev) != "abcd" || tlOrder(active, main) != "s" {
			t.Errorf("%s at %+v: %v, %s, want refused", c.ids, c.pos, err, tlOrder(active, dev))
		}
	}
	// Tasks of a space and the main space's on top at once: each on top of
	// its own.
	active := tasks()
	if err := MoveTo(active, []string{"c", "s"}, OrderPos{At: "top"}); err != nil || tlOrder(active, dev) != "cabd" || tlOrder(active, main) != "s" {
		t.Errorf("two spaces: %v %s", err, tlOrder(active, dev))
	}
	// The unplaced of the space moved in: on top, newest first; the main
	// space's unplaced task is not written.
	active = tasks()
	active = append(active, &taskmodel.Task{ID: "u", Owner: dev, CreatedAt: "2026-01-01"}, &taskmodel.Task{ID: "v", Owner: dev, CreatedAt: "2026-01-02"},
		&taskmodel.Task{ID: "w", Owner: main})
	if err := MoveTo(active, []string{"a"}, OrderPos{At: "bottom"}); err != nil || tlOrder(active, dev) != "vubcda" || tlOrder(active, main) != "s-" {
		t.Errorf("unplaced: %v %s %s", err, tlOrder(active, dev), tlOrder(active, main))
	}
}

// Where each space is a store, each task's links resolve from its owner's space: a
// bare [[x]] of dev's task names dev/x, not main's; "/main/x" and
// /page/main/x name main's from anywhere; a link of a task whose owner has
// no space names nothing.
func TestFindTaskBacklinksPerTaskSpace(t *testing.T) {
	t.Parallel()
	open := []*taskmodel.Task{
		{ID: "dev", Title: "[[X]]", Owner: taskmodel.SpaceOwner("dev")},
		{ID: "main", Title: "[[x]]", Owner: taskmodel.SharedOwner()},
		{ID: "top", Title: "[[/main/x]]", Owner: taskmodel.SpaceOwner("dev")},
		{ID: "md", Description: "[x](/page/main/x)", Owner: taskmodel.SpaceOwner("dev")},
		{ID: "md-bad", Description: "[x](/page/nospace)", Owner: taskmodel.SpaceOwner("dev")},
		{ID: "none", Title: "[[x]]"},
	}
	from := func(t *taskmodel.Task) place.From { return place.FromOwner(t.Owner) }
	ids := func(slug string) []string {
		var out []string
		for _, l := range FindTaskBacklinks(open, slug, from, func(string) bool { return false }) {
			out = append(out, l.ID)
		}
		return out
	}
	if got := ids("main/x"); !slices.Equal(got, []string{"main", "top", "md"}) {
		t.Errorf("main/x: %v", got)
	}
	if got := ids("dev/x"); !slices.Equal(got, []string{"dev"}) {
		t.Errorf("dev/x: %v", got)
	}
	if got := ids("dev/X"); !slices.Equal(got, []string{"dev"}) {
		t.Errorf("dev/X, the written name: %v", got)
	}
	if got := ids("x"); got != nil {
		t.Errorf("x, no space's: %v", got)
	}
}

// A comment longer than commentMax is refused with the limit and its
// length, counted in characters as it would be stored (trimmed, a file's
// line ends); one of the limit is taken whole.
func TestCommentTextRefusesWhatIsTooLong(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ sent, stored string }{
		"at the limit":       {strings.Repeat("y", 2000), strings.Repeat("y", 2000)},
		"trimmed to it":      {"  \r\n" + strings.Repeat("y", 2000) + "\n ", strings.Repeat("y", 2000)},
		"a file's line ends": {strings.Repeat("y\r\n", 999) + "yy", strings.Repeat("y\n", 999) + "yy"},
		"characters":         {strings.Repeat("😀", 2000), strings.Repeat("😀", 2000)},
	} {
		if got, err := CommentText(c.sent); err != nil || got != c.stored {
			t.Errorf("%s: %d bytes kept of %d, %v", name, len(got), len(c.stored), err)
		}
	}
	for _, sent := range []string{strings.Repeat("y", 2001), " " + strings.Repeat("😀", 2001) + "\r\n"} {
		got, err := CommentText(sent)
		if want := "A comment has at most 2000 characters, this one has 2001"; got != "" || err == nil || err.Error() != want {
			t.Errorf("one too long: %d bytes, %v, want %q", len(got), err, want)
		}
	}
}

// A comment already there, or sent back, is kept whole, however long it is.
func TestCleanCommentListKeepsALongComment(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("y", 3007)
	got := CleanCommentList([]taskmodel.Comment{{ID: "c1", At: "2026-01-01T10:00", Text: long}})
	if len(got) != 1 || got[0].Text != long {
		t.Errorf("%d comments, of %d characters", len(got), len(got[0].Text))
	}
	sent, _ := json.Marshal(got)
	if got := CleanComments(sent); len(got) != 1 || got[0].Text != long {
		t.Errorf("sent back: %d comments, of %d characters", len(got), len(got[0].Text))
	}
}
