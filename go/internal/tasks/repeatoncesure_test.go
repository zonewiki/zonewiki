package tasks

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/store/storetest"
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

// In a chain the task closed again asks for its own next occurrence, not
// for the series' last: the second reopened makes none while the third is
// closed, and one once that is closed as won't do.
func TestAChainsReopenedOccurrenceMakesNoSecondNext(t *testing.T) { repeatOnceChain(t) }

func TestSQLiteAChainsReopenedOccurrenceMakesNoSecondNext(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAChainsReopenedOccurrenceMakesNoSecondNext")
	repeatOnceChain(t)
}

func repeatOnceChain(t *testing.T) {
	for _, c := range []struct {
		third string
		want  int
	}{{`{"completed": true}`, 1}, {`{"skip": true}`, 1}, {`{"wont_do": true}`, 2}} {
		cn := taskMoveWiki(t)
		const done = `{"completed": true}`
		first := seriesTask(t, cn, `{"title": "Water", "list": "board", "due_date": "2026-12-08", "rec_type": "daily"}`)
		second := seriesNext(t, cn, first.ID, done)
		third := seriesNext(t, cn, second.ID, done)
		seriesWrite(t, cn, third.ID, c.third)
		seriesWrite(t, cn, second.ID, `{"completed": false}`)
		seriesWrite(t, cn, second.ID, done)
		if got := repeatOnceNexts(cn, second.ID); got != c.want {
			t.Errorf("the third %s: %d follow the second, want %d", c.third, got, c.want)
		}
		if got := repeatOnceNexts(cn, first.ID); got != 1 {
			t.Errorf("the third %s: %d follow the first, want 1", c.third, got)
		}
	}
}

// How a next occurrence was closed undone only its file says: where that
// can't be opened, though its records are known, one is made and the log
// says why; read again, the skip counts.
func TestOnSQLiteASkippedNextWhoseFileCantBeOpenedDoesNotCount(t *testing.T) {
	fault, _ := storetest.OnSQLite(t, writersSQLiteOpen, "")
	for _, c := range []struct {
		shut bool
		want int
	}{{true, 1}, {false, 0}} {
		cn := sameIDWiki(t, nil)
		repeatOnceSeries(t, cn, "")
		storeTasksByHand(t, cn, cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "board", "closed-2025-01.json"), &access.Task{ID: strings.Replace(sameIDWritten, "e5", "f2", 1),
			Title: "Next", List: "board", CreatedAt: "2025-01-02T00:00:00", ClosedAt: "2025-01-05T10:00:00", WontDo: true, SpawnedFrom: sameIDWritten,
			History: []HistoryEntry{{At: "2025-01-05T10:00", Event: "skipped"}}})
		if _, _, whole := cn.TaskRecords(); !whole {
			t.Fatal("not every task file is read")
		}
		if c.shut {
			cn.TaskFiles.ForgetParsed()
			*fault = func(op, arg string) error {
				if op == "Files.Open" && strings.HasSuffix(arg, "/closed-2025-01.json") {
					return storetest.ErrFault
				}
				return nil
			}
		}
		made := 0
		said := plaintest.StderrOf(t, func() { made = repeatOnceMade(t, cn, "completed") })
		*fault = nil
		if logs := strings.Contains(said, "can't be told"); made != c.want || logs != c.shut {
			t.Errorf("shut %v: %d next occurrences made, want %d; the log says %q", c.shut, made, c.want, said)
		}
	}
}
