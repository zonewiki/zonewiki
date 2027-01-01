// One wiki, as a running Zonewiki has it: the type Wiki, which holds what
// the process keeps of a wiki beside its files (the session key, the
// imports' lock) and each of its layers as a named field, spelled one way
// (wk.Access.X, not wk.Shared.X): its Store (package store: the config,
// settings and usage, the folder's files and git), its Access (package
// access: the task store and connections) on it, its Shared (package
// shared: the page writes' lock, the watches) on that, its Pages and
// Tasks (packages pages and tasks: the page and task caches) on Shared,
// and its Content (package content) of those,
// its Search on the same Content (package search: the semantic index, the
// search caches), its News on it too (package news: the morning mail's
// state) and its Spaces on it and the News (package spaces: the links'
// and removed users' locks, the hourly caps), and NewWiki, which makes it
// of every layer's parts. A function that reaches a wiki's state is a
// method of its layer's type in the file of its area, the receiver named
// for the layer: of the store's *Store (package store) as st, which the
// store's files keep to (they name no Wiki), of *Content as cn in
// content's files (the layers tasks and pages), which name no Wiki either,
// of *Search as sr in search's files, of *News as nw in news's, which
// don't either, of *Spaces as sps in the spaces files (which name no Wiki
// today; their own package holds it once they move), of *Wiki as wk above
// them, or of the web's
// *Server (server.go, as sv.wk) or the tools' *Tools (mcp.go, as tl.wk),
// or in package main a function that takes wk first; main makes the wiki
// the process serves, a test makes its own, and no variable holds one.

package wiki

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/clientregex"
	"zonewiki/internal/content"
	"zonewiki/internal/news"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pages"
	"zonewiki/internal/people"
	"zonewiki/internal/search"
	"zonewiki/internal/shared"
	"zonewiki/internal/slots"
	"zonewiki/internal/spaces"
	"zonewiki/internal/store"
	"zonewiki/internal/tasks"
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
//     content's by its files' layer, which reach nothing of Wiki either:
//     *Shared, called sh (sharedstruct.go: sh.UploadTickets, sh.CanSee(…)),
//     *Pages, called pg, and *Tasks, called tk, which embed it, and
//     *Content, called cn, in the files that work on both; of *Search, called sr, in
//     search's files (searchstruct.go: sr.SearchIndexCache, sr.CanSee(…)),
//     which reach nothing of Wiki either; of *News, called nw, in news's
//     files (newsstruct.go: nw.digestState, nw.CanSee(…)), which reach
//     nothing of Wiki either; of *Spaces, called sps, in spaces' files
//     (spacesstruct.go: sps.linksMu, sps.CanSee(…)), which reach nothing
//     of Wiki either; of *Wiki, called wk, above them
//     (wk.Access.CanSee(…), and the store's as wk.Store.Cfg.Data). It lives in the file
//     of its area, not here.
//   - A method of another type that reaches it takes wk *Wiki as its first
//     parameter, or sh *Shared, pg *Pages or tk *Tasks in content's files
//     by their layer (rq.PageFiles(sh); a caller above hands it
//     wk.Shared), or sr *Search in search's
//     (p.SeenBy(sr, user); a caller above hands it wk.Search), or nw *News
//     in news's (changesSince(w, nw, …); a caller above hands it wk.News),
//     or sps *Spaces in spaces' (c.Take(sps, key); a caller above hands it
//     wk.Spaces).
//     Where something else calls the method by its name and can't hand it
//     one (a template, the markdown library, encoding/json), the value
//     keeps its wiki, content, news or spaces in a field, set where the
//     value is made (APITask, ShownMention, ShownAsk, the markdown renderer
//     for the length of a render).
//   - In the web (go/internal/web) the same holds one package up: a
//     function that reaches the wiki is a method of *Server (server.go),
//     its receiver called sv, and asks the wiki as sv.wk
//     (sv.wk.Access.CanSee(…)) and the web as sv (sv.pageViewOf(…)); a method of another type there
//     that calls one of them takes sv *Server first, and one that only asks
//     the wiki takes wk *Wiki. An operation has no server, so it can't call
//     a handler.
//   - In the tools (go/internal/mcp) it holds the same way: a function that
//     reaches the wiki is a method of *Tools (mcp.go), its receiver called
//     tl, and asks the wiki as tl.wk (tl.wk.Access.CanSee(…)) and the
//     tools as tl (tl.readPage(…)). An operation has no tools, so it can't call a tool;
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
//     content.New, news's (its kick) in news.New, spaces' (the hourly
//     caps) in spaces.New, access's (the task store) in NewAccess, and the store's
//     (the drafts map, a sync.Cond on a lock) in store.New.
type Wiki struct {
	// Content: the wiki's pages and tasks (Content, contentstruct.go), with
	// the store and the access layer it embeds. A named field, not
	// embedded: its own fields and methods are reached through it, its
	// layers' through Wiki's named fields (wk.Store.Cfg, wk.Shared.WithPagesLocked(…),
	// wk.Access.CanSee(…)), and a door names its package's types and
	// functions as content.X; set by assemble.
	Content *content.Content

	// Store: the wiki's store (package store: its folder's files, the
	// config, settings and usage), the one *store.Store every layer holds
	// (TestEveryLayerHoldsTheOneStore). A named field: its fields and
	// methods are reached through it (wk.Store.Cfg, wk.Store.Settings(),
	// wk.Store.Now()), and a door names of its package only the names
	// marked //zone:door (storedoors_guard_test.go); set by assemble.
	Store *store.Store

	// Shared: what the wiki's pages and tasks rest on (package shared: the
	// page writes' lock, the upload tickets, the watches), the *shared.Shared
	// its Content embeds, held here by name too: its fields and methods are
	// reached through it (wk.Shared.WithPagesLocked(…), wk.Shared.UploadPath(…)), and a
	// door names its package's types and functions as shared.X; set by
	// assemble.
	Shared *shared.Shared

	// Access: the wiki's access layer (package access: who may see and
	// write what, the grants, the task store and connections), the
	// *access.Access its Shared embeds, held here by name too: its fields
	// and methods are reached through it (wk.Access.TaskFiles,
	// wk.Access.CanSee(…)), and a door names its package's types and
	// functions as access.X; set by assemble.
	Access *access.Access

	// Pages: the wiki's pages (package pages: the page caches, the bases
	// of an edit), Content's own. A named field: its fields and methods
	// are reached through it (wk.Pages.PageText(…)), and a door names its
	// package's types and functions as pages.X; set by assemble.
	Pages *pages.Pages

	// Search: the wiki's search (package search: the semantic index, the
	// docs' and indexes' caches) on the same Content. A named field, not
	// embedded: its fields and methods are reached through it
	// (wk.Search.Semantic, wk.Search.Retrieve(…)), and a door names its
	// package's types and functions as search.X; made by NewWiki.
	Search *search.Search

	// Tasks: the wiki's tasks (package tasks), the *tasks.Tasks its
	// Content embeds, held here by name too: its fields and methods are
	// reached through it (wk.Tasks.CreateTask(…), wk.Tasks.CheckListRename(…)), and a
	// door names its package's types and functions as tasks.X; set by
	// assemble.
	Tasks *tasks.Tasks

	// News: the wiki's news (package news: the morning mail's state, its
	// loop's kick) on the same Content. A named field, not embedded: its
	// fields and methods are reached through it (wk.News.DigestsSent,
	// wk.News.Tellables(…)), and a door names its package's types and
	// functions as news.X; made by NewWiki.
	News *news.News

	// newsHooks: what start's hooks tell the News (committed, settingsTaken,
	// taskWritten), unexported so that no door reaches them; from news.New.
	newsHooks news.Hooks

	// Spaces: the wiki's spaces (package spaces: the links' and removed
	// users' locks, the hourly caps) on the same Content and News. A named
	// field, not embedded: its fields and methods are reached through it
	// (wk.Spaces.SignupsByClient, wk.Spaces.ChangeSettings(…)), and a door
	// names its package's types and functions as spaces.X; made by NewWiki.
	Spaces *spaces.Spaces

	// ImportsMu: the imports' folder lock, held to find, add and remove
	// one, never while unpacking or writing; busy: those being imported
	// now, which no sweep or Cancel removes meanwhile; jobs: the uploads
	// being unpacked and converted, or that failed, by id (importjobs.go);
	// working: the goroutines at it.
	ImportsMu struct {
		sync.Mutex
		Busy    map[string]bool
		jobs    map[string]*ImportJob
		working sync.WaitGroup
	}
	// ImportEnded: told, where set, when the work on an upload ends, before
	// ImportsBusy stops saying so: its uploader has the idle exit's time
	// from then to come back to it.
	ImportEnded func()
	// importTurn is held by the one upload unpacked and converted now.
	importTurn chan struct{}
	// regexSlots: the searches for a client's pattern running now
	// (grep_wiki, replace_in_pages), each up to clientregex.Timeout of a core.
	regexSlots *slots.Slots

	// idleSaves: the loop that saves drafts left idle (StartIdleSaves,
	// idlesaves.go): its stop (closed to end it) and done (closed once it
	// ended), both nil while none runs; stopped and waited for by Settle;
	// failed: the drafts whose save failed, by rel, waiting out their
	// backoff (idleSaveTried).
	idleSaves struct {
		mu         sync.Mutex
		stop, done chan struct{}
		failed     map[string]idleSaveFailure
	}

	// SessionKey: the key session cookies are signed with (store.SecretKey), set
	// in main before the wiki answers a request.
	SessionKey []byte
}

// NewWiki: a wiki that keeps nothing yet.
func NewWiki() *Wiki {
	wk := &Wiki{}
	wk.assemble(store.New(wk.committed, wk.settingsTaken))
	return wk
}

// RegexSlot: a slot for a search of user's for a client's pattern, waited for
// as long as a search may take, and the function that gives it back; an
// error, and none, where that or ctx ends first. Asked for with no lock held.
func (wk *Wiki) RegexSlot(ctx context.Context, user string) (free func(), err error) {
	ctx, cancel := context.WithTimeout(ctx, clientregex.Timeout)
	defer cancel()
	return wk.regexSlots.Wait(ctx, user)
}

// assemble: wk's layers made around st, the one store every layer holds
// (TestEveryLayerHoldsTheOneStore); NewWiki's and NewWikiIn's.
func (wk *Wiki) assemble(st *store.Store) {
	wk.Store = st
	wk.importTurn = make(chan struct{}, 1)
	wk.regexSlots = slots.New(runtime.NumCPU() / 2)
	wk.Content = content.New(st, tasks.Hooks{TaskWritten: wk.taskWritten})
	wk.Shared = wk.Content.Shared
	wk.Access = wk.Shared.Access
	wk.Pages = wk.Content.Pages
	wk.Tasks = wk.Content.Tasks
	wk.Search = search.New(wk.Content)
	wk.News, wk.newsHooks = news.New(wk.Content)
	wk.Spaces = spaces.New(wk.Content, wk.News)
}

// NewWikiIn: a new Wiki of the empty folder dir, which it fills first: each
// of pages (slug → text) as a page's file, and settings as the wiki's
// settings file. The wiki is opened as eval opens one (LoadConfig, its
// settings taken), with ZONE_DATA set to dir and nothing else of the
// environment, and without git (store.NewIn, with NewWiki's hooks, which
// it fires none of: the layers are assembled around its store after).
// The tests of every package make their wikis with it (testWiki,
// wikitest.New), so each makes its wiki the same way; Settle ends what
// such a wiki still has running.
func NewWikiIn(dir string, pages map[string]string, settings string) (*Wiki, error) {
	wk := &Wiki{}
	st, err := store.NewIn(dir, pages, settings, wk.committed, wk.settingsTaken)
	if err != nil {
		return nil, err
	}
	wk.assemble(st)
	return wk, nil
}

// Settle: what the wiki still has running ended, so that its folder can
// go: the idle saves' loop stopped (one saving finishes first), the work on
// uploads to import cancelled (stopImports), a pack a commit started in any repository (packSoon, PackingNow), waited for up to ten seconds; and a
// store that holds its database open (the SQLite store's) closed
// (ClosePages: the next use opens it again).
func (wk *Wiki) Settle() {
	wk.stopIdleSaves()
	wk.stopImports()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if !wk.Store.PackingNow() || time.Now().After(end) {
			break
		}
	}
	wk.Store.ClosePages()
}

// BeginRemoval: what comes before a user is taken out of the settings, on
// the Users tab and by zonewiki user remove: their name noted (NoteRemoved),
// and the share links they made, their assistants' connections, the changes
// of guides those proposed (none can be confirmed from then on, and whoever
// gets the name later isn't who proposed them) and their
// open link (an invite not taken, a reset) ended. An error, for who removes
// them, where any of it can't be done, and they aren't removed: a
// connection or an invite left would let someone in as whoever gets the
// name later, and a share link open again on that one's right. What can't be read
// is found first, before anything is changed; the link goes last, as a
// reset's may be the record of connections still to end (staleReset).
// ended says what has ended, "" for nothing: for the answer where the
// removal fails, here or after: done again, it ends the rest. Under the
// page lock (ph), as a proposal is written.
func (wk *Wiki) BeginRemoval(ph shared.PagesHeld, name string) (ended string, err error) {
	if err := wk.Shared.CheckHeld(ph, "BeginRemoval"); err != nil {
		return "", err
	}
	why := func(err error) error { // in the log whole
		oplog.Logf("%s isn't removed: %v", name, err)
		return atomicfile.WithoutPath(err)
	}
	if _, err := wk.Access.ReadGrants(); err != nil {
		return "", errors.New(msgRemovalGrantsLeft.With(name, people.StateDirName, why(err)).String())
	}
	if _, err := wk.Spaces.ReadLinks(); err != nil {
		return "", errors.New(msgRemovalLinkLeft.With(name, people.StateDirName, why(err)).String())
	}
	if _, err := wk.Access.Shares(); err != nil {
		return "", errors.New(msgRemovalSharesLeft.With(name, people.StateDirName, why(err)).String())
	}
	if err := wk.Spaces.NoteRemoved(name); err != nil {
		return "", errors.New(msgRemovalNotNoted.With(name, people.StateDirName, why(err)).String())
	}
	shares, err := wk.Access.EndSharesOf(name)
	if err != nil {
		return "", errors.New(msgRemovalSharesLeft.With(name, people.StateDirName, why(err)).String())
	}
	connections, err := wk.Access.RevokeGrantsOf(name)
	if err != nil {
		return removalEnded(false, false, false, shares > 0), errors.New(msgRemovalGrantsLeft.With(name, people.StateDirName, why(err)).String())
	}
	proposals, err := wk.Pages.DropUserProposals(ph, name)
	if err != nil {
		return removalEnded(false, false, connections > 0, shares > 0), errors.New(msgRemovalProposalsLeft.With(name, people.StateDirName, why(err)).String())
	}
	link, err := wk.Spaces.RevokeLink(name)
	ended = removalEnded(link, proposals, connections > 0, shares > 0)
	if err != nil {
		return ended, errors.New(msgRemovalLinkLeft.With(name, people.StateDirName, why(err)).String())
	}
	return ended, nil
}

// BeginRemovalByCommand: BeginRemoval for zonewiki user remove, a door with
// no request, under the page lock of its own process: a Zonewiki that
// serves the wiki beside it isn't held up by it.
func (wk *Wiki) BeginRemovalByCommand(name string) (ended string, err error) {
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { ended, err = wk.BeginRemoval(ph, name) })
	return ended, err
}

// removalEnded: BeginRemoval's word on what of a user's has ended, "" for
// nothing.
func removalEnded(link, proposals, connections, shares bool) string {
	var gone []string
	if link {
		gone = append(gone, msgRemovalEndedLink.With().String())
	}
	if connections {
		gone = append(gone, msgRemovalEndedGrants.With().String())
	}
	if shares {
		gone = append(gone, msgRemovalEndedShares.With().String())
	}
	if proposals {
		gone = append(gone, msgRemovalEndedProposals.With().String())
	}
	if len(gone) == 0 {
		return ""
	}
	return msgRemovalEnded.With(access.NamesAnd(gone)).String()
}
