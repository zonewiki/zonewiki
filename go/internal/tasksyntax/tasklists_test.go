package tasksyntax

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// My tasks' rule, case by case: the cases the browser's rule runs through
// too (TasksCore.inMine, tests/test_tasks_core.py).
func TestInMineCases(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../testdata/mine_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name string
		Task struct {
			List, Assignee string
			Private        bool
		}
		Out, Unassigned, Gone, Want bool
	}
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("the cases: %v", err)
	}
	// anna asks.
	for _, c := range cases {
		task := &taskmodel.Task{List: c.Task.List, Assignee: c.Task.Assignee}
		if c.Task.Private {
			task.Owner = taskmodel.UserOwner("anna")
		}
		if got := InMine(task, c.Out, c.Unassigned, func(*taskmodel.Task) bool { return c.Gone }, asker.User("anna")); got != c.Want {
			t.Errorf("%s: %v, want %v", c.Name, got, c.Want)
		}
	}
}

// The manual order over several spaces, case by case: the cases the
// browser's rule runs through too (TasksCore.openOrder,
// tests/test_tasks_core.py). anna asks.
func TestOpenOrderCases(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../testdata/order_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name   string
		Spaces []string
		Tasks  []struct {
			ID        string
			SortOrder *float64 `json:"sort_order"`
			CreatedAt string   `json:"created_at"`
			Private   bool
			Space     string
			List      string // private/<space>/<name>: one of anna's private spaces'
		}
		Want []string
	}
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("the cases: %v", err)
	}
	for _, c := range cases {
		var tasks []*taskmodel.Task
		for _, x := range c.Tasks {
			task := &taskmodel.Task{ID: x.ID, SortOrder: x.SortOrder, CreatedAt: x.CreatedAt, Owner: taskmodel.SharedOwner()}
			parts := strings.Split(x.List, "/")
			switch {
			case x.Private && len(parts) == 3:
				task.Owner = taskmodel.PrivateSpaceOwner("anna", parts[1])
			case x.Private:
				task.Owner = taskmodel.UserOwner("anna")
			case x.Space != "" && x.Space != "main": // the main space's: the shared owner
				task.Owner = taskmodel.SpaceOwner(x.Space)
			}
			tasks = append(tasks, task)
		}
		slices.SortStableFunc(tasks, OpenOrder(c.Spaces))
		var got []string
		for _, task := range tasks {
			got = append(got, task.ID)
		}
		if !slices.Equal(got, c.Want) {
			t.Errorf("%s: %v, want %v", c.Name, got, c.Want)
		}
	}
}

// A view's scope lists a task of a list the viewer sees when the scope
// names that list (alone, or among others joined by "|"), and the Inbox
// holds the viewer's own tasks in no list; nothing else is in: another
// list's task, a list the viewer doesn't see, another user's or a shared
// task in no list, and My tasks' or Updates' scope, which name no list.
func TestInScopeListsInAndLeavesOut(t *testing.T) {
	t.Parallel()
	main, dev, anna := taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev"), taskmodel.UserOwner("anna")
	journal := taskmodel.PrivateSpaceOwner("anna", "journal")
	lists := map[string]ListInfo{
		"shop":                 {Ref: "shop", Name: "shop", Owner: main},
		"dev/todo":             {Ref: "dev/todo", Name: "todo", Owner: dev},
		"private/home":         {Ref: "private/home", Name: "home", Owner: anna},
		"private/journal/days": {Ref: "private/journal/days", Name: "days", Owner: journal},
	}
	shop := &taskmodel.Task{List: "shop", Owner: main}
	devTodo := &taskmodel.Task{List: "todo", Owner: dev}
	home := &taskmodel.Task{List: "home", Owner: anna}
	days := &taskmodel.Task{List: "days", Owner: journal}
	opsTodo := &taskmodel.Task{List: "todo", Owner: taskmodel.SpaceOwner("ops")} // a space anna isn't in
	annaLoose := &taskmodel.Task{Owner: anna}
	journalLoose := &taskmodel.Task{Owner: journal}
	boLoose := &taskmodel.Task{Owner: taskmodel.UserOwner("bo")}
	sharedLoose := &taskmodel.Task{Owner: main}
	for _, c := range []struct {
		name  string
		task  *taskmodel.Task
		scope string
		want  bool
	}{
		{"every task", opsTodo, "", true},
		{"its list", shop, "shop", true},
		{"its list by main/", shop, "main/shop", true},
		{"a space's list", devTodo, "dev/todo", true},
		{"one of several", devTodo, "shop|dev/todo", true},
		{"one's own list", home, "private/home", true},
		{"a private space's list", days, "private/journal/days", true},
		{"another list", shop, "dev/todo", false},
		{"a plain name is the main space's", devTodo, "todo", false},
		{"a list not seen", opsTodo, "ops/todo", false},
		{"a list not seen among others", opsTodo, "shop|ops/todo", false},
		{"Inbox: one's own", annaLoose, "inbox", true},
		{"Inbox by none", annaLoose, "none", true},
		{"Inbox: one's private space's", journalLoose, "inbox", true},
		{"Inbox: a listed task", home, "inbox", false},
		{"Inbox: another user's", boLoose, "inbox", false},
		{"Inbox: a shared task in no list", sharedLoose, "inbox", false},
		{"My tasks' scope names no list", shop, MineScope, false},
		{"Updates' scope names no list", shop, UpdatesScope, false},
	} {
		if got := InScope(c.task, c.scope, lists, anna); got != c.want {
			t.Errorf("%s: InScope(%q, %q) = %v, want %v", c.name, c.task.Owner, c.scope, got, c.want)
		}
	}
	// A list called inbox from before the name was kept is that list, not
	// the Inbox.
	old := map[string]ListInfo{"inbox": {Ref: "inbox", Name: "inbox", Owner: main}}
	if !InScope(&taskmodel.Task{List: "inbox", Owner: main}, "inbox", old, anna) || InScope(annaLoose, "inbox", old, anna) {
		t.Error("a list called inbox is a list")
	}
}

// A source's scope by its list=: mine My tasks, all and none every task,
// inbox and none (the Inbox) and any other name as cleaned; a kept name
// the user sees a list of (one made before the name was kept) is that list;
// mine is All tasks to who has no My tasks.
func TestSourceScope(t *testing.T) {
	t.Parallel()
	none := map[string]ListInfo{"shop": {Ref: "shop", Name: "shop", Owner: taskmodel.SharedOwner()}}
	for in, want := range map[string]string{"mine": MineScope, " Mine ": MineScope, "#mine": MineScope, "all": "", "ALL": "", "": "",
		"inbox": "inbox", "none": "none", "Shop": "shop", "mines": "mines", "main/mine": "main/mine"} {
		if got := SourceScope(in, none, true); got != want {
			t.Errorf("SourceScope(%q) = %q, want %q", in, got, want)
		}
	}
	// Who has no My tasks (a viewer) gets All tasks for list=mine.
	for in, want := range map[string]string{"mine": "", " Mine ": "", "all": "", "Shop": "shop", "inbox": "inbox"} {
		if got := SourceScope(in, none, false); got != want {
			t.Errorf("SourceScope(%q) without My tasks = %q, want %q", in, got, want)
		}
	}
	old := map[string]ListInfo{"mine": {Ref: "mine", Name: "mine", Owner: taskmodel.SharedOwner()}, "all": {Ref: "all", Name: "all", Owner: taskmodel.SharedOwner()}}
	for _, in := range []string{"mine", "all"} {
		if got := SourceScope(in, old, false); got != in {
			t.Errorf("SourceScope(%q) with a list of that name = %q, want the list", in, got)
		}
	}
	if IsMine("mine", old) || IsAll("all", old) || !IsMine("mine", nil) || !IsAll("all", nil) || IsMine("all", nil) || IsAll("mine", nil) {
		t.Error("IsMine, IsAll")
	}
}

// My tasks' order, and what a move in it saves, case by case: the cases the
// browser's rule runs through too (TasksCore.mineOrder, withoutUnplaced;
// tests/test_tasks_core.py). anna asks; every task is in her My tasks.
func TestMineOrderCases(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../testdata/mineorder_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name  string
		Saved []string // null: nothing is ranked
		Tasks []struct {
			ID, Assignee string
			Private      bool
			CreatedAt    string   `json:"created_at"`
			SortOrder    *float64 `json:"sort_order"`
		}
		Want, Shown, Saves []string
		Moved              string
	}
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("the cases: %v", err)
	}
	for _, c := range cases {
		var open []*taskmodel.Task
		for _, x := range c.Tasks {
			task := &taskmodel.Task{ID: x.ID, Assignee: x.Assignee, CreatedAt: x.CreatedAt, SortOrder: x.SortOrder, Owner: taskmodel.SharedOwner()}
			if x.Private {
				task.Owner = taskmodel.UserOwner("anna")
			}
			open = append(open, task)
		}
		reg := &taskfiles.Registry{Order: c.Saved, OrderSet: c.Saved != nil}
		noOnes := func(t *taskmodel.Task) bool { return !t.Private() && t.Assignee != "anna" }
		order, unplaced := MineOrderOf(reg, open, func(*taskmodel.Task) bool { return true }, noOnes, nil)
		if got := slices.Concat(order, unplaced); !slices.Equal(got, c.Want) {
			t.Errorf("%s: %q, want %q", c.Name, got, c.Want)
		}
		if c.Moved == "" {
			continue
		}
		move := TaskMove{ID: c.Moved}
		if i := slices.Index(c.Shown, c.Moved); i > 0 {
			move.After = c.Shown[i-1]
		}
		if got := MineOrderMoved(MineOrderToSave(reg, order, nil), unplaced, []TaskMove{move}); !slices.Equal(got, c.Saves) {
			t.Errorf("%s: saves %q, want %q", c.Name, got, c.Saves)
		}
	}
}

// The order to save: what is shown, a new task on top, and each id of the
// saved order that isn't shown at its place there, but for one known to be
// closed; one shown is open, whatever a closed copy says.
func TestMineOrderToSave(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, saved, shown, closed, want string }{
		{"nothing saved", "", "a b", "", "a b"},
		{"all shown", "a b", "a b", "", "a b"},
		{"a new one", "a b", "n a b", "", "n a b"},
		{"some not shown", "x a y b z", "n a b", "", "n x a y b z"},
		{"none shown", "x y", "", "", "x y"},
		{"a closed one", "x a y b", "a b", "y", "x a b"},
		{"closed and shown", "x a b", "a b", "a", "x a b"},
	} {
		closed := map[string]bool{}
		for _, id := range strings.Fields(c.closed) {
			closed[id] = true
		}
		reg := &taskfiles.Registry{Order: strings.Fields(c.saved), OrderSet: c.saved != ""}
		if got := strings.Join(MineOrderToSave(reg, strings.Fields(c.shown), closed), " "); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// The moves of one shown a and b: another id is neither moved nor a place
// to move to.
func TestMovesAmong(t *testing.T) {
	t.Parallel()
	got := MovesAmong([]string{"a", "b"}, []TaskMove{
		{ID: "x", After: "a"}, {ID: "a", After: "b", Before: "x"}, {ID: "b", After: "x", Before: "a"}, {ID: "b", After: "x"},
	})
	if want := []TaskMove{{ID: "a", After: "b"}, {ID: "b", Before: "a"}, {ID: "b"}}; !slices.Equal(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
}

// Moves one after the other: after an id, else before one, else first;
// an id not in the order isn't moved, and an After or Before not in it
// puts the id first.
func TestMoveIDs(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		moves []TaskMove
		want  string
	}{
		{"none", nil, "a b c d"},
		{"after", []TaskMove{{ID: "a", After: "c"}}, "b c a d"},
		{"before", []TaskMove{{ID: "d", Before: "b"}}, "a d b c"},
		{"after wins over before", []TaskMove{{ID: "a", After: "d", Before: "b"}}, "b c d a"},
		{"neither: first", []TaskMove{{ID: "c"}}, "c a b d"},
		{"an unknown after: before", []TaskMove{{ID: "a", After: "x", Before: "d"}}, "b c a d"},
		{"unknown both: first", []TaskMove{{ID: "d", After: "x", Before: "y"}}, "d a b c"},
		{"an id not there", []TaskMove{{ID: "x", After: "a"}}, "a b c d"},
		{"in turn", []TaskMove{{ID: "a", After: "d"}, {ID: "b", After: "a"}}, "c d a b"},
		{"after itself: first", []TaskMove{{ID: "b", After: "b"}}, "b a c d"},
	} {
		got := strings.Join(MoveIDs(strings.Fields("a b c d"), c.moves), " ")
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A space named empty or everyone, in any case, is none; any other name is
// one.
func TestNoSpaceName(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{"": true, "  ": true, "everyone": true, " Everyone ": true, "EVERYONE": true,
		"dev": false, "everyones": false, "main": false, "every one": false} {
		if got := NoSpaceName(name); got != want {
			t.Errorf("NoSpaceName(%q) = %v, want %v", name, got, want)
		}
	}
}

// Why a member who is no owner can't change the list: its space's owners
// for a list with none, else its owners by name, each with "'s and".
func TestNotOwnerMsg(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		owners []string
		want   string
	}{
		{nil, "#board is changed by the owners of its space: its tasks are yours to change, the list itself (its name, its settings, deleting it) is not."},
		{[]string{"anna"}, "#board is anna's list: its tasks are yours to change, the list itself (its name, its settings, deleting it) is theirs and its space's owners'."},
		{[]string{"anna", "bo", "cy"}, "#board is anna's and bo's and cy's list: its tasks are yours to change, the list itself (its name, its settings, deleting it) is theirs and its space's owners'."},
	} {
		if got := NotOwnerMsg(ListInfo{Name: "board", Owners: c.owners}).String(); got != c.want {
			t.Errorf("%q: %q", c.owners, got)
		}
	}
}

// A task's link as a task: its id, title, list and owner, nothing else.
func TestTaskLinkObj(t *testing.T) {
	t.Parallel()
	got := TaskLinkObj(TaskLink{ID: "t1", Title: "Buy milk", List: "shop", Owner: taskmodel.SpaceOwner("dev"), Section: "S", Anchor: "s", Comments: 3})
	if want := (taskmodel.Task{ID: "t1", Title: "Buy milk", List: "shop", Owner: taskmodel.SpaceOwner("dev")}); !reflect.DeepEqual(*got, want) {
		t.Errorf("%+v, want %+v", *got, want)
	}
	if TaskListRef(got, map[string]ListInfo{"dev/shop": {Owner: taskmodel.SpaceOwner("dev")}}) != "dev/shop" {
		t.Error("the link's task is not in its list")
	}
}

// A list's name as it is kept (cleaned, composed), or why it can't be
// one: none, too long, a character that would break an address or an
// embed, the Inbox's names, or My tasks' and All tasks' (mine, all).
func TestCheckListName(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"Shop": "shop", " #Big  Plans ": "big-plans", "cafe\u0301": "café", strings.Repeat("a", 60): strings.Repeat("a", 60), "inboxes": "inboxes", "mine2": "mine2", "all-hands": "all-hands"} {
		if got, err := CheckListName(in); err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, err, want)
		}
	}
	for in, want := range map[string]string{
		"": "needs a name", " # ": "needs a name", strings.Repeat("a", 61): "at most 60",
		"a/b": "can't contain", "a|b": "can't contain", "a,b": "can't contain", "a=b": "can't contain", "a]]": "can't contain",
		"a`b": "can't contain", "Inbox": "can't be called inbox", "none": "can't be called none",
		"Mine": "can't be called mine: that names My tasks", " #all ": "can't be called all: that names All tasks",
		"\U0001F512 shop": "can't contain a lock sign", "Shop\U0001F510\uFE0F": "can't contain a lock sign",
		"git~1": "keeps its own files", "Zone~2": "keeps its own files",
	} {
		if got, err := CheckListName(in); err == nil || !strings.Contains(err.Error(), want) || got != "" {
			t.Errorf("%q: %q %v, want refused: %s", in, got, err, want)
		}
	}
}

// Where a new list of owner is made, as CreateListOp takes it: a user's
// own private, a private space's private with its name, a made space's by
// its name, the main space's neither.
func TestNewListPlace(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		owner   taskmodel.Owner
		private bool
		group   string
	}{
		{taskmodel.UserOwner("anna"), true, ""},
		{taskmodel.PrivateSpaceOwner("anna", "shed"), true, "shed"},
		{taskmodel.SpaceOwner("dev"), false, "dev"},
		{taskmodel.SharedOwner(), false, ""},
	} {
		if private, group := NewListPlace(c.owner); private != c.private || group != c.group {
			t.Errorf("%q: %v %q, want %v %q", c.owner, private, group, c.private, c.group)
		}
	}
}

// A text cut to its first n characters, not bytes, with the tail only
// when it was longer.
func TestCutRunes(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		in   string
		n    int
		want string
	}{{"café au lait", 4, "café…"}, {"café", 4, "café"}, {"", 3, ""}, {"äöü", 2, "äö…"}} {
		if got := CutRunes(c.in, c.n, "…"); got != c.want {
			t.Errorf("%q to %d: %q, want %q", c.in, c.n, got, c.want)
		}
	}
}

// The general list GeneralIn makes gets its set of tabs stored, as any
// new list (CreateListOp): the default, Open alone; one already there is
// left as it is.
func TestGeneralInStoresItsTabs(t *testing.T) {
	t.Parallel()
	reg := &taskfiles.Registry{}
	name, made := GeneralIn(reg)
	if !made || name != GeneralListName || len(reg.Lists) != 1 {
		t.Fatalf("GeneralIn: %q %v %+v", name, made, reg.Lists)
	}
	if got, want := string(reg.Lists[0].Extra["tabs"]), string(EncodeTabs(DefaultTabs(), 6)); got != want {
		t.Errorf("tabs stored %q, want %q", got, want)
	}
	if _, made := GeneralIn(reg); made || len(reg.Lists) != 1 {
		t.Errorf("a second GeneralIn made one: %+v", reg.Lists)
	}
}
