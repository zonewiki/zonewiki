package tasks

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
)

// repeatOnceNexts: how many tasks, open or closed, follow the task id.
func repeatOnceNexts(cn *Tasks, id string) int {
	n := 0
	recs, _, _, _ := cn.TaskRecords()
	for _, r := range recs {
		if r.task.SpawnedFrom == id {
			n++
		}
	}
	return n
}

// A repeating task reopened and closed again makes no second next
// occurrence while the series goes on from the one it made, however the
// task was reopened (an undo's, which sends the history back, leaves no
// trace there) and is closed again, and wherever the next one went; it
// makes one where that ended the series or is deleted.
func TestAReopenedRepeatingTaskMakesNoSecondNextOccurrence(t *testing.T) {
	t.Parallel()
	const done, skip = `{"completed": true}`, `{"skip": true}`
	for _, c := range []struct {
		name   string
		next   []string // what is written to the next occurrence
		reopen string
		again  string
		want   int
	}{
		{"done", []string{done}, `{"completed": false}`, done, 1},
		{"done, the task reopened by an undo", []string{done}, `{"completed": false, "history": []}`, done, 1},
		{"done, the task skipped", []string{done}, `{"completed": false}`, skip, 1},
		{"skipped", []string{skip}, `{"completed": false}`, done, 1},
		{"skipped, the task too", []string{skip}, `{"completed": false}`, skip, 1},
		{"renamed and given a day", []string{`{"title": "Else", "due_date": "2027-02-01"}`, done}, `{"completed": false}`, done, 1},
		{"in another list", []string{`{"list": "later"}`, done}, `{"completed": false}`, done, 1},
		{"in another list, the task too", []string{done}, `{"completed": false, "list": "later"}`, done, 1},
		{"won't do", []string{`{"wont_do": true}`}, `{"completed": false}`, done, 2},
		{"won't do, the task skipped", []string{`{"wont_do": true}`}, `{"completed": false}`, skip, 2},
		{"done, its repeat taken off", []string{`{"rec_type": ""}`, done}, `{"completed": false}`, done, 2},
		{"open, its repeat taken off", []string{`{"rec_type": ""}`}, `{"completed": false}`, done, 1},
		{"deleted", nil, `{"completed": false}`, done, 1},
	} {
		cn := taskMoveWiki(t)
		task := seriesTask(t, cn, `{"title": "Water", "list": "board", "due_date": "2026-12-08", "rec_type": "daily"}`)
		like := seriesTask(t, cn, `{"title": "Water", "list": "board", "due_date": "2026-12-08", "rec_type": "daily"}`)
		next := seriesNext(t, cn, task.ID, done)
		for _, body := range c.next {
			seriesWrite(t, cn, next.ID, body)
		}
		if c.next == nil {
			if err := cn.DeleteTasks(access.AsUser("alice"), []string{next.ID}, "Delete"); err != nil {
				t.Fatal(err)
			}
		}
		seriesWrite(t, cn, task.ID, c.reopen)
		seriesWrite(t, cn, task.ID, c.again)
		if got := repeatOnceNexts(cn, task.ID); got != c.want {
			t.Errorf("%s: %d next occurrences, want %d", c.name, got, c.want)
		}
		if seriesNext(t, cn, like.ID, done) == nil {
			t.Errorf("%s: a series alike has no next occurrence", c.name)
		}
	}
}

// The next occurrence made before, closed, counts by the open one that
// follows it, from an archive or a space the user sees too; where none does,
// or it isn't certain (a space the user doesn't see, two owners' tasks of
// the id, a task file that can't be read, which the log says) one is made: a
// series never ends unseen.
func TestWhereANextOccurrenceClosedBeforeCounts(t *testing.T) {
	main, garden := taskmodel.SharedOwner(), taskmodel.SpaceOwner("garden")
	hidden := taskmodel.SpaceOwner("hidden")
	next := func(change func(*access.Task)) *access.Task {
		x := &access.Task{ID: strings.Replace(sameIDWritten, "e5", "f2", 1), Title: "Water", CreatedAt: "2025-01-02T00:00:00", ClosedAt: "2025-01-05T10:00:00",
			SpawnedFrom: sameIDWritten, History: []HistoryEntry{{At: "2025-01-02T00:00", Event: "skipped"}, {At: "2025-01-02T00:00", Event: "repeat"}}}
		change(x)
		return x
	}
	asIs := func(*access.Task) {}
	for _, c := range []struct {
		name   string
		owner  access.Owner
		list   string
		change func(*access.Task)
		more   func(cn *Tasks)
		made   bool
		logs   bool
	}{
		{"archived", main, "board", asIs, nil, false, false},
		{"archived in another list", main, "later", asIs, nil, false, false},
		{"archived in another space", garden, "beds", asIs, nil, false, false},
		{"closed undone", main, "board", func(x *access.Task) { x.WontDo = true }, nil, false, false},
		{"the last one", main, "board", func(x *access.Task) { x.ID = strings.Replace(x.ID, "f2", "f4", 1) }, nil, true, false},
		{"another's next", main, "board", func(x *access.Task) { x.SpawnedFrom = x.ID }, nil, true, false},
		{"in a space she doesn't see", hidden, "", asIs, nil, true, false},
		{"another owner has the id", main, "board", asIs, func(cn *Tasks) {
			storeTasksByHand(t, cn, cn.TaskFiles.PathIn(garden, "beds", "closed-2020-01.json"), &access.Task{ID: sameIDWritten, Title: "Else", ClosedAt: "2020-01-05T10:00:00"})
		}, true, false},
		{"a file can't be read", main, "board", asIs, func(cn *Tasks) {
			accesstest.PutFile(t, cn.Access, accesstest.Rel(cn.Access, cn.TaskFiles.PathIn(main, "board", "closed-2025-01.json")), []byte("{not tasks"))
		}, true, true},
	} {
		cn := sameIDWiki(t, nil)
		accesstest.WriteSpace(t, cn.Access, "hidden", "members = bob:writes\n")
		path := cn.TaskFiles.PathIn(c.owner, c.list, "closed-2025-01.json")
		storeTasksByHand(t, cn, path, next(c.change))
		storeTasksByHand(t, cn, cn.TaskFiles.PathIn(main, "board", "tasks.json"), &access.Task{ID: sameIDWritten, Title: "Water", List: "board",
			DueDate: "2025-01-01", CreatedAt: "2025-01-01T00:00:00", Recurrence: &taskmodel.Recurrence{Type: "daily", Interval: 1}},
			&access.Task{ID: strings.Replace(sameIDWritten, "e5", "f3", 1), Title: "Water", List: "board", CreatedAt: "2025-01-05T10:00:00",
				SpawnedFrom: strings.Replace(sameIDWritten, "e5", "f2", 1)})
		if c.more != nil {
			c.more(cn)
		}
		said := plaintest.StderrOf(t, func() {
			if err := sameIDUpdate(cn, "completed", true); err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
		})
		made := false
		for _, o := range seriesOpen(cn) {
			made = made || o.SpawnedFrom == sameIDWritten
		}
		if made != c.made {
			t.Errorf("%s: a next occurrence made: %v, want %v", c.name, made, c.made)
		}
		if logs := strings.Contains(said, "whether its next occurrence was made before can't be told"); logs != c.logs {
			t.Errorf("%s: the log says %q", c.name, said)
		}
		if !c.logs {
			continue
		}
		// Several done at once: each has a next one, and one line names them all.
		var ids []string
		for range 2 {
			ids = append(ids, seriesTask(t, cn, `{"title": "Rake", "list": "board", "due_date": "2026-12-08", "rec_type": "daily"}`).ID)
		}
		said = plaintest.StderrOf(t, func() {
			if _, err := cn.CompleteTasks(access.AsUser("alice"), ids, tasklogic.StatusDone, nil, nil); err != nil {
				t.Fatal(err)
			}
		})
		if strings.Count(said, "can't be told") != 1 || !strings.Contains(said, ids[0]) || !strings.Contains(said, ids[1]) {
			t.Errorf("%s: two done at once log %q, want one line that names both", c.name, said)
		}
		for _, id := range ids {
			if n := repeatOnceNexts(cn, id); n != 1 {
				t.Errorf("%s: %d next occurrences of one done with others, want 1", c.name, n)
			}
		}
	}
}
