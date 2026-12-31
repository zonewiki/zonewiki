// What a task is called to an assistant and in the link to it: by its id, or
// where its reader sees that id in two places, <id>@<space>
// (place.TaskRefText), so that a write by the name reaches the copy that was
// shown; so too where that can't be told. (The browser's are always called
// <id>@<space>: APITask.Full.)

package tasks

import (
	"slices"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/tasksyntax"
)

// TaskNames: what the tasks are called to one reader (Tasks.TaskNames): twice,
// the ids they see in two places, with the copies' names. every: some of
// their tasks can't be read, so any id may be there twice: each task is
// called by its copy's name, and twice has every id they see.
// Open to the doors, which name an answer's tasks with it.
//
//zone:door
type TaskNames struct {
	twice map[string][]string
	every bool
}

// Of: t's name: its id, or where the reader sees another task of that id, or
// may see one, the copy's.
func (n TaskNames) Of(t *access.Task) string { return n.Start(t, len(t.ID)) }

// Start: Of with the first length characters of the id, as assistants are
// shown it.
func (n TaskNames) Start(t *access.Task, length int) string {
	id := t.ID[:min(length, len(t.ID))]
	if !n.every && len(n.twice[t.ID]) == 0 {
		return id
	}
	return place.TaskRefText(id, t.Owner)
}

// Copies: the names of the tasks of the id, where the reader sees two; one
// or none says nothing of whether there are two.
func (n TaskNames) Copies(id string) []string { return n.twice[id] }

// TaskNames: what the tasks are called to user, asked over every task they
// see, open, closed and archived, so that a copy keeps its name when the
// other is closed. While some of their tasks can't be read and what is there
// isn't known, another copy may be among those: every task is then called by
// its copy's name, which reaches that one or none.
func (tk *Tasks) TaskNames(user access.Asker) TaskNames {
	read := tk.readTasks()
	names := TaskNames{twice: map[string][]string{}, every: !read.known && tk.seesUnread(user, read)}
	see := func(t *access.Task) {
		if name := place.TaskRefText(t.ID, t.Owner); tk.CanSeeTask(user, t) && !slices.Contains(names.twice[t.ID], name) {
			names.twice[t.ID] = append(names.twice[t.ID], name)
		}
	}
	if names.every {
		for _, r := range slices.Concat(read.all, read.kept) {
			see(r.task)
		}
		return names
	}
	for id, copies := range read.twice {
		for _, t := range copies {
			see(t)
		}
		if len(names.twice[id]) < 2 {
			delete(names.twice, id)
		}
	}
	return names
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

// MinePlaces: what user ranked in My tasks (tasksyntax.MinePlaces), by bare
// ids, nil for nothing, for the browser: where a task without a place stands
// it says itself (TasksCore.mineOrder), so that one given, taken or let go in
// the open page is where MineOrder has it.
func (tk *Tasks) MinePlaces(user access.Asker) []string {
	return tasksyntax.MinePlaces(tk.mineRegistry(user), tk.TaskFiles.Open(user))
}

// TaskLinkNamed: TaskHref for a task as it is now, by what names calls it:
// open on Open, done on Closed (in its year's archive for an earlier year).
// None links by the bare id where its reader sees two of it.
func (tk *Tasks) TaskLinkNamed(names TaskNames, t *access.Task, list string) string {
	if t.IsOpen() {
		return tasksyntax.TaskHref(names.Of(t), "open", list, "")
	}
	return tasksyntax.TaskHref(names.Of(t), "closed", list, tk.TaskFiles.PastYear(t))
}
