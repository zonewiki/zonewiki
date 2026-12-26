// What pages and tasks of the wiki both rest on (package shared, below
// package content, which embeds it): the type Shared, which holds what
// the process keeps of it beside the files (the store, the access layer,
// the page writes' lock, the upload tickets, the watches), and New, which
// makes it.

package shared

import (
	"sync"
	"sync/atomic"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/store"
)

// Shared is what a wiki's pages and tasks both rest on: the wiki's store
// and access layer and what the process keeps beside the files for both.
// Made by New, one for a Content, embedded in it, in its Pages and
// in its Tasks, and handed on as a pointer, never copied: its locks are
// its own.
// Open to content, pages and tasks, which embed it, and the wiki, whose
// field holds the same one.
//
//zone:door content pages tasks wiki
type Shared struct {
	// Store: the wiki's store (package store): its commits, settings,
	// config, clock and usage. Embedded, so its fields and methods are
	// content's (cn.Cfg, cn.Settings()); the wiki reaches them on its own
	// field Store (wk.Store.Cfg); made by NewWiki, with the wiki's hooks.
	*store.Store

	// Access: the wiki's access layer (access.Access, internal/access/accessstruct.go): who may
	// see and write what, and what it keeps for that. Embedded, so its
	// fields and methods are content's (cn.TaskFiles), and the wiki holds
	// it as its field Access (wk.Access.CanSee(…)); made on the same Store.
	*access.Access

	// pagesMu: one write to pages at a time, from the reads it decides on
	// (does the page exist, has it changed since the editor loaded it, what
	// text does an edit start from) to its commit, as TaskFiles' lock is for
	// the task files: two writes to one page at once would otherwise lose
	// one of them. The doors take it, not the operations, as a route's
	// checks before its operation count too: the routes that write pages
	// through writesPages, the MCP tools that do in callMCPTool
	// (ToolWritesPages in ToolTable; one with a Look only once it has searched), an upload's store (saveUpload), a
	// task import (tasksRoutes), so none lands in a space while
	// it is ended (EndSpaceOp). Taken only through WithPagesLocked, which
	// hands its callback a PagesHeld (pagesheld.go). Go's mutex isn't reentrant:
	// code under it never takes it again. Lock order: pagesMu, then
	// TaskFiles' lock (a rename's links in tasks, an upload to a task),
	// then CommitMu; the store's ReloadMu before TaskFiles' lock (a deletion
	// for good holds both), never under it, and never pagesMu under ReloadMu (a page write takes ReloadMu under pagesMu).
	pagesMu sync.Mutex
	// UploadTickets: the open upload tickets (UploadTicket, uploadtickets.go),
	// by the hash of each; its own lock.
	UploadTickets struct {
		sync.Mutex
		ByHash map[string]UploadTicket
	}
	// signedInCopies: how many times a move copied the settings to ask a
	// disabled or pending watcher as if signed in (signedIn: once a
	// watcher a move, not once a key).
	SignedInCopies atomic.Int64
	// watchStore: every user's watches, read once for a wiki's folder and
	// written when one changes. Lost with Zonewiki's folder, nobody watches
	// anything, and nothing else happens.
	WatchStore struct {
		sync.Mutex
		dir string
		By  map[string]*Watched
		// unread: the users whose file was there and couldn't be read,
		// which no write goes over (ChangeWatches), with when it was last
		// tried; "": the folder, which couldn't be listed (loadWatches).
		unread map[string]time.Time
		// said: what the log has of a user's change that couldn't be
		// written (writeWatches).
		said oplog.Said
		// follows: who follows which list, built from by when asked
		// (ListFollowsLocked) and dropped when by changes.
		follows *listFollowIndex
	}
	// skipsLogged: the entries a listing of the pages skipped that the log
	// named already (logSkipped), at most maxSkipsLogged of them.
	skipsLogged struct {
		sync.Mutex
		seen map[string]bool
	}
}

// New: what pages and tasks rest on, on st, which keeps nothing yet,
// with its access layer on st, whose two hooks are catchUp (the tasks'
// catch-up, which New hands in) and carryTaskFiles.
// Only content makes the wiki's one: a second would have its own page
// writes' lock (WithPagesLocked), upload tickets and watches, so its writes
// would race the wiki's under no common lock.
// Open to content for that, and to the tests of pages and tasks, which make
// one of their own test store.
//
//zone:door content pages_test tasks_test
func New(st *store.Store, catchUp func(paths []string) error) *Shared {
	sh := &Shared{Store: st}
	sh.UploadTickets.ByHash = map[string]UploadTicket{}
	sh.Access = access.NewAccess(st, catchUp, sh.carryTaskFiles)
	return sh
}
