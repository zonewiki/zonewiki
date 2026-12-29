package tasklogic

import (
	"encoding/json"
	"testing"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskmodel"
)

func closingTask(closedAt string, keep bool, events ...taskmodel.HistoryEntry) *taskmodel.Task {
	return &taskmodel.Task{ID: "t", Title: "Saw", ClosedAt: closedAt, Keep: keep, History: events}
}

// The undo of a closing finds that one, or another made since: told by its
// time, who closed it and how, and how often in that minute.
func TestClosedAnew(t *testing.T) {
	e := func(at, event, by string) taskmodel.HistoryEntry {
		return taskmodel.HistoryEntry{At: "2026-01-05T" + at, Event: event, By: by}
	}
	mine, reopened := e("10:00", "done", "alice"), e("10:00", "reopened", "bob")
	const own = `{"closed_at": "2026-01-05T10:00:07", "at": "2026-01-05T10:00", "event": "done", "by": "alice", "times": 1}`
	const keep = `{"closed_at": null, "at": "2026-01-05T10:00", "event": "done", "by": "alice", "times": 1}`
	const at = "2026-01-05T10:00:07"
	for name, c := range map[string]struct {
		task  *taskmodel.Task
		sent  string
		anew  bool
		asker string
	}{
		"the undone one":                       {closingTask(at, false, mine), own, false, "alice"},
		"a comment's mention after it":         {closingTask(at, false, mine, e("10:05", "mentioned", "bob")), own, false, "alice"},
		"an earlier closing before it":         {closingTask(at, false, e("09:00", "wontdo", "bob"), mine), own, false, "alice"},
		"its entry lost, the time the same":    {closingTask(at, false, e("09:00", "done", "bob")), own, false, "alice"},
		"open by now":                          {closingTask("", false, mine, reopened), own, false, "alice"},
		"another time":                         {closingTask("2026-01-05T10:00:09", false, mine, reopened, mine), own, true, "alice"},
		"another's in the same second":         {closingTask(at, false, mine, reopened, e("10:00", "done", "bob")), own, true, "alice"},
		"another way in the same second":       {closingTask(at, false, mine, reopened, e("10:00", "wontdo", "alice")), own, true, "alice"},
		"the same again in the same second":    {closingTask(at, false, mine, reopened, mine), own, true, "alice"},
		"another's, which the click found":     {closingTask(at, false, mine), own, true, "bob"},
		"none named":                           {closingTask(at, false, mine), `null`, true, "alice"},
		"none named, no history":               {closingTask(at, false), `null`, true, ""},
		"no closing":                           {closingTask(at, false, mine), `"yes"`, true, "alice"},
		"a keep task's":                        {closingTask("", true, mine), keep, false, "alice"},
		"a keep task's, taken back already":    {closingTask("", true, e("09:00", "done", "bob")), keep, false, "alice"},
		"a keep task's, none left":             {closingTask("", true), keep, false, "alice"},
		"a keep task done again":               {closingTask("", true, mine, e("10:01", "done", "bob")), keep, true, "alice"},
		"a keep task done again in the minute": {closingTask("", true, mine, mine), keep, true, "alice"},
		"a keep task done again, mine lost":    {closingTask("", true, e("10:01", "done", "bob")), keep, true, "alice"},
		"a keep task closed since":             {closingTask(at, true, mine, e("10:00", "wontdo", "alice")), keep, true, "alice"},
	} {
		if got := closedAnew(c.task, json.RawMessage(c.sent), c.asker); got != c.anew {
			t.Errorf("%s: %v, want %v", name, got, c.anew)
		}
		err := UndoneClosing(c.task, jsonobj.Obj{"takes_back": json.RawMessage(c.sent)}, c.asker)
		rf, refused := refusal.RefusalOf(err)
		if refused != c.anew || refused && rf.Text() != "The task “Saw” was closed again since: undoing would take that along." {
			t.Errorf("%s: %v", name, err)
		}
		if err := UndoneClosing(c.task, jsonobj.Obj{}, c.asker); err != nil {
			t.Errorf("%s, no closing named: %v", name, err)
		}
	}
}

// Of two owners' closed tasks of one id the batch's undo reopens the one it
// closed, wherever it comes; a task that isn't the user's is not told of.
func TestToReopenTakesTheClosingItNames(t *testing.T) {
	entry := taskmodel.HistoryEntry{At: "2026-01-05T10:00", Event: "done", By: "alice"}
	twin, mine := closingTask("2025-01-01T08:00:00", false), closingTask("2026-01-05T10:00:07", false, entry)
	data := tlObj(t, `{"takes_back": {"t": {"closed_at": "2026-01-05T10:00:07", "at": "2026-01-05T10:00", "event": "done", "by": "alice", "times": 1}}}`)
	ids := taskmodel.TaskRefs{{ID: "t"}: true}
	all := func(*taskmodel.Task) bool { return true }
	moving, left := ToReopen([]*taskmodel.Task{twin, mine}, ids, data, "alice", all)
	if len(moving) != 1 || moving[0] != mine || len(left) != 0 {
		t.Errorf("reopened %v, left %v", moving, left)
	}
	moving, left = ToReopen([]*taskmodel.Task{twin}, ids, data, "alice", all)
	if len(moving) != 0 || len(left) != 1 {
		t.Errorf("closed anew: reopened %v, left %v", moving, left)
	}
	if moving, left = ToReopen([]*taskmodel.Task{twin}, ids, data, "alice", func(*taskmodel.Task) bool { return false }); len(moving)+len(left) != 0 {
		t.Errorf("not the user's: reopened %v, left %v", moving, left)
	}
	if moving, _ = ToReopen([]*taskmodel.Task{twin, mine}, ids, jsonobj.Obj{}, "alice", all); len(moving) != 1 || moving[0] != twin {
		t.Errorf("no closing named: reopened %v", moving)
	}
	// Both copies named, each with its own closing.
	twin.Owner, mine.Owner = taskmodel.SpaceOwner("dev"), taskmodel.SharedOwner()
	copies := RefSet([]string{"t@dev", "t@main"})
	data = tlObj(t, `{"takes_back": {"t@main": {"closed_at": "2026-01-05T10:00:07", "at": "2026-01-05T10:00", "event": "done", "by": "alice", "times": 1},
		"t@dev": {"closed_at": "2024-01-01T08:00:00", "at": "2024-01-01T08:00", "event": "done", "by": "alice", "times": 1}}}`)
	if moving, left = ToReopen([]*taskmodel.Task{twin, mine}, copies, data, "alice", all); len(moving) != 1 || moving[0] != mine || len(left) != 1 || left[0] != twin {
		t.Errorf("both named: reopened %v, left %v", moving, left)
	}
	if moving, left = ToReopen([]*taskmodel.Task{mine}, ids, tlObj(t, `{"takes_back": null}`), "alice", all); len(moving) != 0 || len(left) != 1 {
		t.Errorf("no closings in it: reopened %v, left %v", moving, left)
	}
}
