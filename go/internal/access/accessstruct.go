// The access layer's type, Access: what the wiki keeps to answer who may
// see and write what (the task store, the connections, the guides'
// readings, the unsaved task files' records, the spaces' lists), made by
// NewAccess on the wiki's Store. Its methods are in the access files.

package access

import (
	"context"
	"fmt"
	"path"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// Access: the access layer of one wiki, held by Wiki as its field Access
// and never copied (its locks are its own). It embeds the wiki's
// *store.Store, the same pointer Wiki holds as its field Store, so its methods reach the store as the
// wiki's do (ac.Cfg, ac.Settings()) and nothing of Wiki.
type Access struct {
	*store.Store

	// TaskFiles: the wiki's task files (package taskfiles): where they are,
	// reading them, and writing them under their lock. What the store needs
	// of Zonewiki it is handed by newTaskStore: the wiki's folder, its users,
	// who may write, the clock, and how a write is committed.
	// Open to the doors: a door reads the asker's tasks through it (Open,
	// All), which give only those they see.
	//
	//zone:door
	TaskFiles *taskfiles.Store

	// AuthCodes: the open authorization codes (AuthCode), by the hash of
	// each; its own lock.
	// Open to the doors: the sign-in of an assistant keeps and spends its
	// codes here, under the lock.
	//
	//zone:door
	AuthCodes struct {
		sync.Mutex
		ByHash map[string]AuthCode
	}

	// grantsCache: the connections as the file at path had them when it was
	// last read (stamp: storage.FileStamp's), so a call of /mcp doesn't parse
	// it. A command on the host writes the file too (zonewiki user remove).
	grantsCache struct {
		sync.Mutex
		path, stamp string
		all         []Grant
	}

	// grantsMu with the file lock: one change of the connections at a time,
	// the server's and a command's.
	grantsMu sync.Mutex

	// spacePulls: what the spaces' guides pull in (SpaceGuidesReading: a
	// walk of the wiki's folders), which CanWrite asks for every page of a
	// list. Its reading asks PlaceOf, and so wikiPulls, under its lock:
	// never the other way round.
	spacePulls keptReading

	// partsSaid: the parts of the wiki that couldn't be listed (ByParts),
	// as the log has them.
	partsSaid oplog.Said

	// wikiPulls: what the wiki's guide pulls in (WikiGuideReading: the
	// guide's files at the top and what they import, no walk), which are
	// its place: PlaceOf asks for every page of the main space.
	wikiPulls keptReading

	// wikiRoots: the wiki's folder, its symlinks followed (cfg.Data is so
	// from the start, but a test may set another), which SafePath finds
	// pages in (WikiRoot); its own lock.
	wikiRoots struct {
		sync.Mutex
		data, root string
	}

	// PageWalks counts the walks of the whole wiki, every space's folder
	// included (WalkPages; a test's measure).
	// Open to the doors: a count and no page: tests hold a view to one walk
	// by it.
	//
	//zone:door
	PageWalks atomic.Int64

	// UnsavedFiles: the task folders that got their first file before any
	// task had their id (a new task's dialog pastes a file for the id it
	// made up, before its first Save), by id: who put it there, and when.
	// Until a task has the id its files are theirs alone (SeesTaskFiles);
	// the record goes when a landing files a task of the id (DropUnsaved),
	// whoever made it or brought it back, so the files are
	// its readers' from then on, and a task deleted for good leaves them to
	// no one (until an undo brings the task back). Kept in Zonewiki's
	// folder, out of git (.zone/unsaved-files.json); one older than
	// pagefiles.UnsavedKept is forgotten (a dialog closed without a Save), and its
	// files are no one's. Its own lock.
	UnsavedFiles struct {
		sync.Mutex
		path string // the file the records were read from (a test's wiki is another)
		by   map[string]pagefiles.UnsavedFile
		// free: the ids of by known to be no task's since they were claimed:
		// claimed in this run, or no task's when the start read every task
		// (KeepUnsaved). One read from the file alone isn't: a task may have
		// got its id as Zonewiki stopped (OwnUnsaved).
		free map[string]bool
		said oplog.Said // what the log has of a file that can't be read
	}

	// SpaceLists: the lists by name of the main space and of every made
	// space with a folder, whose they are, and the look at the files they were read with
	// (spaceListNames, spacelists.go): what a
	// commit message names only to who sees a space's tasks (HideCommitNames),
	// asked for every commit shown. Replaced whole.
	SpaceLists atomic.Pointer[tasksyntax.SpaceListBook]
	// listNamesLog: why the names of the spaces' lists can't be told, as
	// last said in the log, "" once they can (listNamesSaid); its own lock.
	listNamesLog struct {
		sync.Mutex
		last string
	}
}

// NewAccess: the access layer on st, its task store handed the task
// store's catch-up and carry (CatchUpTasks, carryTaskFiles: the tasks' and
// the pages', which package taskfiles calls under its write lock). It
// panics on a nil one, which taskfiles would read as nothing to do.
func NewAccess(st *store.Store, catchUp func(paths []string) error, carry func(moved []taskfiles.Moved) ([]storage.Write, []storage.Expect, error)) *Access {
	if catchUp == nil || carry == nil {
		panic("NewAccess: a task store hook is nil")
	}
	ac := &Access{Store: st}
	ac.AuthCodes.ByHash = map[string]AuthCode{}
	ac.TaskFiles = ac.newTaskStore(catchUp, carry)
	st.SettleCopies = ac.settleCopies
	st.HoldsTask = ac.TaskFiles.HoldsTask
	return ac
}

// newTaskStore: a wiki's task store (Access.TaskFiles), handed what it needs
// of Zonewiki: catchUp and carry from above (NewAccess).
func (ac *Access) newTaskStore(catchUp func(paths []string) error, carry func(moved []taskfiles.Moved) ([]storage.Write, []storage.Expect, error)) *taskfiles.Store {
	return &taskfiles.Store{
		Root:         func() string { return ac.Cfg.Data },
		Storage:      func() storage.Files { return ac.wikiPages().Files() },
		Folder:       func(owner Owner) string { return place.OwnerFolder(owner) },
		FolderOwner:  func(folder string) (Owner, bool) { return taskFolderOwner()(folder) },
		Users:        func() []string { return tasksyntax.SortedKeys(ac.Settings().Users) },
		Private:      ac.HasPrivate,
		NoTasks:      func(user Asker) bool { return user.Name == store.Visitor }, // Asker "" is Zonewiki itself and passes on purpose; doors hand only accounts or the visitor
		Shared:       func(user Asker) bool { return ac.SeesTasksAt(user, ac.OwnerPlace(taskmodel.SharedOwner())) },
		MayWrite:     ac.MayWriteTaskFiles,
		Groups:       ac.TaskSpaces,
		Spaces:       ac.TaskPrivateSpaces,
		EverySpace:   ac.EveryPrivateSpace,
		ClosedSpaces: ac.closedTaskSpaces,
		Land:         ac.commitTasks,
		CatchUp:      catchUp,
		Carry:        carry,
		Filed:        ac.DropUnsaved,
		OpenMoves:    ac.openTaskMoves,
		StoreOf:      ac.taskStoreOf,
		GiveBack:     ac.giveTaskBack,
		CloseMove:    ac.closeTaskMove,
		Now:          func() time.Time { return ac.Now() },
		Synced:       func() bool { return ac.Cfg.Sync },
	}
}

// taskStoreOf: the task store's StoreOf: the store owner's task folder
// (its place's, as the layout files it) is kept in, read from its names
// as the router reads them (store's StoreOf: "" for every owner where the
// store keeps the wiki whole), a store not made yet the one it will be;
// an error where that folder is no store's.
func (ac *Access) taskStoreOf(owner Owner) (storage.StoreKey, error) {
	key, _, ok := ac.StoreOf(path.Join(place.OwnerFolder(owner), taskfiles.DirName))
	if !ok {
		return "", fmt.Errorf("the task files of %s are in no store", owner)
	}
	return key, nil
}

// commitTasks: the task store's landings, each naming the tasks it
// changed in its trailers (history.TaskTrailers); l's Also rels handed
// in as the wiki's paths; no room asked (AsksNoRoom: a task write is an
// edit, never refused for room). Where l's files lie in one store
// it lands as LandWrites lands it; where they
// lie in several (a task moved between owners kept in two spaces'
// stores) as a sequence of the kind store.SequenceTasks, cut at the
// write's barriers into rounds (every store's gains before any loss),
// each part said in Zonewiki's words, in's for its store where in is set
// (a list's delete: no part names the list in a store whose readers may
// not see it), else TasksChanged (message's summary and source say the
// whole change, none of a part's), and naming
// the tasks whose old or new copy is in its files (Touches.In: design
// 13.11, task trailers per part). Its Landed: the parts' merged. Its errors as the
// store says them: storage.ErrNotCommitted (pagefiles.WrittenAnyway)
// where the files are in place, a sequence's made in part
// (pagefiles.WrittenAnyway: the task in its new file, its old copy left
// or taken away at the next start), any other where nothing is.
func (ac *Access) commitTasks(user string, message commitwords.Subject, in taskfiles.PartWords, tasks taskfiles.Touches, l storage.Landing) (storage.Landed, error) {
	also := make([]string, len(l.Also))
	for i, rel := range l.Also {
		also[i] = filepath.Join(ac.Cfg.Data, filepath.FromSlash(rel))
	}
	landing := store.Landing{User: user, Message: history.WithTrailers(message, history.TaskTrailers(tasks.IDs())),
		Quiet: l.Quiet, Writes: l.Writes, Expect: l.Expect, Also: also, Keep: l.Keep, Placing: l.Placing, AsksNoRoom: true}
	s, err := ac.LandSequence(context.Background(), landing, store.Sequence{
		Kind: store.SequenceTasks,
		Say: func(p store.SequencePart) commitwords.Subject {
			if in != nil {
				return in(p.Key)
			}
			return commitwords.TasksChanged.Say()
		},
		Tasks: tasks.In,
	})
	return s.Merged(), err
}
