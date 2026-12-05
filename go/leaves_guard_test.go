package main

import (
	"go/ast"
	"go/types"
	"maps"
	"slices"
	"strings"
	"testing"
)

// A task that leaves its space through a door is said to the task store
// (Store.Leaves), so that the space it leaves keeps it under Moved out,
// written before its first task file: the store can't tell such a move
// from one that keeps nothing there (an undo's), so a door that moved a
// task and didn't say it would take it out of its space with nothing
// kept, and pass every test of the doors there are. So this guard lists
// every function of the wiki, the tools and the web that sets a task's
// owner (Task.Owner), and why each may: a new one fails it, and is either
// a move that says Leaves (and is added under it) or a task placed where
// no file has it yet.
func TestATaskSetToAnotherSpaceIsSaidToLeave(t *testing.T) {
	s, _ := readTypedSource(t)
	allowed := map[string]string{
		"applyList":       "a task moved to a list of another space: says Leaves",
		"moveListTasks":   "a list's tasks moved with it, or deleted into another space: says Leaves",
		"tasksOfCommit":   "an undo reads whose each task was; an undo of a move is refused (it changed Moved out)",
		"readMovedOut":    "what Moved out keeps, read",
		"PlaceSnapshot":   "a task restored or imported, placed where no file has it (its id is no task's)",
		"placeImported":   "an imported task, placed where no file has it (its id is no task's)",
		"RestoreMovedOut": "a task restored from Moved out, under a new id: a task made",
		"spawnRecurring":  "a series' next occurrence, made in the list of the one before",
		"taskRecord":      "a copy of a task for the search index, not written",
		"SaveArchiveDocs": "a copy of a task for the search index's file, not a task file",
	}
	model := s.wiki.Scope().Lookup("Task")
	if model == nil {
		t.Fatal("no type Task in the wiki: the guard would pass whatever the source says")
	}
	task, _ := model.Type().Underlying().(*types.Struct)
	var owner types.Object
	for i := range task.NumFields() {
		if task.Field(i).Name() == "Owner" {
			owner = task.Field(i)
		}
	}
	if owner == nil {
		t.Fatal("no field Owner in Task: the guard would pass whatever the source says")
	}
	found := map[string][]string{}
	for path, f := range s.files {
		if !strings.Contains(path, "internal/wiki/") && !strings.Contains(path, "internal/mcp/") && !strings.Contains(path, "internal/web/") {
			continue
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				as, ok := n.(*ast.AssignStmt)
				if !ok {
					return true
				}
				for _, l := range as.Lhs {
					if sel, ok := l.(*ast.SelectorExpr); ok && s.info.Selections[sel] != nil && s.info.Selections[sel].Obj() == owner {
						found[fn.Name.Name] = append(found[fn.Name.Name], s.fset.Position(as.Pos()).String())
					}
				}
				return true
			})
		}
	}
	if len(found) == 0 {
		t.Fatal("no function sets a task's owner: the guard would pass whatever the source says")
	}
	for _, name := range slices.Sorted(maps.Keys(found)) {
		if _, ok := allowed[name]; !ok {
			t.Errorf("%s sets a task's owner (%s): if it takes a task to another space, it says so to the store "+
				"(TaskFiles.Leaves, as applyList and moveListTasks do), so that the space keeps it under Moved out; "+
				"then, or where the task is in no file yet, add %s to this guard's list with the reason", name, strings.Join(found[name], ", "), name)
		}
	}
	for name := range allowed {
		if found[name] == nil {
			t.Errorf("%s sets no task's owner any more: take it out of this guard's list", name)
		}
	}
}
