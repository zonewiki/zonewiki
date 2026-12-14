// The wiki's pages and tasks (content: the layers tasks and pages of the
// package): the type Content, which holds what the process keeps of them
// beside their files (the page writes' locks, the page and task caches,
// the watches, who saw and brought in which tasks), and New, which
// makes it on a store.

package content

import (
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/embeds"
	"zonewiki/internal/history"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/store"
	"zonewiki/internal/tasklogic"
)

// Content is a wiki's pages and tasks: what the process keeps of them
// beside the files, on the wiki's store and access layer. Made by
// New, embedded in Wiki, and handed on as a pointer, never copied:
// its locks are its own.
type Content struct {
	// Store: the wiki's store (package store): its commits, settings, config,
	// clock, usage and the wait for the requests running. Embedded, so its
	// fields and methods are content's and the wiki's (wk.Cfg,
	// wk.Settings()); made by NewWiki, with the wiki's hooks.
	*store.Store

	// Access: the wiki's access layer (access.Access, internal/access/accessstruct.go): who may
	// see and write what, and what it keeps for that. Embedded, so its
	// fields and methods are content's and the wiki's (wk.TaskFiles,
	// wk.CanSee(…)); made on the same Store.
	*access.Access

	// hooks: what content tells the layers above (Hooks); handed to
	// New.
	Hooks Hooks

	// Kinds: the kinds of embed a page's text may hold (package embeds),
	// the tasks' two (taskKinds), made by New: the pages reach them
	// through it, as a moved page keeps its lists (Kinds.Rewrite).
	Kinds *embeds.Kinds

	// Page writes: the locks, and what waits for a write.

	// PagesMu: one write to pages at a time, from the reads it decides on
	// (does the page exist, has it changed since the editor loaded it, what
	// text does an edit start from) to its commit, as TaskFiles' lock is for
	// the task files: two writes to one page at once would otherwise lose
	// one of them. The doors take it, not the operations, as a route's
	// checks before its operation count too: the routes that write pages
	// through writesPages, the MCP tools that do in callMCPTool
	// (ToolWritesPages in ToolTable), an upload's store (saveUpload), a
	// task restore or import (tasksRoutes), so none lands in a space while
	// it is ended (EndSpaceOp). Go's mutex isn't reentrant: code
	// under it never takes it again. Lock order: PagesMu, then TaskFiles'
	// lock (a rename's links in tasks), then CommitMu.
	PagesMu sync.Mutex
	// deletions: every page's latest deletion in the history and its
	// renames since (deletedPagesOf), newest first (Sha the deleting or
	// renaming commit, Title not yet known), as read up to the
	// commit head of the wiki's repository (wiki: cfg.Data then); and the
	// titles found so far, by parent and slug. ListDeletedPages reads the
	// history once and after that only what was committed since: a look for
	// deletions reads every commit of it, which takes seconds in a long one
	// (3 s at 200,000 commits), and the commit-graph's filters can't help a
	// log of every path. Its own lock.
	deletions struct {
		sync.Mutex
		wiki, head string
		pages      []DeletedPage
		titles     map[string]string
	}
	// givenBases, writtenBases: the texts handed out and the texts saves
	// wrote, by their hash, for a save from an older one to be merged from
	// (Bases, merge.go); each list has its own lock.
	GivenBases, WrittenBases *baseList
	// UploadTickets: the open upload tickets (UploadTicket, uploadtickets.go),
	// by the hash of each; its own lock.
	UploadTickets struct {
		sync.Mutex
		ByHash map[string]UploadTicket
	}

	// Page and search caches: what is read of the pages, the tasks and
	// the history, kept to be asked again.

	// noshareCache: the noshare tags of each page, by the store's stamp of
	// the text read, under noshareMu.
	noshareMu    sync.Mutex
	NoshareCache map[string]pagefiles.NoshareEntry
	// metaCache: per page, by the store's stamp of the text read: title,
	// link targets, task list embeds' params, and its summary once a folder
	// lists it. Edits made outside the app show, as the stamp changes. A page that is gone (deleted, renamed, moved) leaves the
	// cache when it is next asked for, or with the next look at every page
	// (prunePageMeta). metaMu locks it and metaPruned, prunePageMeta's last
	// look.
	metaMu     sync.Mutex
	MetaCache  map[string]pagefiles.PageMetaEntry
	metaPruned time.Time
	// metaFreed: whether a fill of MetaCache (fillPageMeta) has once
	// started freeOS, under metaMu. freeOS: starts a collection that hands
	// the fill's garbage back to the system (debug.FreeOSMemory in a
	// goroutine), so that the start's fill doesn't set the heap the idle
	// process keeps; a test counts it.
	metaFreed bool
	freeOS    func()
	// TaskRecs: every task's record (TaskRecords), kept task file by task
	// file, as of the task files' stamp key; under Mu.
	TaskRecs struct {
		Mu    sync.Mutex
		key   string
		All   []*TaskRecord
		Files map[string]*taskDocFile // by the task file's path
		Done  bool
	}
	// WriteIndexFiles: false where the wiki is only read (zonewiki eval): a
	// file there is read, but a rebuild stays in memory.
	WriteIndexFiles bool
	// LastCommits: the pages' last commits by their paths in git, as of
	// head.
	LastCommits struct {
		sync.RWMutex
		Wiki     string // the wiki they are of (cfg.Data then)
		gen      int    // the scan filling them; a scan of an older one is dropped
		head     string // the commit they are as of; "" for an empty repository
		stamp    string // the history's stamp when head was asked (HistoryReader.Stamp), written down
		Pages    map[string]history.LastCommit
		done     chan struct{} // closed when the scan of gen ended; nil before one started
		deadline time.Time     // how long a search waits for that scan
		broken   bool          // a scan failed: none again in this run (it would fail again)

		moves sync.Mutex // one look at the repository's moves at a time
	}
	// lastCommitGits counts the git processes LastCommits started, and
	// scannedCommits the commits their scans read (the tests' measures).
	lastCommitGits, scannedCommits atomic.Int64
	// signedInCopies: how many times a move copied the settings to ask a
	// disabled or pending watcher as if signed in (signedIn: once a
	// watcher a move, not once a key).
	SignedInCopies atomic.Int64

	// People: their watches.

	// watchStore: every user's watches, read once for a wiki's folder and
	// written when one changes. Lost with Zonewiki's folder, nobody watches
	// anything, and nothing else happens.
	WatchStore struct {
		sync.Mutex
		dir string
		By  map[string]*Watched
		// unread: the users whose file was there and couldn't be read,
		// which no write goes over (ChangeWatches), with when it was last
		// tried.
		unread map[string]time.Time
		// follows: who follows which list, built from by when asked
		// (listFollowsLocked) and dropped when by changes.
		follows *listFollowIndex
	}

	// Tasks: the task store, and what is kept beside the task files of who
	// saw and brought in which tasks, of the counts shown, and of the task
	// files' setup.

	// seenBy: the comments and history entries Zonewiki took out of the
	// tasks' files or was about to replace, as it had them, so the undo that
	// sends them back is believed. In memory, the oldest forgotten past
	// seenByMax: an undo after a restart, or a very late one, loses the names
	// of others.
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
	// brought: the tasks a user brought in with an import (apiImport), which
	// its undo deletes again though others made them, by id; in memory, the
	// oldest forgotten past tasklogic.BroughtMax.
	Brought struct {
		sync.Mutex
		By    map[string]string // task id → who imported it
		order []string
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
		wiki, commit string
		timer        *time.Timer
	}
	// skipsLogged: the entries a listing of the pages skipped that the log
	// named already (logSkipped), at most maxSkipsLogged of them.
	skipsLogged struct {
		sync.Mutex
		seen map[string]bool
	}
}

// New: the content of a wiki on st, which keeps nothing yet, telling
// the layers above through hooks, with its access layer on st, whose two
// hooks are content's (catchUpTasks, carryTaskFiles); it panics on a hook
// that is nil, which would tell no one.
func New(st *store.Store, hooks Hooks) *Content {
	if hooks.TaskWritten == nil {
		panic("content.New: Hooks.TaskWritten is nil")
	}
	cn := &Content{
		Store: st,
		Hooks: hooks,

		GivenBases:   &baseList{Texts: map[string]string{}},
		WrittenBases: &baseList{Texts: map[string]string{}},

		NoshareCache:    map[string]pagefiles.NoshareEntry{},
		MetaCache:       map[string]pagefiles.PageMetaEntry{},
		WriteIndexFiles: true,
		freeOS:          func() { go debug.FreeOSMemory() },
	}
	cn.UploadTickets.ByHash = map[string]UploadTicket{}
	cn.Brought.By = map[string]string{}
	cn.CountsKept.Of = map[string]*tasklogic.UserCounts{}
	cn.Access = access.NewAccess(st, cn.catchUpTasks, cn.carryTaskFiles)
	cn.Kinds = embeds.Of(cn.taskKinds()...)
	return cn
}

// NewIn: the content of a new store of the empty folder dir (store.NewIn:
// pages as page files, settings as the settings file, the store's hooks
// committed, settingsSwapped and settingsTaken), made as New makes it; content's own tests
// make theirs with it (testContent), as the wiki's make theirs with
// NewWikiIn.
func NewIn(dir string, pages map[string]string, settings string, committed func(store.Commit), settingsSwapped func(), settingsTaken func(old, s *store.Settings), hooks Hooks) (*Content, error) {
	st, err := store.NewIn(dir, pages, settings, committed, settingsSwapped, settingsTaken)
	if err != nil {
		return nil, err
	}
	return New(st, hooks), nil
}
