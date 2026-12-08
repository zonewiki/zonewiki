// What of a task its list and page need to know: a task linking to a
// page, a task moved between lists, the order of open tasks.

package tasksyntax

import (
	"cmp"
	"slices"
	"strings"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// TaskLink is an open task that links to a page: to one of its sections,
// the first such link's section as written and its heading id (anchor).
type TaskLink struct {
	ID, Title       string          // the task's
	List            string          // the list the task is in (Task.List)
	Owner           taskmodel.Owner // whose task it is (Task.Owner)
	Section, Anchor string          // the link's #section as written, and that heading's id; "" for a link to the page
	Comments        int             // how many comments it has: what was said on it
}

// IsTaskFile: a file (relative to the wiki) in a tasks folder, the shared
// one or a user's.
func IsTaskFile(fp string) bool {
	return strings.HasPrefix(fp, taskfiles.DirName+"/") || strings.Contains(fp, "/"+taskfiles.DirName+"/")
}

// TaskMove: a task given its place in the manual order between two tasks,
// named by their ids: After, the one now before it ("": none), and Before,
// the next one after it that doesn't move ("": none). What a list sends
// for a drop (TasksCore.orderMoves), and what a position comes to
// (tasklogic's movesTo).
type TaskMove struct{ ID, After, Before string }

// OpenOrder: the manual order over several spaces (All tasks, a tag's, a
// person's, search_tasks'), as a comparison of two tasks: space by space,
// each in its own order (ByPlace): the main space first, then the asker's
// own, then the made spaces in the order spaces names them (SpaceOrder:
// by title), one it doesn't name after them, by name. The browser's rule
// is TasksCore.openOrder; both run through go/testdata/order_cases.json.
// My tasks has an order of its own (MineOrder) and uses it only where its
// user ranked nothing.
func OpenOrder(spaces []string) func(a, b *taskmodel.Task) int {
	rank := func(t *taskmodel.Task) (int, string) {
		name, made := t.Owner.Group()
		switch i := slices.Index(spaces, name); {
		case t.Private():
			return 1, ""
		case !made:
			return 0, ""
		case i >= 0:
			return 2 + i, ""
		}
		return 2 + len(spaces), name
	}
	return func(a, b *taskmodel.Task) int {
		ra, na := rank(a)
		rb, nb := rank(b)
		return cmp.Or(cmp.Compare(ra, rb), strings.Compare(na, nb), ByPlace(a, b))
	}
}

// ByPlace: a before b in one space's manual order, as the views show it
// (TasksCore.byOpenOrder): a task not yet placed (no sort_order) first,
// newest first, then by place.
func ByPlace(a, b *taskmodel.Task) int {
	switch {
	case a.SortOrder != nil && b.SortOrder != nil:
		return cmp.Compare(*a.SortOrder, *b.SortOrder)
	case a.SortOrder != nil:
		return 1
	case b.SortOrder != nil:
		return -1
	}
	return strings.Compare(b.CreatedAt, a.CreatedAt)
}
