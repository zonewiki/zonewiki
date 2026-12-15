package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// tasksForDoors: the names declared at package tasks' top that the doors
// (web, mcp, main, wikitest, and every other package not below tasks but
// the wiki and content) may name as tasks.X. They are the 5 names the wiki
// forwarded to them as wiki.X (contentnames.go's tasks part, gone since
// Wiki holds its Tasks as a named field): the types a door is handed or
// reads, and the error a door tells apart. Tasks' methods and fields
// aren't listed: a door reaches them on the wiki's own Tasks
// (wk.Tasks.X), as it reached them as wk.X before.
var tasksForDoors = []string{
	// Types a door is handed by the wiki's tasks, or reads.
	"APITask", "AssignedBefore", "Look", "Recurrence",
	// The error a door tells apart.
	"ErrNotYourComment",
}

// tasksNotForDoors: the rest of package tasks' exported top-level names,
// which only the wiki and content (and tasks' own code and tests, and the
// layers beside tasks as tasksForLayers says) may name.
var tasksNotForDoors = []string{
	// The constructor, its hooks and the type: a door that made a Tasks of
	// its own (tasks.New, or &tasks.Tasks{}) would have its own task mark
	// and caches beside the wiki's, and its writes wouldn't tell the wiki
	// (tasks.New doesn't refuse hooks left out). A door uses the wiki's,
	// wk.Tasks, without naming its type.
	"New", "Hooks", "Tasks",
	// How long the mark follows a commit of task files: set by tests.
	"TaskMarkDelay",
	// What a task holds and its history, as the layers beside read them.
	"Comment", "HistoryEntry", "TaskRecord", "TaskWrite",
	// Pure functions of a task's text, for search, news and the wiki.
	"LastActivity", "MentionedNames", "SharedText", "TaskSearchText", "UnlistedTaskFiles",
	// The wiki's messages about lists and assignees.
	"MsgListGeneralMoveNotOwner", "MsgListGeneralNotOwner", "MsgListPlaceTaken", "MsgListsChanged",
	"MsgTaskAssigneeNotInGroup", "MsgTaskAssigneeReads", "MsgTaskNoInbox",
}

// tasksForLayers: what search, news and spaces, which work on the same
// Content's tasks beside the wiki, may name of package tasks beside
// tasksForDoors, in their code and tests; each a name of tasksNotForDoors.
var tasksForLayers = map[string][]string{
	// The task records the index reads, and the texts it indexes.
	"internal/search": {"TaskRecord", "SharedText", "TaskSearchText"},
	// The writes a tell follows, and whom a task's text names.
	"internal/news": {"TaskWrite", "MentionedNames"},
	// The message a space's change of lists says.
	"internal/spaces": {"MsgListsChanged"},
}

// tasksForLayerTests: what the tests of search, news and spaces may name
// of package tasks besides: the hooks their test wikis hand content.New
// (as NewWiki does), the mark's delay they shorten, and the values of a
// task they check.
var tasksForLayerTests = []string{"Hooks", "TaskMarkDelay", "TaskWrite", "TaskRecord", "Comment", "HistoryEntry"}

// TestOnlyTheWikiMakesTasks: no package of go/ but the wiki
// (go/internal/wiki), content (go/internal/content, which makes the Tasks
// in content.New) and tasks itself (go/internal/tasks), tests included,
// names a name declared at package tasks' top that tasksForDoors doesn't
// list; search, news and spaces what tasksForLayers lists for them too,
// and their tests tasksForLayerTests'. The packages tasks imports, itself
// or through others (found from its imports, not a list), can't import it
// back, but their external tests could: there no test file may import
// tasks at all. Every other package is type-checked with its tests and a
// use is matched by the object it names, so a name of a door's own spelled
// the same doesn't count. What it doesn't see: a forwarder the wiki might
// declare again (var X = tasks.New), which the doors would name as
// wiki.X; TestEveryTasksNameIsOnAList holds the lists themselves.
func TestOnlyTheWikiMakesTasks(t *testing.T) {
	readTypedSource(t)
	shared := typedSource.im
	im := &internalImporter{t: t, pkgs: maps.Clone(shared.pkgs), std: shared.std,
		s: &source{fset: shared.s.fset, files: map[string]*ast.File{}, info: &types.Info{}}}
	tk := im.pkgs["zonewiki/internal/tasks"]
	if tk == nil {
		t.Fatal("package tasks wasn't read: the guard would pass whatever the source says")
	}
	lookup := func(names []string) map[types.Object]bool {
		objs := map[types.Object]bool{}
		for _, name := range names {
			objs[tk.Scope().Lookup(name)] = true
		}
		return objs
	}
	allowed, forLayerTests := lookup(tasksForDoors), lookup(tasksForLayerTests)
	below := map[string]bool{}
	var down func(p *types.Package)
	down = func(p *types.Package) {
		for _, q := range p.Imports() {
			if !below[q.Path()] {
				below[q.Path()] = true
				down(q)
			}
		}
	}
	down(tk)
	found, uses := map[string][]string{}, 0
	var checked []string
	for _, dir := range goFolders(t) {
		if dir == "internal/wiki" || dir == "internal/content" || dir == "internal/tasks" {
			continue
		}
		if below["zonewiki/"+dir] {
			tests, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
			if err != nil {
				t.Fatal(err)
			}
			for _, file := range tests {
				f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
				if err != nil {
					t.Fatalf("%s: %v: the guard can't tell whether it imports tasks", file, err)
				}
				for _, imp := range f.Imports {
					if imp.Path.Value == `"zonewiki/internal/tasks"` {
						t.Errorf("%s imports package tasks, which its package lies below: test it from tasks' tests, or from content's.", file)
					}
				}
			}
			checked = append(checked, dir)
			continue
		}
		forLayer := lookup(tasksForLayers[dir])
		info := checkLayerFolderWithTests(t, im, dir)
		checked, uses = append(checked, dir), uses+len(info.Uses)
		for id, obj := range info.Uses {
			if f, ok := obj.(*types.Func); ok {
				obj = f.Origin()
			}
			if obj.Pkg() != tk || obj.Parent() != tk.Scope() || !obj.Exported() || allowed[obj] || forLayer[obj] {
				continue
			}
			at := im.s.fset.Position(id.Pos())
			if tasksForLayers[dir] != nil && forLayerTests[obj] && strings.HasSuffix(at.Filename, "_test.go") {
				continue
			}
			found[obj.Name()] = append(found[obj.Name()], fmt.Sprintf("%s:%d", at.Filename, at.Line))
		}
	}
	for _, dir := range []string{".", "internal/web", "internal/mcp", "internal/wiki/wikitest", "internal/search", "internal/news", "internal/spaces", "internal/pages", "internal/shared", "internal/access"} {
		if !slices.Contains(checked, dir) {
			t.Fatalf("%s wasn't checked: the guard would pass whatever it says", dir)
		}
	}
	if uses == 0 {
		t.Fatal("no name was found used in the packages checked: the guard would pass whatever the source says")
	}
	for _, name := range slices.Sorted(maps.Keys(found)) {
		slices.Sort(found[name])
		t.Errorf("tasks.%s is named outside the wiki (%s): only content makes the Tasks and the wiki holds them, and a door names "+
			"of package tasks only what tasksForDoors lists (tasksdoors_guard_test.go). Use the wiki's (wk.Tasks), "+
			"or, if a door needs the name and it can't stand beside the wiki's tasks, put it on tasksForDoors with why.",
			name, strings.Join(found[name], ", "))
	}
}

// TestEveryTasksNameIsOnAList: each exported name at package tasks' top is
// on tasksForDoors or on tasksNotForDoors, on one only, each name of the
// two is still declared there, and tasksForLayers and tasksForLayerTests
// list only names of tasksNotForDoors. Without it a name exported later
// would be open to the doors, or a renamed one would drop out of the guard
// unseen.
func TestEveryTasksNameIsOnAList(t *testing.T) {
	readTypedSource(t)
	tk := typedSource.im.pkgs["zonewiki/internal/tasks"]
	if tk == nil {
		t.Fatal("package tasks wasn't read: the guard would pass whatever the source says")
	}
	listed := map[string]string{}
	lists := map[string][]string{"tasksForDoors": tasksForDoors, "tasksNotForDoors": tasksNotForDoors}
	for _, list := range slices.Sorted(maps.Keys(lists)) {
		for _, name := range lists[list] {
			if other, ok := listed[name]; ok {
				t.Errorf("%s is on %s and on %s: it is on one list once.", name, other, list)
			}
			if obj := tk.Scope().Lookup(name); obj == nil || !obj.Exported() {
				t.Errorf("%s lists %s, which package tasks doesn't declare (exported): take it out, or name what it is now.", list, name)
			}
			listed[name] = list
		}
	}
	extra := map[string][]string{"tasksForLayerTests": tasksForLayerTests}
	for dir, names := range tasksForLayers {
		extra["tasksForLayers["+dir+"]"] = names
	}
	for _, list := range slices.Sorted(maps.Keys(extra)) {
		for _, name := range extra[list] {
			if listed[name] != "tasksNotForDoors" {
				t.Errorf("%s lists %s, which isn't on tasksNotForDoors: list it there too, or take it out.", list, name)
			}
		}
	}
	for _, name := range tk.Scope().Names() {
		if _, ok := listed[name]; ast.IsExported(name) && !ok {
			t.Errorf("package tasks exports %s, which is on neither tasksForDoors nor tasksNotForDoors: put it on "+
				"tasksNotForDoors (only the wiki may name it), or, if a door needs it, on tasksForDoors with why.", name)
		}
	}
}
