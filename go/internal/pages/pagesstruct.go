// The wiki's pages (package pages, which Content embeds): the type Pages,
// which holds what the process keeps of them beside their files (the
// page and meta caches, the deleted pages, the bases of a merge, the last
// commits), and New, which makes it.

package pages

import (
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"
	"zonewiki/internal/embeds"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// Pages is a wiki's pages: what the process keeps of them beside the
// files, on what they share with the tasks (Shared). Made by New,
// embedded in Content, and handed on as a pointer, never copied: its
// locks are its own.
// Open to content, which embeds it, and the wiki, whose field holds the same
// one.
//
//zone:door content wiki
type Pages struct {
	*shared.Shared

	// Kinds: the kinds of embed a page's text may hold (package embeds),
	// the tasks' two (TaskKinds), made by New: the pages reach them
	// through it, as a moved page keeps its lists (Kinds.Rewrite).
	Kinds *embeds.Kinds
	// deletions: every page's latest deletion in the history and its
	// renames since (deletedPagesOf), newest first (Sha the deleting or
	// renaming commit, Title not yet known), as read up to the
	// commit head of its history (wiki: cfg.Data then), by the part of the
	// wiki they lay in (PastFolders' folders; "" the whole); and the
	// titles found so far, by parent and slug. ListDeletedPages reads the
	// history once and after that only what was committed since: a look for
	// deletions reads every commit of it, which takes seconds in a long one
	// (3 s at 200,000 commits), and the commit-graph's filters can't help a
	// log of every path. Its own lock.
	deletions struct {
		sync.Mutex
		wiki   string
		stores map[string]*storeDeletions // each part's deleted pages, as of its history's head
		titles map[string]string
	}
	// givenBases, writtenBases: the texts handed out and the texts saves
	// wrote, by their hash, for a save from an older one to be merged from
	// (Bases, merge.go); each list has its own lock.
	GivenBases, WrittenBases *baseList
	// NoshareCache: whether a noshare tag hides each page, by the store's
	// stamp of the text read, all judged by the settings noshareUnder;
	// both under noshareMu, and used only where noshareKeptFor says so.
	noshareMu    sync.Mutex
	NoshareCache map[string]pagefiles.NoshareEntry
	noshareUnder *people.Settings
	// metaCache: per page, by the store's stamp of the text read: title,
	// link targets, task list embeds' params, and its summary once a folder
	// lists it. Edits made outside the app show, as the stamp changes. A page that is gone (deleted, renamed, moved) leaves the
	// cache when it is next asked for, or with the next look at every page
	// (prunePageMeta). MetaMu locks it and metaPruned, prunePageMeta's last
	// look.
	MetaMu     sync.Mutex
	MetaCache  map[string]pagefiles.PageMetaEntry
	metaPruned time.Time
	// metaFreed: whether a fill of MetaCache (FillPageMeta) has once
	// started FreeOS, under MetaMu. FreeOS: starts a collection that hands
	// the fill's garbage back to the system (debug.FreeOSMemory in a
	// goroutine), so that the start's fill doesn't set the heap the idle
	// process keeps; a test counts it.
	metaFreed bool
	freeOS    func()
	// LastCommits: the pages' last commits by their paths in git, as of
	// each store's head (at).
	LastCommits struct {
		sync.RWMutex
		Wiki  string                      // the wiki they are of (cfg.Data then)
		at    map[storage.StoreKey]lastAt // each store's head and stamp they are as of
		Pages map[string]history.LastCommit
		// guides: the keys of Pages with a guide's name, wherever they are
		// (access.GuideAtTop of the last part): written with Pages alone
		// (takeLast, dropLast), so the news of the guides, asked on every
		// page by every user, walks these and not every page (GuideCommits).
		guides map[string]bool
		// first: of a page whose last commit was its repository's first
		// when its store was scanned, the last-change table's row
		// (lastChangeRows), shown in its place while Pages still has that commit.
		first map[string]firstChange
		// done: closed when the scan filling them ended, nil before one
		// started; what a scan or a look begun under another reads is dropped.
		done     chan struct{}
		deadline time.Time // how long a search waits for that scan
		// unread: the stores something couldn't be read of, each with
		// when it is tried again; again: closed when the look at them
		// that runs now ended, nil while none runs (lastchangeagain.go).
		unread map[storage.StoreKey]unreadStore
		// marks: the wiki's stores as at and unread know them, each with
		// its mark (Access.HistoryMarks): under another it is forgotten.
		marks map[storage.StoreKey]uint64
		again chan struct{}

		moves sync.Mutex // one look at the repository's moves at a time
	}
	// sharesMade: the share links each user made in the last hour, at most
	// ShareLinksPerHour.
	sharesMade *shared.HourlyCap
	// editing: who has which page's editor open, on which section and in
	// which line (SeenEditing, editingNow, EditingAt; editing.go), in
	// memory only: after a
	// restart the next polls fill it again. Its own lock.
	editing editingMap
	// shareSaid: what the log was told can't be looked at of what share links
	// show (shareReachOne, fileServed), and of the links themselves (by "":
	// shareFound), as strangers may ask again and again.
	shareSaid oplog.Said
	// lastCommitGits counts the git processes LastCommits started, and
	// scannedCommits the commits their scans read (the tests' measures).
	lastCommitGits, scannedCommits atomic.Int64
}

// New: the pages on sh, which keep nothing yet, whose texts may hold
// the embeds of kinds.
// Only content makes the wiki's one: a second would have its own page
// caches and edit bases, which the wiki's writes don't keep current.
//
//zone:door content
func New(sh *shared.Shared, kinds *embeds.Kinds) *Pages {
	return &Pages{
		Shared: sh,
		Kinds:  kinds,

		GivenBases:   &baseList{Texts: map[string]string{}},
		WrittenBases: &baseList{Texts: map[string]string{}},

		sharesMade: shared.NewHourlyCap(ShareLinksPerHour),

		NoshareCache: map[string]pagefiles.NoshareEntry{},
		MetaCache:    map[string]pagefiles.PageMetaEntry{},
		freeOS:       func() { go debug.FreeOSMemory() },
	}
}
