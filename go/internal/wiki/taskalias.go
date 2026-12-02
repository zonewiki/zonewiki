package wiki

import "zonewiki/internal/taskmodel"

// A task and its parts are package taskmodel's: its fields, its file's
// format, a series' dates. What the server adds is here and in
// tasklogic.go and package taskfiles: the files, the lock, the commits, who
// may see what.
type (
	// Task: a task as its file keeps it.
	Task = taskmodel.Task
	// Recurrence: how a task repeats, and when it comes next.
	Recurrence = taskmodel.Recurrence
	// HistoryEntry: one change of a task, by whom and when, in its history.
	HistoryEntry = taskmodel.HistoryEntry
	// Comment: what someone said on a task.
	Comment = taskmodel.Comment
	// Owner: whose a task or list is: everyone's, a user's or a group's; who
	// sees what it owns is OwnerPlace.
	Owner = taskmodel.Owner
)

// APITask: a task as the API and the browser get it: as in its file and,
// with users, "private" (whether it is its user's own). Without users it
// has no assignee, whatever its file says. Its JSON is MarshalJSON's
// (json.Marshaler).
type APITask struct {
	*Task       // the task as its file has it
	Wk    *Wiki // the wiki it is of, whose settings and looks its JSON depends on
}

func (a APITask) MarshalJSON() ([]byte, error) {
	wk := a.Wk
	if wk.Settings().Users != nil {
		// In its history who looked at it (historyWithSeen).
		t := *a.Task
		t.History = wk.historyWithSeen(a.Task)
		if len(t.Followers) > 0 {
			t.Followers = wk.followersSeen(a.Task) // those who see it: the others are told nothing
		}
		return t.JSON(true)
	}
	if a.Assignee == "" && len(a.Followers) == 0 {
		return a.JSON(false)
	}
	t := *a.Task
	t.Assignee, t.Followers = "", nil
	return t.JSON(false)
}

// APITasks: tasks as the API answers them.
func (wk *Wiki) APITasks(tasks []*Task) []APITask {
	out := make([]APITask, len(tasks))
	for i, t := range tasks {
		out[i] = APITask{t, wk}
	}
	return out
}
