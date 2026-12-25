package tasks

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// The task files the undo tests of tasks without an id write: the list
// board's in the main space.
var (
	undoUnnamedOpen    = layouttest.TasksFile(layouttest.Main, "board")
	undoUnnamedClosed  = layouttest.ClosedFile(layouttest.Main, layouttest.Latest, "board")
	undoUnnamedArchive = layouttest.ClosedFile(layouttest.Main, "2026-01", "board")
	undoUnnamedLater   = layouttest.TasksFile(layouttest.Main, "later")
)

// Tasks as a hand writes them: a, b and d without an id, n with one (n2:
// as a change left it), c without one and closed.
const (
	undoUnnamedA  = `{"title":"A","list":"board","created_at":"2026-01-01T00:00:00Z"}`
	undoUnnamedB  = `{"title":"B","list":"board","created_at":"2026-01-02T00:00:00Z"}`
	undoUnnamedD  = `{"title":"D","list":"board","created_at":"2026-01-04T00:00:00Z"}`
	undoUnnamedC  = `{"title":"C","list":"board","created_at":"2026-01-01T00:00:00Z","closed_at":"2026-01-05T00:00:00Z"}`
	undoUnnamedN  = `{"id":"0a1b2c3d-0000-4000-8000-0000000000a1","title":"N","list":"board","created_at":"2026-01-03T00:00:00Z"}`
	undoUnnamedN2 = `{"id":"0a1b2c3d-0000-4000-8000-0000000000a1","title":"N changed","list":"board","created_at":"2026-01-03T00:00:00Z"}`
)

// undoUnnamedList: a task file's text, of tasks.
func undoUnnamedList(tasks ...string) string {
	return "[" + strings.Join(tasks, ",") + "]\n"
}

// undoUnnamedWiki: taskMoveWiki with a history, its task files before,
// then changed to after in one version ("": the file removed), which is
// returned with its files.
func undoUnnamedWiki(t *testing.T, before, after map[string]string) (*Tasks, storage.VersionAt, []history.FileChange) {
	t.Helper()
	tk := taskMoveWiki(t)
	storetest.GitOn(t, tk.Store)
	accesstest.Land(t, tk.Access, "", "By hand", before)
	texts := map[string]*string{}
	for rel, text := range after {
		texts[rel] = &text
		if text == "" {
			texts[rel] = nil
		}
	}
	accesstest.Land(t, tk.Access, "alice", "Change tasks", texts)
	v := storage.VersionAt{ID: storage.Version(accesstest.Head(t, tk.Access))}
	if slices.Contains(tk.HistoryKeys(), place.MainSpaceName) {
		v.Store = place.MainSpaceName
	}
	c, err := accesstest.MainHistory(t, tk.Access).Change(context.Background(), v.ID)
	if err != nil {
		t.Fatal(err)
	}
	return tk, v, store.FilesOf(c)
}

// undoUnnamedUndo: the version v undone by alice, its tasks alone, as an
// undo does it: planned, then written under the task files' lock.
func undoUnnamedUndo(tk *Tasks, v storage.VersionAt, files []history.FileChange) error {
	alice := access.AsUser("alice")
	plan, err := tk.TaskUndoPlan([]storage.VersionAt{v}, map[storage.VersionAt][]history.FileChange{v: files})
	if err != nil {
		return err
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	tw, err := tk.TaskUndoLocked(alice, plan)
	if err != nil {
		return err
	}
	return tk.TaskFiles.WriteBothLocked(alice, tw.Active, tw.Closed, "Undo")
}

// undoUnnamedTexts: what the store holds of the task files the tests
// write ("": not there).
func undoUnnamedTexts(tk *Tasks) map[string]string {
	texts := map[string]string{}
	for _, rel := range []string{undoUnnamedOpen, undoUnnamedClosed, undoUnnamedArchive, undoUnnamedLater} {
		texts[rel], _ = accesstest.Read(tk.Access, rel)
	}
	return texts
}

// A change that did something to tasks without an id isn't undone, since
// nothing tells which of them is which: refused in words that name the
// change and no task or list, every task file as it was. (Before: they
// were taken for one task of the id "", so with A and B there and A
// removed, the undo put A in B's place.)
func TestAnUndoIsRefusedWhereUnnamedTasksDiffer(t *testing.T) {
	list := undoUnnamedList
	rows := map[string]struct{ before, after map[string]string }{
		"one removed": {
			map[string]string{undoUnnamedOpen: list(undoUnnamedA, undoUnnamedB, undoUnnamedN)},
			map[string]string{undoUnnamedOpen: list(undoUnnamedB, undoUnnamedN2)}},
		"one edited": {
			map[string]string{undoUnnamedOpen: list(undoUnnamedA, undoUnnamedB, undoUnnamedN)},
			map[string]string{undoUnnamedOpen: list(undoUnnamedD, undoUnnamedB, undoUnnamedN2)}},
		"the second edited": {
			map[string]string{undoUnnamedOpen: list(undoUnnamedA, undoUnnamedB, undoUnnamedN)},
			map[string]string{undoUnnamedOpen: list(undoUnnamedA, undoUnnamedD, undoUnnamedN2)}},
		"one added": {
			map[string]string{undoUnnamedOpen: list(undoUnnamedA, undoUnnamedN)},
			map[string]string{undoUnnamedOpen: list(undoUnnamedA, undoUnnamedB, undoUnnamedN2)}},
		"the first added": {
			map[string]string{undoUnnamedOpen: list(undoUnnamedN)},
			map[string]string{undoUnnamedOpen: list(undoUnnamedA, undoUnnamedN2)}},
		"one of two alike removed": {
			map[string]string{undoUnnamedOpen: list(undoUnnamedA, undoUnnamedA, undoUnnamedN)},
			map[string]string{undoUnnamedOpen: list(undoUnnamedA, undoUnnamedN2)}},
		"one of two alike made another": {
			map[string]string{undoUnnamedOpen: list(undoUnnamedA, undoUnnamedA, undoUnnamedB)},
			map[string]string{undoUnnamedOpen: list(undoUnnamedA, undoUnnamedB, undoUnnamedB)}},
		"the last removed with its file": {
			map[string]string{undoUnnamedOpen: list(undoUnnamedN), undoUnnamedClosed: list(undoUnnamedC)},
			map[string]string{undoUnnamedOpen: list(undoUnnamedN2), undoUnnamedClosed: ""}},
		"one given an id": {
			map[string]string{undoUnnamedOpen: list(strings.Replace(undoUnnamedN, `"id":"0a1b2c3d-0000-4000-8000-0000000000a1",`, "", 1))},
			map[string]string{undoUnnamedOpen: list(undoUnnamedN)}},
	}
	onEachStore(t, func(t *testing.T) {
		for name, row := range rows {
			t.Run(name, func(t *testing.T) {
				tk, v, files := undoUnnamedWiki(t, row.before, row.after)
				head, texts := accesstest.Head(t, tk.Access), undoUnnamedTexts(tk)
				err := undoUnnamedUndo(tk, v, files)
				want := "Change " + v.Short() + " changed tasks that have no id, so Zonewiki can't tell which is which: undoing it could put back the wrong one."
				if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedConflict || err.Error() != want {
					t.Errorf("the undo: %v; want it refused: %s", err, want)
				}
				if now := undoUnnamedTexts(tk); !maps.Equal(now, texts) || accesstest.Head(t, tk.Access) != head {
					t.Errorf("written though refused:\n%q\nbefore it:\n%q", now, texts)
				}
			})
		}
	})
}

// A task whose id a file of its owner's has twice, each copy another (a hand's
// doing, or a move that stopped), as a change that did something to them found
// or left them: not undone either, as the first copy read was put in the place
// of the one that is there. Alike before and after they stand in no one's way.
func TestAnUndoIsRefusedWhereADoubledTaskChanged(t *testing.T) {
	list := undoUnnamedList
	const id = "0a1b2c3d-0000-4000-8000-0000000000a2"
	named := func(text, title string) string {
		return strings.Replace(strings.Replace(text, "{", `{"id":"`+id+`",`, 1), `"title":"`, `"title":"`+title, 1)
	}
	old, late := named(undoUnnamedA, "Old "), named(undoUnnamedB, "Late ")
	moved := strings.Replace(late, `"list":"board"`, `"list":"later"`, 1)
	rows := map[string]struct {
		before, after map[string]string
		refused       bool
	}{
		"one dropped, the other edited": {
			map[string]string{undoUnnamedOpen: list(old, late, undoUnnamedN)},
			map[string]string{undoUnnamedOpen: list(named(undoUnnamedD, ""), undoUnnamedN2)}, true},
		"the first dropped": {
			map[string]string{undoUnnamedOpen: list(old, late, undoUnnamedN)},
			map[string]string{undoUnnamedOpen: list(late, undoUnnamedN2)}, true},
		"in two lists, the older dropped": {
			map[string]string{undoUnnamedOpen: list(old, undoUnnamedN), undoUnnamedLater: list(moved)},
			map[string]string{undoUnnamedOpen: list(undoUnnamedN2), undoUnnamedLater: list(moved) + "\n"}, true},
		"one added": {
			map[string]string{undoUnnamedOpen: list(late, undoUnnamedN)},
			map[string]string{undoUnnamedOpen: list(late, old, undoUnnamedN2)}, true},
		"two alike, one dropped": {
			map[string]string{undoUnnamedOpen: list(late, late, undoUnnamedN)},
			map[string]string{undoUnnamedOpen: list(late, undoUnnamedN2)}, false},
	}
	onEachStore(t, func(t *testing.T) {
		for name, row := range rows {
			t.Run(name, func(t *testing.T) {
				tk, v, files := undoUnnamedWiki(t, row.before, row.after)
				texts := undoUnnamedTexts(tk)
				err := undoUnnamedUndo(tk, v, files)
				if !row.refused {
					if now := undoUnnamedTexts(tk)[undoUnnamedOpen]; err != nil || !strings.Contains(now, "Late B") || strings.Contains(now, "N changed") {
						t.Errorf("the undo: %v; the file %s", err, now)
					}
					return
				}
				want := "Change " + v.Short() + " changed a task that was there twice, each copy another, so Zonewiki can't tell which is which: undoing it could put back the wrong one."
				if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedConflict || err.Error() != want {
					t.Errorf("the undo: %v; want it refused: %s", err, want)
				}
				if now := undoUnnamedTexts(tk); !maps.Equal(now, texts) {
					t.Errorf("written though refused:\n%q\nbefore it:\n%q", now, texts)
				}
			})
		}
		// Left as they were, in another order: no change of theirs to judge.
		tk, v, files := undoUnnamedWiki(t, map[string]string{undoUnnamedOpen: list(old, late, undoUnnamedN)},
			map[string]string{undoUnnamedOpen: list(late, old, undoUnnamedN2)})
		changed, err := tk.TasksOfCommit(v, files)
		if err != nil || len(changed) != 1 || changed[id] != nil {
			t.Errorf("the two in another order: %v, %v; want N's change alone", changed, err)
		}
	})
}

// Tasks without an id that a change left as they were don't stand in the
// way of its undo, wherever they are now: it puts back the task with an
// id and leaves them alone, each there as often as before. A text that
// can't be read is refused as such, never taken for one without tasks.
func TestAnUndoLeavesUnnamedTasksAlone(t *testing.T) {
	list := undoUnnamedList
	rows := map[string]struct{ before, after map[string]string }{
		"the same ones": {
			map[string]string{undoUnnamedOpen: list(undoUnnamedA, undoUnnamedB, undoUnnamedA, undoUnnamedN)},
			map[string]string{undoUnnamedOpen: list(undoUnnamedA, undoUnnamedB, undoUnnamedA, undoUnnamedN2)}},
		"in another order": {
			map[string]string{undoUnnamedOpen: list(undoUnnamedA, undoUnnamedB, undoUnnamedD, undoUnnamedN)},
			map[string]string{undoUnnamedOpen: list(undoUnnamedN2, undoUnnamedD, undoUnnamedA, undoUnnamedB)}},
		"filed into an archive": {
			map[string]string{undoUnnamedOpen: list(undoUnnamedA, undoUnnamedN), undoUnnamedClosed: list(undoUnnamedC)},
			map[string]string{undoUnnamedOpen: list(undoUnnamedA, undoUnnamedN2), undoUnnamedClosed: "", undoUnnamedArchive: list(undoUnnamedC)}},
	}
	onEachStore(t, func(t *testing.T) {
		for name, row := range rows {
			t.Run(name, func(t *testing.T) {
				tk, v, files := undoUnnamedWiki(t, row.before, row.after)
				if err := undoUnnamedUndo(tk, v, files); err != nil {
					t.Fatal(err)
				}
				was, now := "", ""
				for _, text := range row.before {
					was += text
				}
				for _, text := range undoUnnamedTexts(tk) {
					now += text
				}
				for _, title := range []string{"A", "B", "C", "D", "N", "N changed"} {
					titled := func(text string) int {
						return strings.Count(strings.ReplaceAll(text, `"title": "`, `"title":"`), `"title":"`+title+`"`)
					}
					if titled(now) != titled(was) {
						t.Errorf("%d of the task %s after the undo, want %d:\n%s", titled(now), title, titled(was), now)
					}
				}
			})
		}
		t.Run("no task file's text", func(t *testing.T) {
			tk, v, files := undoUnnamedWiki(t,
				map[string]string{undoUnnamedOpen: list(undoUnnamedN), undoUnnamedLater: "[{broken"},
				map[string]string{undoUnnamedOpen: list(undoUnnamedN2), undoUnnamedLater: "[]\n"})
			if err := undoUnnamedUndo(tk, v, files); err == nil || err.Error() != msgUndoTaskHistoryUnreadable.With(v.Short()).String() {
				t.Errorf("the undo: %v; want it refused, its tasks not read", err)
			}
		})
	})
}
