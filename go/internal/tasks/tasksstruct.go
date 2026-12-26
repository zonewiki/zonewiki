// The wiki's tasks (package tasks, which Content embeds): the type Tasks,
// which holds what the process keeps beside the task files (the task
// records, who saw and brought in which tasks, the counts shown, the task
// files' setup), and New, which makes it.

package tasks

import (
	"sync"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/tasklogic"
)

// Tasks is a wiki's tasks: what the process keeps of them beside the
// task files, on what they share with the pages (Shared). Made by
// New, embedded in Content, and handed on as a pointer, never
// copied: its locks are its own.
type Tasks struct {
	*shared.Shared

	// hooks: what content tells the layers above (Hooks); handed to
	// New.
	hooks Hooks
	// TaskRecs: every task's record (TaskRecords), kept task file by task
	// file, as of the task files' stamp key and the open moves (moves:
	// Store.MovesWord, every file's made anew where they changed), with what
	// that look couldn't read (read); under Mu. whole: of whom everything is
	// in Files, though it can't all be read now; broken: the files that
	// couldn't be read; said: what the log has of either.
	TaskRecs struct {
		Mu     sync.Mutex
		moves  string
		read   tasksRead
		whole  map[access.Owner]bool
		broken map[string]access.Owner
		said   oplog.Said
		Files  map[string]*taskDocFile // by the task file's path
		Done   bool
	}
	// WriteIndexFiles: false where the wiki is only read (zonewiki eval): a
	// file there is read, but a rebuild stays in memory.
	WriteIndexFiles bool
	// seenBy: the comments and history entries Zonewiki took out of the
	// tasks' files or was about to replace, as it had them, so the undo that
	// sends them back is believed; and who deleted which comment
	// (deletedKey). In memory, the oldest forgotten past seenByMax: an undo
	// after a restart, or a very late one, loses the names of others, and
	// brings back no comment.
	seenBy struct {
		sync.Mutex
		set   map[string]bool
		order []string
	}
	// seenStore: when each user last looked at a task that had news for
	// them: .zone/seen/<user>.json, {"<task id>": {"at": "2026-11-15T09:30",
	// "after": "…"}}, out of git as all of Zonewiki's folder is. after names
	// the last entry the task's history had then (lookAfter): a history says
	// its times to the minute, and what happens within the minute of a look,
	// after it, is news. It is the user's state, not the task's: a look
	// writes no task file, makes no commit, and loads nobody's list again.
	// Lost with Zonewiki's folder, the tasks show their news again, and
	// nothing else happens. Read once (every user's: a task's History says
	// who saw it), written when a user looks.
	seenStore struct {
		sync.Mutex
		dir     string                     // the folder by was read from
		by      map[string]map[string]Look // user → task id → their look
		byTask  map[string]map[string]Look // task id → user → the same looks
		version map[string]int64           // user → their looks since Zonewiki started (KeptCountsFor)
	}
	// seenWrite: one write of a user's file at a time.
	seenWrite sync.Mutex
	// brought: the tasks a user brought in with an import (ImportTasksOp), which
	// its undo deletes again though others made them, each by its id and
	// owner, as another owner can have a task of that id; in memory, the
	// oldest forgotten past tasklogic.BroughtMax.
	Brought struct {
		sync.Mutex
		By    map[broughtTask]string // who imported it
		order []broughtTask
	}
	// countsKept: the counts each user was last shown (the Tasks links' and
	// the list switcher's, by a place's key), for as long as what they are
	// counted from is what it was: the task files and registries the user
	// reads (TaskFiles.Stamp: a write of Zonewiki's, a change by hand), what
	// the user has seen (seenVersion), the day (what is due), and the
	// settings (who is a user). Every page view shows the Tasks links'
	// counts and every open page asks for them once a minute: counted anew
	// each time, that is every open task the user sees read and looked
	// through, for a number that changes with a write.
	CountsKept struct {
		sync.Mutex
		Of map[string]*tasklogic.UserCounts
	}
	// tasksSetUp: the wiki whose task files this run set up (SetUpTasks), so
	// its mark may follow Zonewiki's commits; the commit it moves to next,
	// and the timer that moves it.
	tasksSetUp struct {
		sync.Mutex
		wiki    string
		commits map[storage.StoreKey]storage.Version // each store's commit the mark names
		timer   *time.Timer
	}
}

// broughtTask: a task an import added, as Brought keeps it.
type broughtTask struct {
	id    string
	owner access.Owner
}

// New: the tasks on sh, which keep nothing yet, telling the layers
// above through hooks.
// Only content makes the wiki's one: a second would have its own task mark
// and caches, and its writes wouldn't tell the wiki (hooks left out aren't
// refused here).
func New(sh *shared.Shared, hooks Hooks) *Tasks {
	tk := &Tasks{Shared: sh, hooks: hooks, WriteIndexFiles: true}
	tk.Brought.By = map[broughtTask]string{}
	tk.CountsKept.Of = map[string]*tasklogic.UserCounts{}
	sh.TaskFiles.KeepText = tk.keepTaskText
	return tk
}
