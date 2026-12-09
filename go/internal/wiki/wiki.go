// One wiki, as a running Zonewiki has it: the type Wiki, which holds what
// the process keeps of a wiki beside its files (the search caches, the
// semantic index, sessions, throttles, the morning mail's state) and
// embeds its Content (contentstruct.go: the page writes' locks, the page
// and task caches, the watches, on the store's config, settings and usage
// and the access layer's task store and connections), and NewWiki, which
// makes it of every layer's parts. A function that reaches a wiki's state
// is a method of its layer's type in the file of its area, the receiver
// named for the layer: of the store's *Store (package store) as st, which
// the store's files keep to (they name no Wiki), of *Content as cn in
// content's files (the layers tasks and pages), which name no Wiki either,
// of *Wiki as wk above them, or of the web's *Server (server.go, as sv.wk)
// or the tools' *Tools (mcp.go, as tl.wk), or in package main a function
// that takes wk first; main makes the wiki the process serves, a test makes
// its own, and no variable holds one.

package wiki

import (
	"sync"
	"sync/atomic"
	"time"
	"zonewiki/internal/content"
	"zonewiki/internal/semantic"
	"zonewiki/internal/store"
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
//     calls, is a method of its layer's type, the receiver named for the
//     layer: of *Store, called st, in the store's files (st.Cfg.Data,
//     st.Settings()), which reach nothing of Wiki; of *Access, called ac,
//     in the access layer's files (ac.TaskFiles, ac.Sees(…), and the
//     store's as ac.Cfg.Data), which reach nothing of Wiki either; of
//     *Content, called cn, in content's files (cn.PagesMu, cn.CanSee(…)),
//     which reach nothing of Wiki either; of *Wiki, called wk, above them
//     (wk.CanSee(…), and the store's as wk.Cfg.Data). It lives in the file
//     of its area, not here.
//   - A method of another type that reaches it takes wk *Wiki as its first
//     parameter (p.SeenBy(wk, user)), or cn *Content in content's files
//     (rq.PageFiles(cn); a caller above hands it wk.Content). Where
//     something else calls the method by its name and can't hand it one (a
//     template, the markdown library, encoding/json), the value keeps its
//     wiki or content in a field, set where the value is made (APITask,
//     ShownMention, the markdown renderer for the length of a render).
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
//     be made (a map, a channel) is made in NewWiki, content's in
//     content.New, access's (the task store) in NewAccess, and the store's
//     (the drafts map, a sync.Cond on a lock) in store.New.
type Wiki struct {
	// Content: the wiki's pages and tasks (Content, contentstruct.go), with
	// the store and the access layer it embeds. Embedded, so its fields and
	// methods are the wiki's, and the store's and access's through it
	// (wk.PagesMu, wk.Cfg, wk.TaskFiles, wk.CanSee(…)); made by NewWiki.
	*content.Content

	// Semantic is the index ZONE_SEMANTIC_SEARCH turns on, nil when it is
	// off: then search is by keywords only and pages have no Related
	// section. Set once, before the wiki answers a request (main; a test,
	// before it searches); the index has its own locks.
	Semantic *semantic.Index

	// Page writes: the locks, and what waits for a write.

	// linksMu with the file lock: one change of the welcome links at a
	// time, the server's and a command's (changeLinks).
	linksMu sync.Mutex
	// ImportsMu: the imports' folder lock, held to find, add and remove
	// one, never while unpacking or writing; busy: those being imported
	// now, which no sweep or Cancel removes meanwhile.
	ImportsMu struct {
		sync.Mutex
		Busy map[string]bool
	}

	// Page and search caches: what is read of the pages, the tasks and
	// the history, kept to be asked again.

	// SpacesLogReads counts SpacesChanges' reads of the spaces log (a
	// test's measure).
	SpacesLogReads atomic.Int64
	// DocTexts: the texts of pages and sections read again from their
	// files, and the docs' texts squashed; its own lock.
	DocTexts TextCache
	// SearchDocCache: every page's BM25 doc (PageSearchDocs), until its
	// file changes; its own lock.
	SearchDocCache PageCache[*SearchDoc]
	// TaskDocs: every task's BM25 doc (TaskSearchDocs), each made of its
	// task's record, as of the records it was made of (of); under Mu, which
	// is taken before TaskRecs.Mu, never after.
	TaskDocs struct {
		Mu   sync.Mutex
		of   []*content.TaskRecord
		Docs []*SearchDoc
		Done bool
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

	// People: their sessions and sign-ins, what slows down or caps what
	// they try, their connections, mails and watches, and the wiki's use.

	// SessionKey: the key session cookies are signed with (store.SecretKey), set
	// in main before the wiki answers a request.
	SessionKey []byte
	// SignupsByClient, SignupsInAll: the mails sent for sign-ups in the last
	// hour, per client and in all (signupsPerClient, signupsPerHour).
	SignupsByClient, SignupsInAll *hourlyCap
	// ResetsByClient: the asks for a reset link by mail in the last hour,
	// per client (resetsPerClient; forgot.go, forgotweb.go).
	ResetsByClient *hourlyCap
	// removedMu with the file lock: one change of the removed users' file
	// at a time, the server's and a command's.
	removedMu sync.Mutex
	// linksMade: the welcome links each admin made in the last hour, at
	// most LinksPerHour.
	linksMade *hourlyCap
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
}

// Asks for a reset link by mail a client makes in an hour, at most,
// whoever they name (Wiki.ResetsByClient, in memory: a restart forgets): so
// one visitor can't spend the wiki's hourly cap (resetsPerWikiHour in
// forgotweb.go) and keep every user's link back.
const resetsPerClient = 5

// NewWiki: a wiki that keeps nothing yet.
func NewWiki() *Wiki {
	wk := &Wiki{
		SearchIndexCache: IndexCache{File: "pages.idx"},
		ChunkIndexCache:  IndexCache{File: "sections.idx"},
	}
	st := store.New(wk.committed, wk.settingsTaken)
	wk.Content = content.New(st, content.Hooks{TaskWritten: wk.taskWritten})

	wk.SignupsByClient, wk.SignupsInAll = newHourlyCap(signupsPerClient), newHourlyCap(signupsPerHour)
	wk.linksMade = newHourlyCap(LinksPerHour)
	wk.ResetsByClient = newHourlyCap(resetsPerClient)
	wk.digestKick = make(chan struct{}, 1)

	return wk
}

// NewWikiIn: a new Wiki of the empty folder dir, which it fills first: each
// of pages (slug → text) as a page's file, and settings as the wiki's
// settings file. The wiki is opened as eval opens one (LoadConfig, its
// settings taken), with ZONE_DATA set to dir and nothing else of the
// environment, and without git (store.NewIn, with NewWiki's hooks; its
// store takes the place of NewWiki's, in the wiki and in its access
// layer, before anything uses it: nothing NewWiki makes may hold its own
// store). The tests of every package make their wikis with it (testWiki,
// wikitest.New), so each makes its wiki the same way; Settle ends what
// such a wiki still has running.
func NewWikiIn(dir string, pages map[string]string, settings string) (*Wiki, error) {
	wk := NewWiki()
	st, err := store.NewIn(dir, pages, settings, wk.Store.Committed, wk.Store.SettingsTaken)
	if err != nil {
		return nil, err
	}
	wk.Content.Store, wk.Access.Store = st, st
	return wk, nil
}

// Settle: what the wiki still has running ended, so that its folder can
// go: a pack a commit started (packSoon), waited for up to ten seconds, and
// a settings change waiting for the requests running; the mark that
// follows a commit of task files (NoteTaskCommit) is not written.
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
	wk.EndTasksMark()
}
