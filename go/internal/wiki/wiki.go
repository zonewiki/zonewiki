// One wiki, as a running Zonewiki has it: the type Wiki, which holds what
// the process keeps of a wiki beside its files (the config from the
// environment, the settings in effect and their reloading, the page writes'
// locks, the page and search caches, the semantic index, the task store,
// sessions, throttles, connections, the morning mail's state, the usage
// counts, the watches), and NewWiki. A function that reaches any of it is a
// method of *Wiki in the file of its area, or of the web's *Server
// (server.go, as sv.wk) or the tools' *Tools (mcp.go, as tl.wk), or in
// package main a function that takes wk first; main makes the wiki the
// process serves, a test makes its own, and no variable holds one.

package wiki

import (
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
	"zonewiki/internal/semantic"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/taskfiles"
)

// Wiki is one wiki as Zonewiki serves it: what the process keeps of it
// beside the files in its folder (its config and settings, an index, a
// cache, a lock, a count). It is made by NewWiki and handed on as a
// pointer, never copied: its locks are its own.
//
// What a wiki keeps is a field here, not a variable at the top of a file
// (TestTheProcessKeepsNoNewState fails for a new one): a variable is the
// process's, so a test couldn't have a wiki of its own, what one test left
// would be what the next one finds, and two wikis in one process would
// share it.
//
// How code reaches it:
//
//   - A function that reaches a wiki's state, itself or through what it
//     calls, is a method of *Wiki, its receiver called wk: wk.CanSee(…),
//     wk.Cfg.Data. It lives in the file of its area, not here.
//   - A method of another type that reaches it takes wk *Wiki as its first
//     parameter (p.SeenBy(wk, user)). Where something else calls the method
//     by its name and can't hand it one (a template, the markdown library,
//     encoding/json), the value keeps its wiki in a field, set where the
//     value is made (APITask, ShownMention, the markdown renderer for the
//     length of a render).
//   - In the web (go/internal/web) the same holds one package up: a
//     function that reaches the wiki is a method of *Server (server.go),
//     its receiver called sv, and asks the wiki as sv.wk (sv.wk.CanSee(…))
//     and the web as sv (sv.pageViewOf(…)); a method of another type there
//     that calls one of them takes sv *Server first, and one that only asks
//     the wiki takes wk *Wiki. An operation has no server, so it can't call
//     a handler.
//   - In the tools (go/internal/mcp) it holds the same way: a function that
//     reaches the wiki is a method of *Tools (mcp.go), its receiver called
//     tl, and asks the wiki as tl.wk (tl.wk.CanSee(…)) and the tools as tl
//     (tl.readPage(…)). An operation has no tools, so it can't call a tool;
//     the web reaches them as sv.tools() (mcp.For).
//   - In package main (the flags, the start-up, the commands) a function
//     that reaches the wiki takes wk *Wiki as its first parameter
//     (userMain(wk, …)): package main is the top and keeps nothing of its
//     own, so it has no type.
//   - Every method is in its type's package, as Go wants: a method of Wiki,
//     Req or another of the wiki's types only here. What a package above
//     does with a value of the wiki is a function of its own that takes
//     the value first, or a method of its own type (sv.taskPlaces(rq)).
//   - No variable of the server's holds a wiki: main makes the one the
//     process serves, and a command works on that one. So a goroutine or a
//     timer has the wiki that started it, whatever else is served by the
//     time it runs.
//   - Nor does a variable of the tests': a test holds the wiki it works on
//     in a local, wk, from testWiki (or NewWiki, for one without a folder),
//     and hands it to the helpers it calls. When the test ends, what its
//     wiki still had running has ended.
//   - A field's zero value is ready to use where that can be; what has to
//     be made (a map, a sync.Cond on a field's lock, the task store) is
//     made in NewWiki.
type Wiki struct {
	// Semantic is the index ZONE_SEMANTIC_SEARCH turns on, nil when it is
	// off: then search is by keywords only and pages have no Related
	// section. Set once, before the wiki answers a request (main; a test,
	// before it searches); the index has its own locks.
	Semantic *semantic.Index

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
	// CommitMu: one commit at a time (GitCommit), and no commit while a
	// pack removes the loose objects it made superfluous (PackNow,
	// JoinPacks).
	CommitMu sync.Mutex
	// Packing: the commits since the last pack, and whether a pack or a
	// join runs now (Packing, gitstore.go); its own lock.
	Packing struct {
		sync.Mutex
		Commits int
		Running bool
	}
	// deletions: every page's latest deletion in the history and its
	// renames since (readDeletions), newest first (Sha the deleting or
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
	// linksMu with the file lock: one change of the welcome links at a
	// time, the server's and a command's (changeLinks).
	linksMu sync.Mutex
	// uploadMu keeps two uploads from writing one file at once.
	uploadMu sync.Mutex
	// unsavedFiles: the task folders that got their first file before any
	// task had their id (a new task's dialog pastes a file for the id it
	// made up, before its first Save), by id: who put it there, and when.
	// Until a task has the id its files are theirs alone (seesTaskFiles);
	// the record goes when the task is made (CreateTask), so the files are
	// its readers' from then on, and a task deleted for good leaves them to
	// no one (until an undo brings the task back). Kept in Zonewiki's
	// folder, out of git (.zone/unsaved-files.json); one older than
	// unsavedKept is forgotten (a dialog closed without a Save), and its
	// files are no one's. Its own lock.
	unsavedFiles struct {
		sync.Mutex
		path string // the file the records were read from (a test's wiki is another)
		by   map[string]unsavedFile
	}
	// mixedTaskPast: what the history holds in the main space's
	// _tasks/files/ from when every task's files were kept there, whatever
	// its space (mixedPast): closed to everyone. Read from
	// .zone/task-files-mixed.json, made from the history once git answers
	// whole (until then nil, and tried again after mixedPastRetry); and
	// what closedTaskFilesPast found of a version there, by its commit and
	// path. Its own lock.
	mixedTaskPast struct {
		sync.Mutex
		path     string // the file it was read from (a test's wiki is another)
		past     *taskFilesPast
		triedAt  time.Time // when git last failed to answer
		versions map[string]bool
	}
	// spoolMu: one mail is counted and written at a time, so the mail
	// folder never holds more than SpoolMax.
	spoolMu sync.Mutex
	// drafts: a page's file, as git names it (WikiRel) → the user whose
	// save last wrote it without a commit (the editor's auto-save, a ticked
	// checkbox), under draftsMu. In memory, as Zonewiki is one process;
	// after a restart an uncommitted file's author is unknown.
	draftsMu sync.Mutex
	drafts   map[string]string
	// givenBases, writtenBases: the texts handed out and the texts saves
	// wrote, by their hash, for a save from an older one to be merged from
	// (Bases, merge.go); each list has its own lock.
	givenBases, writtenBases *baseList
	// ImportsMu: the imports' folder lock, held to find, add and remove
	// one, never while unpacking or writing; busy: those being imported
	// now, which no sweep or Cancel removes meanwhile.
	ImportsMu struct {
		sync.Mutex
		Busy map[string]bool
	}
	// UploadTickets: the open upload tickets (UploadTicket, uploadtickets.go),
	// by the hash of each; its own lock.
	UploadTickets struct {
		sync.Mutex
		ByHash map[string]UploadTicket
	}

	// Page and search caches: what is read of the pages, the tasks and
	// the history, kept to be asked again.

	// wikiRoots: the wiki's folder, its symlinks followed (cfg.Data is so
	// from the start, but a test may set another), which SafePath finds
	// pages in (wikiRoot); its own lock.
	wikiRoots struct {
		sync.Mutex
		data, root string
	}
	// PageWalks counts IterPages' walks of the wiki (a test's measure).
	PageWalks atomic.Int64
	// SpacesLogReads counts SpacesChanges' reads of the spaces log (a
	// test's measure).
	SpacesLogReads atomic.Int64
	// noshareCache: the noshare tags of each page, by its file's mtime,
	// under noshareMu.
	noshareMu    sync.Mutex
	noshareCache map[string]noshareEntry
	// metaCache: per page, by its file's mtime: title, link targets, task
	// list embeds' params, and its summary once a folder lists it. Edits made outside the app show, as the mtime
	// changes. A page that is gone (deleted, renamed, moved) leaves the
	// cache when it is next asked for, or with the next look at every page
	// (prunePageMeta). metaMu locks it and metaPruned, prunePageMeta's last
	// look.
	metaMu     sync.Mutex
	metaCache  map[string]pageMetaEntry
	metaPruned time.Time
	// DocTexts: the texts of pages and sections read again from their
	// files, and the docs' texts squashed; its own lock.
	DocTexts TextCache
	// SearchDocCache: every page's BM25 doc (PageSearchDocs), until its
	// file changes; its own lock.
	SearchDocCache PageCache[*SearchDoc]
	// TaskDocs: every task's BM25 doc (TaskSearchDocs), kept task file by
	// task file, as of the task files' stamp key; under mu.
	TaskDocs struct {
		Mu    sync.Mutex
		key   string
		Docs  []*SearchDoc
		Files map[string]*taskDocFile // by the task file's path
		Done  bool
	}
	// viewTokens: the tokens of the task docs that are in no index file: a
	// user's own private tasks, and what changed since a place's base was
	// written. A layer is made again whenever one of its docs changes, and
	// a task's tokens come from its file: without this each of them read a
	// user's private archives again. Kept by the docs' keys (what their
	// tokens are made from), up to viewTokensMax tokens; past it, it starts
	// over. Its own lock.
	viewTokens tokenCache
	// SearchIndexCache, ChunkIndexCache: the page search's index and the
	// section index's (IndexCache), each with the name of its places'
	// files; each its own lock.
	SearchIndexCache, ChunkIndexCache IndexCache
	// ChunkDocCache: every page's sections as BM25 docs (ChunkDocs), until
	// its file changes; its own lock.
	ChunkDocCache PageCache[[]*SearchDoc]
	// queryLogMu: one line is written to the query log at a time
	// (LogQuery).
	queryLogMu sync.Mutex
	// PageReads counts the pages read from their files for search's docs
	// and their texts (a test's measure).
	PageReads atomic.Int64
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
		stamp    string // the reflog's stamp when head was asked (reflogStamp)
		Pages    map[string]lastCommit
		done     chan struct{} // closed when the scan of gen ended; nil before one started
		deadline time.Time     // how long a search waits for that scan
		broken   bool          // a scan failed: none again in this run (it would fail again)

		moves sync.Mutex // one look at the repository's moves at a time
	}
	// lastCommitGits counts the git processes LastCommits started, and
	// scannedCommits the commits their scans read (the tests' measures).
	lastCommitGits, scannedCommits atomic.Int64
	// PageChanges: the pages' ChangeFacts by slug. A gone page's entry
	// stays until the map is emptied, at changesMax. Its own lock.
	PageChanges struct {
		sync.Mutex
		Pages map[string]ChangeFacts
	}
	// ChangeLookups counts the times git was asked (the tests').
	ChangeLookups atomic.Int64
	// signedInCopies: how many times a move copied the settings to ask a
	// disabled or pending watcher as if signed in (signedIn: once a
	// watcher a move, not once a key).
	signedInCopies atomic.Int64
	// used: what the wiki holds, in bytes, as storage-max counts it: every
	// file in the data directory but .git/ and Zonewiki's own folder
	// (.zone/: the settings, the session key, the search's cache), which
	// the user doesn't control. Walked only when a write asks (CheckRoom),
	// and then at most once a minute (a walk takes milliseconds: 20,000
	// files in 10 ms); a write that adds a file adds it meanwhile (added),
	// so a burst of uploads can't slip past the limit. Its own lock.
	used struct {
		sync.Mutex
		bytes int64
		at    time.Time
	}
	// imports: the files the shared guides pull in, looked up at most once
	// a second (a walk of the wiki's folders): CanWrite asks for every page
	// of a list. Its own lock.
	imports struct {
		sync.Mutex
		at      time.Time
		files   map[string]bool
		reading GuideReading
	}
	// guidePulls: the pages the wiki's guide pulls in (wikiGuidePulls),
	// which are its place: looked up at most once a second (the guide's
	// files at the top and what they import, no walk), as PlaceOf asks for
	// every page outside spaces/. Its own lock, apart from imports', whose
	// walk asks PlaceOf.
	guidePulls struct {
		sync.Mutex
		at      time.Time
		slugs   map[string]bool
		reading GuideReading
	}

	// People: their sessions and sign-ins, what slows down or caps what
	// they try, their connections, mails and watches, and the wiki's use.

	// SessionKey: the key session cookies are signed with (SecretKey), set
	// in main before the wiki answers a request.
	SessionKey []byte
	// LoginThrottle slows down a guesser of passwords, MCPThrottle one of
	// MCP tokens (Throttle); each its own lock.
	LoginThrottle, MCPThrottle *Throttle
	// Forwarders: the untrusted peers that sent X-Forwarded-For, said once
	// each.
	Forwarders struct {
		sync.Mutex
		Seen map[netip.Addr]bool
	}
	// RefusedHosts: the names a request was refused for, each told to the
	// log once (hostRefused), the first hostsLogMax.
	RefusedHosts struct {
		sync.Mutex
		Seen map[string]bool
	}
	// SignedOut: the sessions signed out, by id, each with the time until
	// which it is kept; in memory as the file at path has them (only the
	// server writes it).
	SignedOut struct {
		sync.Mutex
		Path  string
		Until map[string]time.Time
	}
	// SignupsByClient, SignupsInAll: the mails sent for sign-ups in the last
	// hour, per client and in all (signupsPerClient, signupsPerHour).
	SignupsByClient, SignupsInAll *hourlyCap
	// removedMu with the file lock: one change of the removed users' file
	// at a time, the server's and a command's.
	removedMu sync.Mutex
	// linksMade: the welcome links each admin made in the last hour, at
	// most LinksPerHour.
	linksMade *hourlyCap
	// WelcomeThrottle: a client trying links that don't work is slowed down
	// as one guessing passwords.
	WelcomeThrottle *Throttle
	// SpaceNameThrottle: a client asking for space names that are taken is
	// slowed down as one guessing passwords: "taken" tells that a space of
	// the name is or was.
	SpaceNameThrottle *Throttle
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
	// ConfirmsMu with the file lock: one count of the confirmation links
	// sent at a time (countConfirm).
	ConfirmsMu sync.Mutex
	// digestState: .zone/digest.json, user → digestSent. Lost with Zonewiki's
	// folder, the next morning's mail tells of the last day.
	digestState struct {
		sync.Mutex
		dir string
		by  map[string]digestSent
	}
	// DigestsRunning: the morning's mails are being made or sent: Zonewiki
	// doesn't exit for being idle meanwhile (idleLongEnough).
	DigestsRunning atomic.Bool
	// DigestsSent: told when a run of the morning's mails looked into
	// someone, so that a Zonewiki nobody asked counts its minute to sleep
	// from then (the web's idle exit, exitWhenIdle). Set once, where main
	// makes the web's server (New), before the mails' loop starts
	// (StartDigests); nil where no server was made, as in most tests:
	// then no one is told.
	DigestsSent func()
	// digestKick: the loop looks again now instead of within the minute: the
	// settings changed (an address was confirmed, the wiki's timezone set).
	digestKick chan struct{}
	// wakeWritten: what .zone/wake holds, as this Zonewiki last left it ("":
	// no file), so a minute that changes nothing writes nothing.
	wakeWritten struct {
		sync.Mutex
		dir, line string
		known     bool
	}
	// UsageStats: the counts in memory, as the files have them plus what
	// came since the last write. on: this process serves the wiki (a
	// command's commits, a test's, count nothing). seen: each user's last
	// active day ("" is the one person of a wiki without users).
	UsageStats struct {
		sync.Mutex
		on      bool
		dir     string
		Days    map[string]*UsageDay
		Seen    map[string]string
		dirty   bool
		flushed time.Time
		failed  bool // the last write failed, and it was said
	}
	// watchStore: every user's watches, read once for a wiki's folder and
	// written when one changes. Lost with Zonewiki's folder, nobody watches
	// anything, and nothing else happens.
	watchStore struct {
		sync.Mutex
		dir string
		by  map[string]*Watched
		// unread: the users whose file was there and couldn't be read,
		// which no write goes over (changeWatches), with when it was last
		// tried.
		unread map[string]time.Time
		// follows: who follows which list, built from by when asked
		// (listFollowsLocked) and dropped when by changes.
		follows *listFollowIndex
	}
	// settingsAuthor: who made the settings change being reloaded, so its
	// line in the log names them (tookSettings); "" for a change by hand or
	// a command.
	settingsAuthor atomic.Pointer[string]

	// Tasks: the task store, and what is kept beside the task files of who
	// saw and brought in which tasks, of the counts shown, and of the task
	// files' setup.

	// TaskFiles: the wiki's task files (package taskfiles): where they are,
	// reading them, and writing them under their lock. What the store needs
	// of Zonewiki it is handed by newTaskStore: the wiki's folder, its users,
	// who may write, the clock, and how a write is committed.
	TaskFiles *taskfiles.Store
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
		version map[string]int64           // user → their looks since Zonewiki started (KeptCounts)
	}
	// seenWrite: one write of a user's file at a time.
	seenWrite sync.Mutex
	// brought: the tasks a user brought in with an import (apiImport), which
	// its undo deletes again though others made them, by id; in memory, the
	// oldest forgotten past broughtMax.
	brought struct {
		sync.Mutex
		by    map[string]string // task id → who imported it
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
	countsKept struct {
		sync.Mutex
		of map[string]*userCounts
	}
	// TasksSetUp: the wiki whose task files this run set up (SetUpTasks), so
	// its mark may follow Zonewiki's commits; the commit it moves to next,
	// and the timer that moves it.
	TasksSetUp struct {
		sync.Mutex
		Wiki, commit string
		Timer        *time.Timer
	}

	// spaceLists: the made spaces' lists by name, and the look at the
	// files they were read with (spaceListNames, tasklists.go): what a
	// commit message names only to who sees a space's tasks (HideNames),
	// asked for every commit shown. Replaced whole.
	spaceLists atomic.Pointer[spaceListBook]

	// The settings: those in effect, their reloading when the file
	// changes, and the wait for the requests running before a change takes
	// effect (configfile.go).

	// Current: the settings in effect, which Settings() reads; a change
	// replaces them whole (betweenRequests, EndRequest).
	Current atomic.Pointer[Settings]
	// reloadMu locks what the reload (ReloadSettings, which looks at the
	// file at most every ReloadEvery) keeps of the file: lastLook, its last
	// look, and lastStat. settingsErr: why the file's last change wasn't
	// taken (SettingsError).
	reloadMu    sync.Mutex
	lastLook    time.Time
	lastStat    os.FileInfo // the file as last read; nil: there was none
	settingsErr atomic.Pointer[string]
	// The wait for the requests running (BeginRequest, EndRequest,
	// betweenRequests: a change takes effect only when none is): FlightMu
	// locks InFlight, the requests running, waiting and waits; flightDone,
	// on FlightMu, is broadcast when the last one ends or a wait's time is
	// up.
	FlightMu   sync.Mutex
	flightDone *sync.Cond
	InFlight   int
	waiting    *Settings // a change waiting for the requests running; the newest
	waits      int       // the waits begun (betweenRequests): which one is current
	// Draining: the waits running, each until it put its change in effect
	// (or another did): a test's folder goes only after them (testWiki),
	// since what a change does besides (tookSettings) reads cfg.
	Draining sync.WaitGroup

	// Clock: the time a test wants it to be (now, clock.go); nil, as it
	// is but in a test: the machine's.
	Clock func() time.Time

	// The configuration (config.go).

	// Cfg: what is fixed for the process, from the environment (Config),
	// among it Data, the wiki's folder. nil in a new wiki: it is set once,
	// before the wiki answers anything (main, a command, a test's
	// testWiki).
	Cfg *Config
}

// NewWiki: a wiki that keeps nothing yet.
func NewWiki() *Wiki {
	wk := &Wiki{
		drafts:       map[string]string{},
		givenBases:   &baseList{texts: map[string]string{}},
		writtenBases: &baseList{texts: map[string]string{}},

		noshareCache:     map[string]noshareEntry{},
		metaCache:        map[string]pageMetaEntry{},
		SearchIndexCache: IndexCache{File: "pages.idx"},
		ChunkIndexCache:  IndexCache{File: "sections.idx"},
		WriteIndexFiles:  true,
	}
	wk.UploadTickets.ByHash = map[string]UploadTicket{}
	wk.PageChanges.Pages = map[string]ChangeFacts{}

	wk.LoginThrottle, wk.MCPThrottle = NewThrottle(), NewThrottle()
	wk.Forwarders.Seen = map[netip.Addr]bool{}
	wk.RefusedHosts.Seen = map[string]bool{}
	wk.SignupsByClient, wk.SignupsInAll = newHourlyCap(signupsPerClient), newHourlyCap(signupsPerHour)
	wk.linksMade = newHourlyCap(LinksPerHour)
	wk.WelcomeThrottle = NewThrottle()
	wk.SpaceNameThrottle = NewThrottle()
	wk.AuthCodes.ByHash = map[string]AuthCode{}
	wk.digestKick = make(chan struct{}, 1)

	wk.TaskFiles = wk.newTaskStore()
	wk.brought.by = map[string]string{}
	wk.countsKept.of = map[string]*userCounts{}

	wk.flightDone = sync.NewCond(&wk.FlightMu)
	return wk
}

// NewWikiIn: a new Wiki of the empty folder dir, which it fills first: each
// of pages (slug → text) as a page's file, and settings as the wiki's
// settings file. The wiki is opened as eval opens one (LoadConfig, its
// settings taken), with ZONE_DATA set to dir and nothing else of the
// environment, and without git. The tests of every package make their
// wikis with it (testWiki, wikitest.New), so each makes its wiki the same
// way; Settle ends what such a wiki still has running.
func NewWikiIn(dir string, pages map[string]string, settings string) (*Wiki, error) {
	for slug, text := range pages {
		p := filepath.Join(dir, filepath.FromSlash(slug)+".md")
		_ = os.MkdirAll(filepath.Dir(p), 0o777)
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			return nil, err
		}
	}
	if err := settingsfile.Write(filepath.Join(dir, ".zone", "config"), settings); err != nil {
		return nil, err
	}
	wk := NewWiki()
	c, s, err := wk.LoadConfig(func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] })
	if err != nil {
		return nil, err
	}
	c.GitEnabled = false
	wk.Cfg = c
	wk.Current.Store(s)
	return wk, nil
}

// Settle: what the wiki still has running ended, so that its folder can
// go: a pack a commit started (packSoon), waited for up to ten seconds, and
// a settings change waiting for the requests running; the mark that
// follows a commit of task files (noteTaskCommit) is not written.
func (wk *Wiki) Settle() {
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		wk.Packing.Lock()
		running := wk.Packing.Running
		wk.Packing.Unlock()
		if !running || time.Now().After(end) {
			break
		}
	}
	wk.Draining.Wait()
	wk.TasksSetUp.Lock()
	wk.TasksSetUp.Wiki = ""
	if wk.TasksSetUp.Timer != nil {
		wk.TasksSetUp.Timer.Stop()
	}
	wk.TasksSetUp.Unlock()
}
