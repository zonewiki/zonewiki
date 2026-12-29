// What a task is called in an answer: by its id, or where its reader sees that
// id in two places, <id>@<space> (place.TaskRefText), so that a write by the
// name reaches the copy that was shown.

package tasks

import (
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasksyntax"
)

// TaskNames: what the tasks are called to one reader (Tasks.TaskNames): twice,
// the ids they see in two places, with the copies' names.
// Open to the doors, which name an answer's tasks with it.
//
//zone:door
type TaskNames struct{ twice map[string][]string }

// Of: t's name: its id, or where the reader sees another task of that id the
// copy's.
func (n TaskNames) Of(t *access.Task) string { return n.Start(t, len(t.ID)) }

// Start: Of with the first length characters of the id, as assistants are
// shown it.
func (n TaskNames) Start(t *access.Task, length int) string {
	id := t.ID[:min(length, len(t.ID))]
	if len(n.twice[t.ID]) == 0 {
		return id
	}
	return place.TaskRefText(id, t.Owner)
}

// each: ids with every copy's name in the place of an id seen twice.
func (n TaskNames) each(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if names := n.twice[id]; len(names) > 0 {
			out = append(out, names...)
		} else {
			out = append(out, id)
		}
	}
	return out
}

// TaskNames: what the tasks are called to user, asked over every task they
// see, open, closed and archived, so that a copy keeps its name when the
// other is closed. ErrCorrupt while some of their tasks can't be read and
// what is there isn't known: another copy may be among those. A write asks
// before it writes, so that it isn't made and then not told of.
func (tk *Tasks) TaskNames(user access.Asker) (TaskNames, error) {
	read := tk.readTasks()
	if !read.known && tk.seesUnread(user, read) {
		return TaskNames{}, taskfiles.ErrCorrupt
	}
	names := TaskNames{twice: map[string][]string{}}
	for id, copies := range read.twice {
		var seen []string
		for _, t := range copies {
			if tk.CanSeeTask(user, t) {
				seen = append(seen, place.TaskRefText(id, t.Owner))
			}
		}
		if len(seen) > 1 {
			names.twice[id] = seen
		}
	}
	return names, nil
}

// idsTwice: the tasks of records whose id another owner's has too, by the id,
// one of each owner.
func idsTwice(records []*TaskRecord) map[string][]*access.Task {
	first, twice := map[string]*access.Task{}, map[string][]*access.Task{}
	for _, r := range records {
		t := r.task
		one := first[t.ID]
		if one == nil {
			first[t.ID] = t
			continue
		}
		copies := twice[t.ID]
		if copies == nil {
			copies = []*access.Task{one}
		}
		if !hasOwner(copies, t.Owner) {
			twice[t.ID] = append(copies, t)
		}
	}
	return twice
}

func hasOwner(tasks []*access.Task, owner access.Owner) bool {
	for _, t := range tasks {
		if t.Owner == owner {
			return true
		}
	}
	return false
}

// MineOrderNamed: MineOrder by the names the tasks are shown under.
func (tk *Tasks) MineOrderNamed(user access.Asker, names TaskNames) []string {
	return names.each(tk.MineOrder(user))
}

// TaskLinkNamed: TaskLink to the copy names calls t.
func (tk *Tasks) TaskLinkNamed(names TaskNames, t *access.Task, list string) string {
	if t.IsOpen() {
		return tasksyntax.TaskHref(names.Of(t), "open", list, "")
	}
	return tasksyntax.TaskHref(names.Of(t), "closed", list, tk.TaskFiles.PastYear(t))
}
