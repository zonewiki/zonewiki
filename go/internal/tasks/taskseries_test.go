package tasks

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared"
)

// seriesContent: a content whose today is Friday 2026-12-11, at noon,
// with the user alice, whose own list it writes in.
func seriesContent(t *testing.T) *Tasks {
	t.Helper()
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "alice")
	clock(t, cn, time.Date(2026, 12, 11, 12, 0, 0, 0, cn.Zone()))
	return cn
}

// seriesBody: a write's body, given as JSON.
func seriesBody(t *testing.T, s string) jsonobj.Obj {
	t.Helper()
	var o jsonobj.Obj
	if err := json.Unmarshal([]byte(s), &o); err != nil {
		t.Fatal(err)
	}
	return o
}

// seriesTask: a task alice makes with this body.
func seriesTask(t *testing.T, cn *Tasks, body string) *access.Task {
	t.Helper()
	task, err := cn.CreateTask(access.AsUser("alice"), seriesBody(t, body), "Create task")
	if err != nil {
		t.Fatal(err)
	}
	return task
}

// seriesWrite: alice writes body to the task id; the task as written.
func seriesWrite(t *testing.T, cn *Tasks, id, body string) *access.Task {
	t.Helper()
	task, err := cn.UpdateTask(access.AsUser("alice"), id, seriesBody(t, body), "")
	if err != nil {
		t.Fatalf("%s: %v", body, err)
	}
	return task
}

// seriesOpen: the open tasks alice sees, by id.
func seriesOpen(cn *Tasks) map[string]*access.Task { return openByID(cn, "alice") }

// seriesNext: the task id completed (or what body says), and the open
// occurrence that follows it; nil when there is none.
func seriesNext(t *testing.T, cn *Tasks, id, body string) *access.Task {
	t.Helper()
	seriesWrite(t, cn, id, body)
	for _, o := range seriesOpen(cn) {
		if o.SpawnedFrom == id {
			return o
		}
	}
	return nil
}

// Completing (or skipping) one occurrence of a series spawns the next:
// due date, else start date, drives it; the start keeps its gap to the due
// date, and is never before today (the gap remembered as the series' lead
// until a date is moved); from the completion steps from today; a series
// without a date gets a due date. Today is 2026-12-11.
func TestTheNextOccurrenceOfASeries(t *testing.T) {
	t.Parallel()
	cn := seriesContent(t)
	for _, c := range []struct {
		name, body, write string
		due, start        string
		lead              int // -1 none
	}{
		{"daily", `{"due_date": "2026-12-21", "rec_type": "daily", "rec_interval": 1}`, "", "2026-12-22", "", -1},
		{"both dates carry the gap", `{"due_date": "2026-12-21", "start_date": "2026-12-18", "rec_type": "weekly"}`, "", "2026-12-28", "2026-12-25", -1},
		{"the gap from the completion", `{"due_date": "2026-12-21", "start_date": "2026-12-19", "rec_type": "daily", "rec_interval": 5, "rec_from": "completion"}`, "", "2026-12-16", "2026-12-14", -1},
		{"the gap across a month's end", `{"due_date": "2099-01-31", "start_date": "2099-01-28", "rec_type": "monthly"}`, "", "2099-02-28", "2099-02-25", -1},
		{"a yearly's gap", `{"due_date": "2026-07-01", "start_date": "2026-06-21", "rec_type": "yearly", "rec_interval": 1}`, "", "2027-07-01", "2027-06-21", -1},
		{"no gap", `{"due_date": "2099-06-10", "start_date": "2099-06-10", "rec_type": "daily"}`, "", "2099-06-11", "2099-06-11", -1},
		{"a start alone drives it", `{"start_date": "2026-12-18", "rec_type": "weekly"}`, "", "", "2026-12-25", -1},
		{"a start alone from the completion", `{"start_date": "2026-12-18", "rec_type": "weekly", "rec_from": "completion"}`, "", "", "2026-12-18", -1},
		{"a stale start catches up on its weekday", `{"start_date": "2026-11-11", "rec_type": "weekly"}`, "", "", "2026-12-16", -1},
		{"overdue: the start not before today", `{"due_date": "2026-11-20", "start_date": "2026-11-14", "rec_type": "weekly"}`, "", "2026-12-11", "2026-12-11", 6},
		{"a daily's start clamped to today", `{"due_date": "2026-12-10", "start_date": "2026-12-08", "rec_type": "daily"}`, "", "2026-12-11", "2026-12-11", 2},
		{"an unclamped start keeps no lead", `{"due_date": "2026-12-14", "start_date": "2026-12-12", "rec_type": "weekly"}`, "", "2026-12-21", "2026-12-19", -1},
		{"no date: a due date", `{"rec_type": "daily", "rec_interval": 1}`, "", "2026-12-12", "", -1},
		{"overdue from the completion", `{"due_date": "2026-12-01", "rec_type": "daily", "rec_interval": 3, "rec_from": "completion"}`, "", "2026-12-14", "", -1},
		{"from the completion without a due date", `{"rec_type": "weekly", "rec_from": "completion"}`, "", "2026-12-18", "", -1},
		{"skipped: the next after today", `{"due_date": "2026-12-13", "rec_type": "daily"}`, `{"skip": true}`, "2026-12-14", "", -1},
		{"skipped overdue start: tomorrow", `{"start_date": "2026-12-08", "rec_type": "daily"}`, `{"skip": true}`, "", "2026-12-12", -1},
	} {
		task := seriesTask(t, cn, `{"title": "Series", `+c.body[1:])
		write := c.write
		if write == "" {
			write = `{"completed": true}`
		}
		next := seriesNext(t, cn, task.ID, write)
		if next == nil {
			t.Errorf("%s: no next occurrence", c.name)
			continue
		}
		lead := -1
		if next.Recurrence.Lead != nil {
			lead = *next.Recurrence.Lead
		}
		if next.DueDate != c.due || next.StartDate != c.start || lead != c.lead {
			t.Errorf("%s: due %q start %q lead %d, want %q %q %d", c.name, next.DueDate, next.StartDate, lead, c.due, c.start, c.lead)
		}
	}
}

// The next occurrence is the series' own: its title, tags and recurrence,
// open; a task with no recurrence spawns none, nor does one closed as
// won't do; a skipped one is closed as won't do.
func TestWhatTheNextOccurrenceCarries(t *testing.T) {
	t.Parallel()
	cn := seriesContent(t)
	task := seriesTask(t, cn, `{"title": "Daily standup", "due_date": "2026-12-21", "rec_type": "weekly", "rec_interval": 2}`)
	seriesWrite(t, cn, task.ID, `{"tags": ["work", "standup"]}`)
	next := seriesNext(t, cn, task.ID, `{"completed": true}`)
	if next == nil || next.Title != "Daily standup" || !slices.Equal(next.Tags, []string{"work", "standup"}) || !next.IsOpen() || next.WontDo {
		t.Fatalf("the next occurrence: %+v", next)
	}
	if r := next.Recurrence; r.Type != "weekly" || r.Interval != 2 || r.From != "due" || r.Day != 0 || r.Lead != nil {
		t.Errorf("its recurrence: %+v", r)
	}
	one := seriesTask(t, cn, `{"title": "One-off"}`)
	dropped := seriesTask(t, cn, `{"title": "Repeating", "due_date": "2025-03-01", "rec_type": "daily"}`)
	skipped := seriesTask(t, cn, `{"title": "Skipped", "due_date": "2026-12-13", "rec_type": "daily"}`)
	plain := seriesTask(t, cn, `{"title": "Plain"}`)
	for id, write := range map[string]string{one.ID: `{"completed": true}`, dropped.ID: `{"wont_do": true}`} {
		if next := seriesNext(t, cn, id, write); next != nil {
			t.Errorf("%s spawned %+v", write, next)
		}
	}
	if got := seriesWrite(t, cn, skipped.ID, `{"skip": true}`); !got.WontDo || got.IsOpen() {
		t.Errorf("a skipped occurrence: wont_do %v, closed %q", got.WontDo, got.ClosedAt)
	}
	if got := seriesWrite(t, cn, plain.ID, `{"skip": true}`); !got.WontDo || got.IsOpen() {
		t.Errorf("a skip of no series: wont_do %v, closed %q", got.WontDo, got.ClosedAt)
	}
	open := seriesOpen(cn)
	for _, id := range []string{one.ID, dropped.ID, skipped.ID, plain.ID} {
		if open[id] != nil {
			t.Errorf("%s is still open", open[id].Title)
		}
	}
}

// A monthly series on the 31st returns to it after a shorter month, a
// start alone too; a re-save of the dialog (the same type and date) and an
// undo that sends the old recurrence keep that day; moving the date, alone
// or with the dialog, makes the new day the series'.
func TestAMonthlySeriesKeepsItsDay(t *testing.T) {
	t.Parallel()
	cn := seriesContent(t)
	chain := func(body string, field func(*access.Task) string, n int) []string {
		task := seriesTask(t, cn, body)
		var got []string
		for range n {
			if task = seriesNext(t, cn, task.ID, `{"completed": true}`); task == nil {
				t.Fatalf("%s: the series ended", body)
			}
			got = append(got, field(task))
		}
		return got
	}
	due := func(t *access.Task) string { return t.DueDate }
	start := func(t *access.Task) string { return t.StartDate }
	if got := chain(`{"title": "Month end", "due_date": "2099-01-31", "rec_type": "monthly"}`, due, 3); !slices.Equal(got, []string{"2099-02-28", "2099-03-31", "2099-04-30"}) {
		t.Errorf("due on the 31st: %q", got)
	}
	if got := chain(`{"title": "Start end", "start_date": "2099-01-31", "rec_type": "monthly"}`, start, 2); !slices.Equal(got, []string{"2099-02-28", "2099-03-31"}) {
		t.Errorf("starting on the 31st: %q", got)
	}
	if got := chain(`{"title": "Leap", "due_date": "2092-02-29", "rec_type": "yearly"}`, due, 4); !slices.Equal(got, []string{"2093-02-28", "2094-02-28", "2095-02-28", "2096-02-29"}) {
		t.Errorf("yearly on Feb 29: %q", got)
	}
	for _, c := range []struct{ name, write, want string }{
		{"the dialog re-saved", `{"title": "Rent", "due_date": "2099-02-28", "rec_type": "monthly", "rec_interval": 1}`, "2099-03-31"},
		{"a start date set", `{"due_date": "2099-02-28", "start_date": "2099-02-20", "rec_type": "monthly", "rec_interval": 1}`, "2099-03-31"},
		{"the date moved alone", `{"due_date": "2099-03-10"}`, "2099-04-10"},
		{"the date moved in the dialog", `{"due_date": "2099-02-15", "rec_type": "monthly", "rec_interval": 1}`, "2099-03-15"},
	} {
		first := seriesTask(t, cn, `{"title": "Rent", "due_date": "2099-01-31", "rec_type": "monthly"}`)
		spawned := seriesNext(t, cn, first.ID, `{"completed": true}`)
		if spawned.Recurrence.Day != 31 {
			t.Fatalf("%s: the series' day is %d", c.name, spawned.Recurrence.Day)
		}
		seriesWrite(t, cn, spawned.ID, c.write)
		if next := seriesNext(t, cn, spawned.ID, `{"completed": true}`); next.DueDate != c.want {
			t.Errorf("%s: next due %s, want %s", c.name, next.DueDate, c.want)
		}
	}
	first := seriesTask(t, cn, `{"title": "Rent", "due_date": "2099-01-31", "rec_type": "monthly"}`)
	spawned := seriesNext(t, cn, first.ID, `{"completed": true}`)
	rec, _ := json.Marshal(spawned.Recurrence)
	history, _ := json.Marshal(spawned.History)
	seriesWrite(t, cn, spawned.ID, `{"due_date": "2099-03-10"}`)
	undone := seriesWrite(t, cn, spawned.ID, `{"due_date": "2099-02-28", "recurrence": `+string(rec)+`, "history": `+string(history)+`}`)
	if *undone.Recurrence != *spawned.Recurrence || len(undone.History) != len(spawned.History) {
		t.Errorf("undone: %+v %d entries, want %+v %d", *undone.Recurrence, len(undone.History), *spawned.Recurrence, len(spawned.History))
	}
	if next := seriesNext(t, cn, spawned.ID, `{"completed": true}`); next.DueDate != "2099-03-31" {
		t.Errorf("after the undo: next due %s, want 2099-03-31", next.DueDate)
	}
}

// A start clamped to today remembers the gap for the next occurrence
// (which starts 3 days before its due date again) and keeps it while the
// dialog is re-saved as it was; moving a date forgets it.
func TestASeriesLeadComesBack(t *testing.T) {
	t.Parallel()
	cn := seriesContent(t)
	task := seriesTask(t, cn, `{"title": "Weekly", "start_date": "2026-12-03", "due_date": "2026-12-06", "rec_type": "weekly"}`)
	first := seriesNext(t, cn, task.ID, `{"completed": true}`)
	if first.StartDate != "2026-12-11" || first.DueDate != "2026-12-13" || first.Recurrence.Lead == nil || *first.Recurrence.Lead != 3 {
		t.Fatalf("first: %s %s %+v", first.StartDate, first.DueDate, first.Recurrence)
	}
	same := seriesWrite(t, cn, first.ID, `{"rec_type": "weekly", "start_date": "2026-12-11", "due_date": "2026-12-13"}`)
	if same.Recurrence.Lead == nil || *same.Recurrence.Lead != 3 {
		t.Errorf("re-saved: %+v, want lead 3", same.Recurrence)
	}
	second := seriesNext(t, cn, first.ID, `{"completed": true}`)
	if second.StartDate != "2026-12-17" || second.DueDate != "2026-12-20" || second.Recurrence.Lead != nil {
		t.Errorf("second: %s %s %+v", second.StartDate, second.DueDate, second.Recurrence)
	}
	if moved := seriesWrite(t, cn, second.ID, `{"due_date": "2026-12-22"}`); moved.Recurrence.Lead != nil {
		t.Errorf("a date moved: %+v, want no lead", moved.Recurrence)
	}
	daily := seriesTask(t, cn, `{"title": "Daily", "start_date": "2026-12-08", "due_date": "2026-12-10", "rec_type": "daily"}`)
	next := seriesNext(t, cn, daily.ID, `{"completed": true}`)
	if moved := seriesWrite(t, cn, next.ID, `{"due_date": "2026-12-15"}`); moved.Recurrence.Lead != nil {
		t.Errorf("a daily's date moved: %+v, want no lead", moved.Recurrence)
	}
}

// Reopening an occurrence takes back the next one it spawned while that
// is as it was spawned; one changed in any way (a comment, notes, tags,
// title, date) is kept, and completing again spawns no second. Reopening
// a skip takes its next back too; reopening a task of no series changes
// nothing else.
func TestReopeningAnOccurrence(t *testing.T) {
	t.Parallel()
	cn := seriesContent(t)
	alice := access.AsUser("alice")
	task := seriesTask(t, cn, `{"title": "Repeating", "due_date": "2025-03-01", "rec_type": "daily"}`)
	seriesNext(t, cn, task.ID, `{"completed": true}`)
	seriesWrite(t, cn, task.ID, `{"completed": false}`)
	if open := seriesOpen(cn); len(open) != 1 || open[task.ID] == nil || !open[task.ID].IsOpen() {
		t.Errorf("reopened: %v", open)
	}
	seriesWrite(t, cn, task.ID, `{"completed": true}`) // its next again, to keep below
	skipped := seriesTask(t, cn, `{"title": "Skipped", "due_date": "2026-12-13", "rec_type": "daily"}`)
	seriesNext(t, cn, skipped.ID, `{"skip": true}`)
	if back := seriesWrite(t, cn, skipped.ID, `{"wont_do": false}`); back.WontDo || !back.IsOpen() {
		t.Errorf("a skip reopened: %+v", back)
	}
	for _, change := range []string{"comment", `{"description": "notes"}`, `{"tags": ["x"]}`, `{"title": "Renamed"}`, `{"due_date": "2099-01-01"}`} {
		task := seriesTask(t, cn, `{"title": "Weekly", "due_date": "2026-12-11", "rec_type": "weekly"}`)
		next := seriesNext(t, cn, task.ID, `{"completed": true}`)
		if change == "comment" {
			if _, err := cn.AddComment(alice, next.ID, "called Bob", "Comment"); err != nil {
				t.Fatal(err)
			}
		} else {
			seriesWrite(t, cn, next.ID, change)
		}
		seriesWrite(t, cn, task.ID, `{"completed": false}`)
		open := seriesOpen(cn)
		if open[task.ID] == nil || open[next.ID] == nil {
			t.Errorf("%s: reopened, the next is gone", change)
		}
		if again := seriesNext(t, cn, task.ID, `{"completed": true}`); again == nil || again.ID != next.ID {
			t.Errorf("%s: completed again, the next is %+v", change, again)
		}
	}
	before := len(seriesOpen(cn))
	one := seriesTask(t, cn, `{"title": "Task A"}`)
	seriesWrite(t, cn, one.ID, `{"completed": true}`)
	seriesWrite(t, cn, one.ID, `{"completed": false}`)
	if open := seriesOpen(cn); len(open) != before+1 || open[one.ID] == nil {
		t.Errorf("a task of no series reopened: %d open, want %d", len(open), before+1)
	}
	if open := seriesOpen(cn); open[skipped.ID] == nil {
		t.Error("the reopened skip is gone")
	}
	for _, o := range seriesOpen(cn) {
		if o.SpawnedFrom == skipped.ID {
			t.Errorf("the skip's next is still open: %+v", o)
		}
	}
}

// A skip reopened and skipped again (what the undo of its reopening sends:
// closedAs in js/taskdata.js) leaves the one next occurrence the first skip
// made: as it was, but for its id and the log, or, where someone changed it
// meanwhile, that one itself with their change. (A place they
// gave it in the manual order is lost: tasklogic.UntouchedSpawn.)
func TestASkipAgainGivesBackTheSameNextOccurrence(t *testing.T) {
	t.Parallel()
	for _, change := range []string{"", "comment", `{"due_date": "2099-01-01"}`, `{"tags": ["x"]}`, `{"description": "Theirs"}`,
		`{"assignee": "alice"}`, `{"assignee": null}`, `{"rec_type": "weekly"}`, `{"rec_type": null}`, `{"follow": true}`, `{"start_date": "2026-12-12"}`, `{"keep": true}`} {
		cn := seriesContent(t)
		accesstest.Users(t, cn.Access, "alice", "bob")
		cn.WithPagesLocked(func(ph shared.PagesHeld) { teamList(t, ph, cn, "alice") })
		alice := access.AsUser("alice")
		seriesTask(t, cn, `{"title": "Below"}`)
		task := seriesTask(t, cn, `{"title": "Water", "description": "The plants", "tags": ["home"], "importance": "high", "list": "team", "assignee": "bob", "due_date": "2026-12-08", "rec_type": "daily"}`)
		seriesTask(t, cn, `{"title": "Above"}`)
		if _, err := cn.AddComment(alice, task.ID, "called Bob", "Comment"); err != nil {
			t.Fatal(err)
		}
		next := seriesNext(t, cn, task.ID, `{"skip": true}`)
		switch change {
		case "":
		case "comment":
			if _, err := cn.AddComment(alice, next.ID, "theirs", "Comment"); err != nil {
				t.Fatal(err)
			}
		default:
			seriesWrite(t, cn, next.ID, change)
		}
		want := *seriesOpen(cn)[next.ID]
		seriesWrite(t, cn, task.ID, `{"completed": false}`)
		for range 2 { // the undo, and tried again
			seriesWrite(t, cn, task.ID, `{"skip": true}`)
		}
		var nexts []*access.Task
		for _, o := range seriesOpen(cn) {
			if o.SpawnedFrom == task.ID {
				nexts = append(nexts, o)
			}
		}
		if len(nexts) != 1 || len(seriesOpen(cn)) != 3 {
			t.Errorf("%s: %d next occurrences of %d open, want 1 of 3", change, len(nexts), len(seriesOpen(cn)))
			continue
		}
		got := *nexts[0]
		if change == "" {
			if !reflect.DeepEqual(got.Tags, task.Tags) || got.DueDate != "2026-12-12" || !reflect.DeepEqual(got.SortOrder, task.SortOrder) || got.Assignee != "bob" {
				t.Errorf("the next occurrence is %+v", got)
			}
			got.ID, got.History, want.ID, want.History = "", nil, "", nil
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: the next occurrence is\n%+v, want\n%+v", change, got, want)
		}
	}
}

// A won't do closes a task and a reopen brings it back; completing it
// after is no won't do.
func TestWontDoAndBack(t *testing.T) {
	t.Parallel()
	cn := seriesContent(t)
	task := seriesTask(t, cn, `{"title": "Drop me"}`)
	if task.WontDo {
		t.Error("a new task is won't do")
	}
	if got := seriesWrite(t, cn, task.ID, `{"wont_do": true}`); !got.WontDo || got.IsOpen() {
		t.Errorf("won't do: %v, closed %q", got.WontDo, got.ClosedAt)
	}
	if seriesOpen(cn)[task.ID] != nil {
		t.Error("a won't do is open")
	}
	if got := seriesWrite(t, cn, task.ID, `{"wont_do": false}`); got.WontDo || !got.IsOpen() || seriesOpen(cn)[task.ID] == nil {
		t.Errorf("reopened: %v, closed %q", got.WontDo, got.ClosedAt)
	}
	if got := seriesWrite(t, cn, task.ID, `{"completed": true}`); got.WontDo || got.IsOpen() {
		t.Errorf("completed: won't do %v, closed %q", got.WontDo, got.ClosedAt)
	}
}

// A task's fields as a create and an update take them: a title that is
// empty, blank or missing is refused, so is a field of the wrong kind, and
// nothing is written; a start date is set, cleared and none by default; a
// date is kept and stored zero-padded.
func TestATaskWritesFields(t *testing.T) {
	t.Parallel()
	cn := seriesContent(t)
	alice := access.AsUser("alice")
	for body, want := range map[string]string{
		`{"title": ""}`: "Title cannot be empty", `{"title": "   "}`: "Title cannot be empty", `{}`: "Title cannot be empty",
		`{"title": 5}`:                                                 "title must be a string",
		`{"title": "T", "description": ["x"]}`:                         "description must be a string",
		`{"title": "T", "tags": 7}`:                                    "tags must be a list of strings",
		`{"title": "T", "tags": [1, 2]}`:                               "tags must be a list of strings",
		`{"title": "T", "due_date": 20990101}`:                         "Invalid date format, expected YYYY-MM-DD",
		`{"title": "T", "start_date": 20990101}`:                       "Invalid date format, expected YYYY-MM-DD",
		`{"title": "T", "start_date": "20-07-2026"}`:                   "Invalid date format, expected YYYY-MM-DD",
		`{"title": "T", "rec_type": "daily", "rec_interval": "often"}`: "rec_interval must be an integer",
		`{"title": "T", "rec_type": "yearly", "rec_interval": 100000}`: "rec_interval must be at most 999",
	} {
		if _, err := cn.CreateTask(alice, seriesBody(t, body), "Create task"); err == nil || err.Error() != want {
			t.Errorf("create %s: %v, want %q", body, err, want)
		}
	}
	if open := seriesOpen(cn); len(open) != 0 {
		t.Errorf("refused creates wrote %d tasks", len(open))
	}
	task := seriesTask(t, cn, `{"title": "Valid", "due_date": "2026-1-5", "start_date": "2026-1- 3"}`)
	if task.DueDate != "2026-01-05" || task.StartDate != "2026-01-03" {
		t.Errorf("created with %q %q", task.DueDate, task.StartDate)
	}
	for body, want := range map[string]string{
		`{"title": ""}`:                      "Title cannot be empty",
		`{"due_date": "31-12-2025"}`:         "Invalid date format, expected YYYY-MM-DD",
		`{"start_date": "not-a-date"}`:       "Invalid date format, expected YYYY-MM-DD",
		`{"recurrence": {"type": "hourly"}}`: "recurrence must be null or have a type",
	} {
		if _, err := cn.UpdateTask(alice, task.ID, seriesBody(t, body), ""); err == nil || err.Error() != want {
			t.Errorf("update %s: %v, want %q", body, err, want)
		}
	}
	got := seriesWrite(t, cn, task.ID, `{"due_date": "2026-2-9", "last_done": "2025-12-1", "start_date": "2026-2-1"}`)
	if got.DueDate != "2026-02-09" || got.LastDone != "2025-12-01" || got.StartDate != "2026-02-01" {
		t.Errorf("updated to %q %q %q", got.DueDate, got.LastDone, got.StartDate)
	}
	if h := got.History; !slices.ContainsFunc(h, func(e HistoryEntry) bool { return e.Event == "due" && e.To == "2026-02-09" }) {
		t.Errorf("history: %+v", h)
	}
	var stored, at string
	if x := openByID(cn, "alice")[task.ID]; x != nil {
		at = cn.TaskFiles.PathIn(x.Owner, x.List, "tasks.json")
		stored = accesstest.File(t, cn.Access, at)
	}
	if !strings.Contains(stored, `"2026-02-09"`) || !strings.Contains(stored, `"2026-02-01"`) || strings.Contains(stored, "2026-2-") || strings.Contains(stored, "2026-1-") {
		t.Errorf("stored at %q: %s", at, stored)
	}
	for body, want := range map[string]string{`{"start_date": null}`: "", `{"due_date": ""}`: "", `{"due_date": null}`: ""} {
		got := seriesWrite(t, cn, task.ID, body)
		if got.StartDate != want && strings.Contains(body, "start") || got.DueDate != want && strings.Contains(body, "due") {
			t.Errorf("%s: due %q start %q", body, got.DueDate, got.StartDate)
		}
	}
	if none := seriesTask(t, cn, `{"title": "No plan"}`); none.StartDate != "" || none.DueDate != "" || none.WontDo {
		t.Errorf("a new task: %+v", none)
	}
	if rec := seriesTask(t, cn, `{"title": "Rent", "rec_type": "monthly", "rec_anchor": "plan"}`).Recurrence; rec == nil || rec.From != "due" {
		t.Errorf("a monthly's recurrence: %+v", rec)
	}
}
