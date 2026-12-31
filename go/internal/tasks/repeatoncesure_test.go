package tasks

import (
	"maps"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
)

// repeatOnceSeries: the repeating open task of sameIDWritten in the main
// space, with spawnedFrom.
func repeatOnceSeries(t *testing.T, cn *Tasks, spawnedFrom string) {
	t.Helper()
	storeTasksByHand(t, cn, cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "board", "tasks.json"), &access.Task{ID: sameIDWritten, Title: "Water", List: "board",
		DueDate: "2025-01-01", CreatedAt: "2025-01-01T00:00:00", SpawnedFrom: spawnedFrom, Recurrence: &taskmodel.Recurrence{Type: "daily", Interval: 1}})
}

// repeatOnceMade: alice writes key to the task of sameIDWritten; how many
// more open tasks follow it then.
func repeatOnceMade(t *testing.T, cn *Tasks, key string) int {
	t.Helper()
	follow := func() (n int) {
		for _, o := range seriesOpen(cn) {
			if o.SpawnedFrom == sameIDWritten && o.ID != sameIDWritten {
				n++
			}
		}
		return n
	}
	before := follow()
	if err := sameIDUpdate(cn, key, true); err != nil {
		t.Fatal(err)
	}
	return follow() - before
}

// A task whose file says by hand that it follows itself is not its own next
// occurrence.
func TestATaskThatFollowsItselfHasANextOccurrence(t *testing.T) {
	for _, key := range []string{"completed", "skip"} {
		cn := sameIDWiki(t, nil)
		repeatOnceSeries(t, cn, sameIDWritten)
		if made := repeatOnceMade(t, cn, key); made != 1 {
			t.Errorf("%s: %d next occurrences made, want 1", key, made)
		}
	}
}

// The open next occurrence in another space may be of another owner's task
// of the id: one is made then. It counts where no other owner has the id (it
// was moved there), and beside the task whoever has the id.
func TestAnOpenNextOccurrenceOfAnotherOwnersTaskOfTheIdDoesNotCount(t *testing.T) {
	main, garden := taskmodel.SharedOwner(), taskmodel.SpaceOwner("garden")
	for _, c := range []struct {
		name  string
		owner access.Owner
		list  string
		twin  bool
		want  int
	}{
		{"in the twin's space", garden, "beds", true, 1},
		{"moved, no twin", garden, "beds", false, 0},
		{"beside the task, a twin elsewhere", main, "later", true, 0},
	} {
		cn := sameIDWiki(t, nil)
		repeatOnceSeries(t, cn, "")
		storeTasksByHand(t, cn, cn.TaskFiles.PathIn(c.owner, c.list, "tasks.json"), &access.Task{ID: strings.Replace(sameIDWritten, "e5", "f2", 1),
			Title: "Next", List: c.list, CreatedAt: "2025-01-02T00:00:00", SpawnedFrom: sameIDWritten})
		if c.twin {
			storeTasksByHand(t, cn, cn.TaskFiles.PathIn(garden, "beds", "closed-2025-01.json"), &access.Task{ID: sameIDWritten, Title: "Else", ClosedAt: "2025-01-05T10:00:00"})
		}
		if made := repeatOnceMade(t, cn, "completed"); made != c.want {
			t.Errorf("%s: %d next occurrences made, want %d", c.name, made, c.want)
		}
	}
}

// In a chain the reopened occurrence, the first or a later one, makes no
// second next one while the last is open, and one once that has stopped the
// series: closed as won't do, or done with its repeat taken off.
func TestAReopenedOccurrenceOfAStoppedSeriesMakesANext(t *testing.T) { chainGoesOnSeries(t) }

func TestSQLiteAReopenedOccurrenceOfAStoppedSeriesMakesANext(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAReopenedOccurrenceOfAStoppedSeriesMakesANext")
	chainGoesOnSeries(t)
}

func chainGoesOnSeries(t *testing.T) {
	const done = `{"completed": true}`
	for _, c := range []struct {
		name  string
		third []string
		want  int
	}{
		{"open", nil, 1},
		{"done", []string{done}, 1},
		{"skipped", []string{`{"skip": true}`}, 1},
		{"won't do", []string{`{"wont_do": true}`}, 2},
		{"its repeat taken off, done", []string{`{"rec_type": ""}`, done}, 2},
	} {
		for reopened := range 2 {
			cn := taskMoveWiki(t)
			first := seriesTask(t, cn, `{"title": "Water", "list": "board", "due_date": "2026-12-08", "rec_type": "daily"}`)
			second := seriesNext(t, cn, first.ID, done)
			third := seriesNext(t, cn, second.ID, done)
			seriesWrite(t, cn, third.ID, `{"title": "Changed"}`) // so reopening leaves it
			for _, body := range c.third {
				seriesWrite(t, cn, third.ID, body)
			}
			id := []string{first.ID, second.ID}[reopened]
			seriesWrite(t, cn, id, `{"completed": false}`)
			seriesWrite(t, cn, id, done)
			if got := repeatOnceNexts(cn, id); got != c.want {
				t.Errorf("the third %s, occurrence %d reopened: %d follow it, want %d", c.name, reopened+1, got, c.want)
			}
		}
	}
}

// The chain from the next occurrence is followed through whatever the files
// say: any of several that follow one task may lead to the open one,
// and a link that is missing, hidden from the user or of an id two
// owners have ends the chain there, so one is made.
func TestTheChainOfASeriesIsFollowedToAnOpenOne(t *testing.T) {
	main, garden, hidden := taskmodel.SharedOwner(), taskmodel.SpaceOwner("garden"), taskmodel.SpaceOwner("hidden")
	id := func(n string) string { return strings.Replace(sameIDWritten, "e5", n, 1) }
	type link struct {
		id, after string // "e5" the task completed
		owner     access.Owner
		open      bool
	}
	for _, c := range []struct {
		name  string
		links []link
		want  int
	}{
		{"an open one at the end", []link{{"f1", "e5", main, false}, {"f2", "f1", main, false}, {"f3", "f2", main, true}}, 0},
		{"through another space", []link{{"f1", "e5", garden, false}, {"f2", "f1", main, false}, {"f3", "f2", garden, true}}, 0},
		{"all closed", []link{{"f1", "e5", main, false}, {"f2", "f1", main, false}}, 1},
		{"a branch is open", []link{{"f1", "e5", main, false}, {"f2", "e5", main, false}, {"f3", "f2", main, false}, {"f4", "f2", main, true}, {"f5", "f1", main, false}}, 0},
		{"every branch closed", []link{{"f1", "e5", main, false}, {"f2", "e5", main, false}, {"f3", "f2", main, false}}, 1},
		{"a missing link", []link{{"f1", "e5", main, false}, {"f3", "f2", main, true}}, 1},
		{"a hidden link", []link{{"f1", "e5", main, false}, {"f2", "f1", hidden, false}, {"f3", "f2", main, true}}, 1},
		{"a hidden end", []link{{"f1", "e5", main, false}, {"f2", "f1", hidden, true}}, 1},
		{"a link two owners have", []link{{"f1", "e5", main, false}, {"f1", "", garden, false}, {"f2", "f1", main, true}}, 1},
	} {
		cn := sameIDWiki(t, nil)
		accesstest.WriteSpace(t, cn.Access, "hidden", "members = bob:writes\n")
		files := map[string][]*access.Task{}
		for _, l := range c.links {
			x := &access.Task{ID: id(l.id), Title: "Water", CreatedAt: "2025-01-02T00:00:00"}
			if l.after != "" {
				x.SpawnedFrom = id(l.after)
			}
			list, name := map[access.Owner]string{main: "later", garden: "beds"}[l.owner], "tasks.json"
			if !l.open {
				x.ClosedAt, name = "2025-01-05T10:00:00", "closed-2025-01.json"
			}
			path := cn.TaskFiles.PathIn(l.owner, list, name)
			files[path] = append(files[path], x)
		}
		for path, tasks := range files {
			storeTasksByHand(t, cn, path, tasks...)
		}
		repeatOnceSeries(t, cn, "")
		if made := repeatOnceMade(t, cn, "completed"); made != c.want {
			t.Errorf("%s: %d next occurrences made, want %d", c.name, made, c.want)
		}
	}
}

// Tasks that follow each other in a circle, by hand, end the look.
func TestAChainThatLoopsEnds(t *testing.T) {
	cn := sameIDWiki(t, nil)
	f1, f2 := strings.Replace(sameIDWritten, "e5", "f1", 1), strings.Replace(sameIDWritten, "e5", "f2", 1)
	closed := func(id, after string) *access.Task {
		return &access.Task{ID: id, Title: "Water", CreatedAt: "2025-01-02T00:00:00", ClosedAt: "2025-01-05T10:00:00", SpawnedFrom: after}
	}
	storeTasksByHand(t, cn, cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "board", "closed-2025-01.json"), closed(f1, sameIDWritten), closed(f2, f1))
	repeatOnceSeries(t, cn, f2)
	if made := repeatOnceMade(t, cn, "completed"); made != 1 {
		t.Errorf("%d next occurrences made, want 1", made)
	}
}

// On SQLite too a closed file that can't be opened leaves the chain
// uncertain, though each link of it is read (another owner's task of an id
// may be in that file): one is made and the log says why. Where the file's
// records are known it isn't opened, and the chain counts.
func TestOnSQLiteAChainBesideAFileThatCantBeOpened(t *testing.T) {
	fault, _ := storetest.OnSQLite(t, writersSQLiteOpen, "")
	for _, known := range []bool{false, true} {
		cn := sameIDWiki(t, nil)
		f1, f2 := strings.Replace(sameIDWritten, "e5", "f1", 1), strings.Replace(sameIDWritten, "e5", "f2", 1)
		storeTasksByHand(t, cn, cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "board", "closed-2025-01.json"), &access.Task{ID: f1, Title: "Water", List: "board",
			CreatedAt: "2025-01-02T00:00:00", ClosedAt: "2025-01-05T10:00:00", WontDo: true, SpawnedFrom: sameIDWritten})
		storeTasksByHand(t, cn, cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "later", "tasks.json"), &access.Task{ID: f2, Title: "Water", List: "later",
			CreatedAt: "2025-01-05T10:00:00", SpawnedFrom: f1})
		storeTasksByHand(t, cn, cn.TaskFiles.PathIn(taskmodel.SpaceOwner("garden"), "beds", "closed-2024-01.json"), &access.Task{ID: strings.Replace(sameIDWritten, "e5", "f3", 1),
			Title: "Else", List: "beds", CreatedAt: "2024-01-02T00:00:00", ClosedAt: "2024-01-05T10:00:00"})
		repeatOnceSeries(t, cn, "")
		if known {
			if _, _, _, whole := cn.TaskRecords(); !whole {
				t.Fatal("not every task file is read")
			}
		}
		cn.TaskFiles.ForgetParsed()
		*fault = func(op, arg string) error {
			if op == "Files.Open" && strings.HasSuffix(arg, "/closed-2024-01.json") {
				return storetest.ErrFault
			}
			return nil
		}
		made := 0
		said := plaintest.StderrOf(t, func() { made = repeatOnceMade(t, cn, "completed") })
		*fault = nil
		want := map[bool]int{false: 1, true: 0}[known]
		if logs := strings.Contains(said, "can't be told"); made != want || logs == known {
			t.Errorf("its records known %v: %d next occurrences made, want %d; the log says %q", known, made, want, said)
		}
		if known {
			continue
		}
		// Several done at once open the files as often as one does.
		var ids []string
		for range 4 {
			ids = append(ids, seriesTask(t, cn, `{"title": "Rake", "list": "board", "due_date": "2026-12-08", "rec_type": "daily"}`).ID)
		}
		asked := func(ids []string) map[string]int {
			n := map[string]int{}
			*fault = func(op, arg string) error {
				if op == "Files.Open" || op == "Files.Entries" {
					n[op]++
				}
				if op == "Files.Open" && strings.HasSuffix(arg, "/closed-2024-01.json") {
					n["the file's"]++
					return storetest.ErrFault
				}
				return nil
			}
			defer func() { *fault = nil }()
			if _, err := cn.CompleteTasks(access.AsUser("alice"), ids, tasklogic.StatusDone, nil, nil); err != nil {
				t.Fatal(err)
			}
			return n
		}
		if one, three := asked(ids[:1]), asked(ids[1:]); one["the file's"] == 0 || !maps.Equal(one, three) {
			t.Errorf("three done at once read %v, one %v; want the same", three, one)
		}
	}
}
