// The task's types, package taskmodel's, under the wiki's names (Task and
// Owner, which access uses too, are in access.go).

package tasks

import (
	"maps"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// A task and its parts are package taskmodel's: its fields, its file's
// format, a series' dates. What the server adds is here and in
// tasklogic.go and package taskfiles: the files, the lock, the commits, who
// may see what.
type (
	// Recurrence: how a task repeats, and when it comes next.
	Recurrence = taskmodel.Recurrence
	// HistoryEntry: one change of a task, by whom and when, in its history.
	HistoryEntry = taskmodel.HistoryEntry
	// Comment: what someone said on a task.
	Comment = taskmodel.Comment
)

// APITask: a task as the API and the browser get it: as in its file but
// for "list", its list's address (ListRef: private/<name> for its user's
// own list, <space>/<name> for a space's), "private" (whether it is its
// user's own) and, for a space's task, "space" (the space's name; none for
// the main space's and a user's own): what a snapshot of it carries back
// (placeSnapshot). Under SpaceStores "space" is the key of the space its
// texts' links resolve from (place.OwnerSpace: "main", "~/u/home" too),
// for every task that has one. Its JSON is MarshalJSON's (json.Marshaler).
type APITask struct {
	*access.Task        // the task as its file has it
	Cn           *Tasks // the content of the wiki it is of, whose settings and looks its JSON depends on
}

func (a APITask) MarshalJSON() ([]byte, error) {
	cn := a.Cn
	// In its history who looked at it (HistoryWithSeen).
	t := *a.Task
	if t.List != "" {
		t.List = tasksyntax.ListRef(t.Owner, t.List)
	}
	t.History = cn.historyWithSeen(a.Task)
	if len(t.Followers) > 0 {
		t.Followers = cn.followersTold(a.Task) // those who are told: the others are told nothing
	}
	space, ok := t.Owner.Group()
	if cn.Layout() == place.SpaceStores {
		space, ok = place.OwnerSpace(t.Owner)
	}
	if _, kept := t.Extra["space"]; kept {
		t.Extra = maps.Clone(t.Extra)
		delete(t.Extra, "space") // a key of that name kept from a file says no space
	}
	b, err := t.JSON(true)
	if err != nil || !ok {
		return b, err
	}
	name, err := jsonobj.MarshalText(space)
	if err != nil {
		return nil, err
	}
	return append(append(b[:len(b)-1], `,"space":`...), append(name, '}')...), nil
}

// APITasks: tasks as the API answers them.
func (tk *Tasks) APITasks(tasks []*access.Task) []APITask {
	out := make([]APITask, len(tasks))
	for i, t := range tasks {
		out[i] = APITask{t, tk}
	}
	return out
}
