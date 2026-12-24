package tasks

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
)

// Of two owners' tasks with one id, an undo puts back the one the changes
// changed, whichever is read first, and keeps the other as it is.
func TestAnUndoOfOneOfTwoTasksWithOneIDKeepsTheOther(t *testing.T) {
	const id = "0a1b2c3d-0000-4000-8000-0000000000e2"
	alice := access.AsUser("alice")
	owners := []access.Owner{taskmodel.SharedOwner(), taskmodel.UserOwner("alice")}
	for i, changed := range owners {
		t.Run([]string{"shared", "own"}[i], func(t *testing.T) {
			cn := taskMoveWiki(t)
			var left *access.Task
			for _, o := range owners {
				x, path := &access.Task{ID: id, Title: "of " + o.String(), Owner: o, CreatedAt: "2026-01-01T00:00:00Z"}, cn.TaskFiles.OpenPath(o)
				if o.Shared() { // always on a list
					x.List, path = "board", cn.TaskFiles.PathIn(o, "board", "tasks.json")
				}
				storeTasksByHand(t, cn, path, x)
				if o == changed {
					left = x
				}
			}
			to := left.Clone()
			to.Title = "Before"
			cn.TaskFiles.Lock()
			tw, err := cn.TaskUndoLocked(alice, []*tasklogic.TaskUndo{{ID: id, To: to, Left: left}})
			cn.TaskFiles.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			titles := map[access.Owner]string{}
			for _, x := range tw.Active {
				titles[x.Owner] += x.Title
			}
			if other := owners[1-i]; len(tw.Back) != 1 || titles[changed] != "Before" || titles[other] != "of "+other.String() {
				t.Errorf("undone %q: %v", tw.Back, titles)
			}
		})
	}
}
