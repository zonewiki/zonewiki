// The access layer's type, Access: what the wiki keeps to answer who may
// see and write what (the task store, the connections, the guides'
// readings, the unsaved task files' records, the spaces' lists), made by
// NewAccess on the wiki's Store. Its methods are in the access files.

package access

import (
	"sync"
	"sync/atomic"
	"time"
	"zonewiki/internal/history"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// Access: the access layer of one wiki, embedded in Wiki by pointer and
// never copied (its locks are its own). It embeds the wiki's *store.Store,
// the same pointer Wiki embeds, so its methods reach the store as the
// wiki's do (ac.Cfg, ac.Settings()) and nothing of Wiki.
type Access struct {
	*store.Store

	// TaskFiles: the wiki's task files (package taskfiles): where they are,
	// reading them, and writing them under their lock. What the store needs
	// of Zonewiki it is handed by newTaskStore: the wiki's folder, its users,
	// who may write, the clock, and how a write is committed.
	TaskFiles *taskfiles.Store

	// AuthCodes: the open authorization codes (AuthCode), by the hash of
	// each; its own lock.
	AuthCodes struct {
		sync.Mutex
		ByHash map[string]AuthCode
	}

	// grantsCache: the connections as the file at path had them when it was
	// last read (stamp: its time and size), so a call of /mcp doesn't parse
	// it. A command on the host writes the file too (zonewiki user remove).
	grantsCache struct {
		sync.Mutex
		path, stamp string
		all         []Grant
	}

	// grantsMu with the file lock: one change of the connections at a time,
	// the server's and a command's.
	grantsMu sync.Mutex

	// imports: the files the shared guides pull in, looked up at most once
	// a second (a walk of the wiki's folders): CanWrite asks for every page
	// of a list. Its own lock.
	imports struct {
		sync.Mutex
		at      time.Time
		files   map[string]bool
		reading GuideReading
	}

	// GuidePulls: the pages the wiki's guide pulls in (WikiGuidePulls),
	// which are its place: looked up at most once a second (the guide's
	// files at the top and what they import, no walk), as PlaceOf asks for
	// every page outside spaces/. Its own lock, apart from imports', whose
	// walk asks PlaceOf.
	GuidePulls struct {
		sync.Mutex
		at      time.Time
		Slugs   map[string]bool
		reading GuideReading
	}

	// wikiRoots: the wiki's folder, its symlinks followed (cfg.Data is so
	// from the start, but a test may set another), which SafePath finds
	// pages in (WikiRoot); its own lock.
	wikiRoots struct {
		sync.Mutex
		data, root string
	}

	// PageWalks counts IterPages' walks of the wiki (a test's measure).
	PageWalks atomic.Int64

	// UnsavedFiles: the task folders that got their first file before any
	// task had their id (a new task's dialog pastes a file for the id it
	// made up, before its first Save), by id: who put it there, and when.
	// Until a task has the id its files are theirs alone (SeesTaskFiles);
	// the record goes when the task is made (CreateTask), so the files are
	// its readers' from then on, and a task deleted for good leaves them to
	// no one (until an undo brings the task back). Kept in Zonewiki's
	// folder, out of git (.zone/unsaved-files.json); one older than
	// pagefiles.UnsavedKept is forgotten (a dialog closed without a Save), and its
	// files are no one's. Its own lock.
	UnsavedFiles struct {
		sync.Mutex
		path string // the file the records were read from (a test's wiki is another)
		by   map[string]pagefiles.UnsavedFile
	}

	// MixedTaskPast: what the history holds in the main space's
	// _tasks/files/ from when every task's files were kept there, whatever
	// its space (MixedPast): closed to everyone. Read from
	// .zone/task-files-mixed.json, made from the history once git answers
	// whole (until then nil, and tried again after MixedPastRetry); and
	// what ClosedTaskFilesPast found of a version there, by its commit and
	// path. Its own lock.
	MixedTaskPast struct {
		sync.Mutex
		path     string // the file it was read from (a test's wiki is another)
		Past     *TaskFilesPast
		TriedAt  time.Time // when git last failed to answer
		Versions map[string]bool
	}

	// SpaceLists: the made spaces' lists by name, and the look at the
	// files they were read with (spaceListNames, spacelists.go): what a
	// commit message names only to who sees a space's tasks (HideNames),
	// asked for every commit shown. Replaced whole.
	SpaceLists atomic.Pointer[tasksyntax.SpaceListBook]
}

// NewAccess: the access layer on st, its task store handed the task
// store's catch-up and carry (catchUpTasks, carryTaskFiles: the tasks' and
// the pages', which package taskfiles calls under its write lock). It
// panics on a nil one, which taskfiles would read as nothing to do.
func NewAccess(st *store.Store, catchUp func(paths []string), carry func(moved []taskfiles.Moved) []string) *Access {
	if catchUp == nil || carry == nil {
		panic("NewAccess: a task store hook is nil")
	}
	ac := &Access{Store: st}
	ac.AuthCodes.ByHash = map[string]AuthCode{}
	ac.TaskFiles = ac.newTaskStore(catchUp, carry)
	return ac
}

// newTaskStore: a wiki's task store (Access.TaskFiles), handed what it needs
// of Zonewiki: catchUp and carry from above (NewAccess).
func (ac *Access) newTaskStore(catchUp func(paths []string), carry func(moved []taskfiles.Moved) []string) *taskfiles.Store {
	return &taskfiles.Store{
		Root:        func() string { return ac.Cfg.Data },
		Folder:      place.OwnerFolder,
		FolderOwner: place.FolderOwner,
		Users:       func() []string { return tasksyntax.SortedKeys(ac.Settings().Users) },
		Private:     ac.HasPrivate,
		NoTasks:     func(user Asker) bool { return user.Name == store.Visitor },
		Shared:      func(user Asker) bool { return ac.SeesTasksAt(user, ac.OwnerPlace(taskmodel.SharedOwner)) },
		MayWrite:    ac.MayWriteTaskFiles,
		Groups:      ac.TaskSpaces,
		Spaces:      ac.TaskPrivateSpaces,
		EverySpace:  ac.EveryPrivateSpace,
		Commit:      ac.commitTasks,
		CatchUp:     catchUp,
		Carry:       carry,
		Now:         func() time.Time { return ac.Now() },
		Synced:      func() bool { return ac.Cfg.Sync },
	}
}

// commitTasks: the task store's commits (Land), each naming the tasks
// it changed in its trailers (history.TaskTrailers).
func (ac *Access) commitTasks(user, message string, tasks []string, paths ...string) (string, error) {
	sha, err := ac.Land(store.Landing{User: user, Message: history.WithTrailers(message, history.TaskTrailers(tasks)), Paths: paths})
	return sha, pagefiles.NotCommitted(err)
}
