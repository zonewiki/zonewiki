// The task's types, package taskmodel's, under the wiki's names (Task and
// Owner, which access uses too, are in taskaccess.go).

package tasks

import (
	"maps"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/place"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// A task and its parts are package taskmodel's: its fields, its file's
// format, a series' dates. What the server adds is here and in
// tasklogic.go and package taskfiles: the files, the lock, the commits, who
// may see what.
type (
	// Recurrence: how a task repeats, and when it comes next.
	// Open to the doors as a type they read.
	//
	//zone:door
	Recurrence = taskmodel.Recurrence
	// HistoryEntry: one change of a task, by whom and when, in its history.
	HistoryEntry = taskmodel.HistoryEntry
	// Comment: what someone said on a task.
	// Open to spaces' tests, which check a task's.
	//
	//zone:door spaces_test
	Comment = taskmodel.Comment
)

// APITask: a task as the API and the browser get it: as in its file but
// for "id", which is <id>@<space> for the browser (Full), "list", its list's
// address (ListRef: private/<name> for its user's own list, <space>/<name>
// for a space's), "private" (whether it is its user's own), "space", the key of the space its texts' links resolve
// from (place.OwnerSpace: "dev", "main", "~/u/home"), for every task that
// has one: what a snapshot of it carries back (placeSnapshot); and "news",
// what it has for the one who is answered (NewsAll), where there is any.
// Made by APITasks and APITaskFor alone, which have to be told who that is.
// Its JSON is MarshalJSON's (json.Marshaler).
// Open to the doors as a type they are handed.
//
//zone:door
type APITask struct {
	task   *access.Task     // the task as its file has it
	tk     *Tasks           // the wiki's it is of, whose settings and looks its JSON depends on
	reader access.Asker     // whose news it says; no name: nobody's
	undone tasklogic.Undone // what the write that is answered changed of it
	full   bool             // called <id>@<space> (Full), else by its id
}

func (a APITask) MarshalJSON() ([]byte, error) {
	// In its history who looked at it (historyWithSeen).
	t := *a.task
	if a.full {
		t.ID = place.TaskRefText(t.ID, t.Owner)
	}
	if t.List != "" {
		t.List = tasksyntax.ListRef(t.Owner, t.List)
	}
	t.History = a.tk.historyWithSeen(a.task)
	t.Comments = tasklogic.NamedComments(t.Comments)
	if len(t.Followers) > 0 {
		t.Followers = a.tk.followersTold(a.task) // those who are told: the others are told nothing
	}
	// Keys of these names kept from a file say no space, no news and no undo.
	t.Extra = maps.Clone(t.Extra)
	delete(t.Extra, "space")
	delete(t.Extra, "news")
	delete(t.Extra, "undo")
	delete(t.Extra, "kept")
	b, err := t.JSON(true)
	if err != nil {
		return nil, err
	}
	with := func(key string, v any) {
		if text, e := jsonobj.MarshalText(v); e != nil {
			err = e
		} else {
			b = append(append(append(b[:len(b)-1], `,"`+key+`":`...), text...), '}')
		}
	}
	if space, ok := place.OwnerSpace(t.Owner); ok {
		with("space", space)
	}
	if news := tasklogic.CardOf(a.tk.newsOver(a.task, t.History, a.reader)); news != nil {
		// The minute is in the wiki's timezone, which the browser doesn't know;
		// a time no one can read (a file written by hand) says nothing.
		if at, e := time.ParseInLocation("2006-01-02T15:04", mdtext.RunePrefix(news.At, 16), a.tk.Zone()); e == nil {
			news.Ago = a.tk.RelativeTime(at)
		}
		with("news", news)
	}
	if a.undone.Undo != nil {
		with("undo", a.undone.Undo)
	}
	if len(a.undone.Kept) > 0 {
		with("kept", a.undone.Kept)
	}
	return b, err
}

// APITaskFor: the task t as the API answers it to reader, with its news for
// them (no name: with nobody's).
func (tk *Tasks) APITaskFor(reader access.Asker, t *access.Task) APITask {
	return APITask{task: t, tk: tk, reader: reader}
}

// Written: a, a task as a write answers it, with what the write changed of it
// (undo: tasklogic.Undo) and the fields it left as an undo (kept).
func (a APITask) Written(undos tasklogic.Undos) APITask {
	a.undone = undos.Of(a.task)
	return a
}

// Full: a called by its id and its space (place.TaskRefText), which "space"
// says too, so a name is that copy's alone and changes only with its space.
func (a APITask) Full() APITask {
	a.full = true
	return a
}

// APITasks: tasks as the API answers them to reader (APITaskFor).
func (tk *Tasks) APITasks(reader access.Asker, tasks []*access.Task) []APITask {
	out := make([]APITask, len(tasks))
	for i, t := range tasks {
		out[i] = tk.APITaskFor(reader, t)
	}
	return out
}
