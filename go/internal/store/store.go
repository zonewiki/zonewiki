// The store: what the process keeps of a wiki for its files, its git and
// its settings (the type Store, which Wiki holds as its field Store), and New. The
// store's files (gitstore.go, configfile.go, config.go, usage.go,
// storage.go, ...) declare its methods; they reach no field of Wiki and
// call none of its methods: what a commit or a change of the settings does
// in the layers above, it hears through the hooks Committed and
// SettingsTaken, handed in when the store is made.

package store

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/router"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/spacerepo"
	"zonewiki/internal/storage"
)

// Store is the part of a wiki its store keeps: the commit lock and the
// packs, the mail spool's lock, the drafts, the storage and usage counts,
// the settings in effect with their reloading, the clock and the config,
// and the two hooks. It is made by New, held by Wiki as its field Store
// (wk.Store.Cfg, wk.Store.Settings()) and embedded by the layers above
// (Access, through it Shared and the rest), the one pointer every layer
// holds, and never copied: its locks are its own.
// Open to storetest alone, which is handed a test's.
//
//zone:door storetest
type Store struct {
	// CommitMu: one commit at a time (Land), and no commit while a
	// pack removes the loose objects it made superfluous (PackNow,
	// JoinPacks): one for the whole wiki, every repository's (repos.go
	// says the order of the locks).
	CommitMu sync.Mutex
	// Packing: the repository ""'s pack counters (its repo's packing):
	// the commits since its last pack, and whether a pack or a join runs
	// now; its own lock. Read by tests waiting for a pack; whether any
	// repository packs is PackingNow.
	// Open to web as git's upkeep, no page.
	//
	//zone:door web
	Packing spacerepo.Packing

	// repos: the wiki's git repositories (repos.go), each made the first
	// time it is asked for (repoOf), and what they are:
	// keys, those a start sets up and packs,
	// and whether a message naming another store's
	// rel is refused (namesRefused, a test's split wiki: otherStoresNamed),
	// why each key that can't be opened can't (unopenable: listed, its
	// folder without a repository; scanStores), why each store the settings
	// list that is none of the keys can't be told or used (closed:
	// scanRead.closed), why the table refuses
	// every read and write (refused: no folder taken, it refused, its stores not
	// scanned yet, or its first scan failed), and how many times it was
	// set or given a key made (gen: a scan begun before writes over no
	// newer table), the gen at which each key entered (marks: another for
	// one that left and came back, as a space deleted for good and made
	// anew, DropSpaceRepo; the pages' router tells them apart by it), and
	// whether its keys are read from the wiki's folders (found: set by
	// TakeFolder; a test's table isn't), where a store without its
	// repository is marked unopenable (putLost).
	// Its own lock, held over the table alone.
	repos struct {
		sync.Mutex
		keys         []storage.StoreKey
		namesRefused bool
		unopenable   map[storage.StoreKey]error
		closed       map[storage.StoreKey]error
		refused      error
		gen          uint64
		marks        map[storage.StoreKey]uint64
		found        bool
		by           map[storage.StoreKey]*repo
	}

	// makes: this process makes the stores the settings list
	// (KeepStoresMade): a server's, never a command's.
	makes atomic.Bool
	// syncsNotes: a closed line of a saved note is synced in the
	// background (KeepNotesSynced): a server's, never a command's.
	syncsNotes atomic.Bool
	// round: the stores a round is making now (takeRound), which no other
	// round takes on; its own lock, held over the map alone.
	round struct {
		sync.Mutex
		keys map[storage.StoreKey]bool
	}

	// leftLocks: the locks of a git a start left, being young, until
	// ClearLeftLocks looks at them again.
	leftLocks leftLocks

	// placing: one store put in place at a time (placeMade), taken before
	// the settings lock.
	placing sync.Mutex

	// scanMu: one scan of the stores at a time (scanStores), from its
	// read of the table through its put; held before pageStore and repos.
	// A store made goes on the list, in place and into the table under one
	// hold of it too (placeMade).
	// Never scan (scanStores, PutInEffect) holding pageStore, repos or a
	// lock a scan's git could wait on.
	scanMu sync.Mutex
	// reposSeen: the list of the repositories Zonewiki made as the last
	// scan saw it before it read it (reposScanned: a scan did), by which
	// a look tells it changed (rescanIfReposChanged); under scanMu.
	reposSeen    reposStamp
	reposScanned bool

	// moves: the moves' pairings read (MovePairingOf), by file; its own
	// lock.
	moves movePairings

	// live: the sequences landing now (LandSequence), which
	// OpenSequences doesn't list.
	live liveSequences

	// strays: the entries of .zone/sequences said in the log as no
	// sequence (sayStray) since the start or the last reload
	// (PutInEffect clears it), so each is said once, not at every
	// landing; in memory alone, its own lock.
	strays struct {
		sync.Mutex
		said map[string]bool
	}

	// goingSaid: what the log has of an intent that can't be read, as the
	// settings ask which spaces are going (goingSpaces).
	goingSaid oplog.Said

	// folderLock: the wiki folder's lock (LockFolder), which the start
	// took (TakeFolderLock) and holds as long as the process runs; nil:
	// not held (not taken, or not to be had).
	folderLock *os.File

	// mend: what the start's check of the histories leaves for its later
	// steps, until CommitSaved: set and read by the start alone, but for a
	// store that comes back meanwhile (checkAtNextStart), under scanMu.
	mend *startMend

	// spoolMu: one mail is counted and written at a time, so the mail
	// folder never holds more than SpoolMax.
	spoolMu sync.Mutex
	// used: what the wiki holds, in bytes, as storage-max counts it
	// (contentSize): what its git repositories' files hold (.git/ not
	// counted), or the SQLite store's files on disk; never Zonewiki's own
	// folder (.zone/: the settings, the session key, the search's cache),
	// which the user doesn't control. Walked only when a write asks (CheckRoom),
	// and then at most once a minute (a walk takes milliseconds: 20,000
	// files in 10 ms); a write that adds a file adds it meanwhile (Added),
	// so a burst of uploads can't slip past the limit. Its own lock.
	used struct {
		sync.Mutex
		bytes int64
		at    time.Time
	}

	// SettingsTaken: what a change of the settings put in effect does in
	// the layers above (settingsTaken), called by tookRest once
	// ReloadMu is let go (reloadSettings, TakeSpacesNow). Handed to New; never nil.
	SettingsTaken func(old, s *Settings)
	// HomesMade: what the layers above do once a user's home came into the
	// table while the server runs (homesMade: My tasks' tabs, written
	// there): called once after a round or a single making that brought at
	// least one (MakeStores, MakeStore), whoever's change or deletion began
	// it, none of the maker's locks held; not for those of the start
	// (KeepStoresMade). Handed to New; never nil.
	HomesMade func()
	// Committed: what a commit git made does in the layers above
	// (committed), called by Land's hook (landed) under CommitMu, after the
	// commit. Handed to New; never nil.
	// Open to accesstest, whose tests see a commit by it.
	//
	//zone:door accesstest
	Committed func(c Commit)
	// Steps: a test's stop of a write (Land) at a step, a non-nil error
	// stopping it there; set before the test writes. nil, as in Zonewiki
	// itself: no stop.
	// Open to main for adopt's tests alone.
	//
	//zone:door main wikitest accesstest
	Steps func(step Step, l Landing) error
	// SettleCopies: which tasks the open move o has a new copy of, as its
	// record is to note it (OpenSequence.Copies), asked at a start alone
	// (copiesLost); told: whether each part whose files aren't gone (Gone) is
	// known to hold what it put but for what was taken out on purpose. Set by
	// access, which reads tasks; nil: nothing is noted.
	SettleCopies func(o OpenSequence, told bool) map[string]bool
	// HoldsTask: whether a task file of the spaces the files rels are of holds
	// the task id now; told false where that can't be read
	// (taskfiles.Store.HoldsTask). Asked at a start alone (settledInPlace). Set
	// by access; nil: no task is found.
	HoldsTask func(rels []string, id string) (there, told bool)
	// Routed: a test's look at every rel told its store (layoutOf: each
	// read, stat, path or file of a page or file by its name), before the
	// store is asked; set before the test reads. nil, as in Zonewiki
	// itself (wikitest.ProbeWiki fails its test on a name its asker
	// doesn't see).
	//
	//zone:door mcp wikitest
	Routed func(rel string)
	// UsageStats: the counts in memory, as the files have them plus what
	// came since the last write. on: this process serves the wiki (a
	// command's commits, a test's, count nothing). seen: each user's last
	// active day ("": days from before the naming, which pruneUsage drops).
	// Open as the usage: counts, no page.
	//
	//zone:door web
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

	// SettingsWrote: the last change of the settings file this Zonewiki
	// wrote (saveConfig, under the file's lock), so the line in the log names
	// who made it, whoever's look takes it up (swapSettings).
	SettingsWrote atomic.Pointer[SettingsWrote]

	// The settings: those in effect and their reloading when the file
	// changes (configfile.go; the reload is in settingsedit.go).

	// Current: the settings in effect, which Settings() reads; a change
	// replaces them whole (PutInEffect).
	// Open as a setting, no page.
	//
	//zone:door main web
	Current atomic.Pointer[Settings]
	// ReloadMu locks what the reload (ReloadSettings, which looks at the
	// file at most every ReloadEvery) keeps of the file: LastLook, its last
	// look, and LastStat. settingsErr: why the file's last change wasn't
	// taken (SettingsError).
	// Open to wikitest, which changes a test's wiki under it.
	//
	//zone:door wikitest
	ReloadMu sync.Mutex
	// LastLook: when the reload last looked at the settings file (ReloadMu).
	// Open to web for its tests alone, which set it.
	//
	//zone:door web
	LastLook    time.Time
	LastStat    os.FileInfo // the file as last looked at; nil: there was none
	unread      bool        // that look couldn't read it, so the next tries again (ReloadMu)
	settingsErr atomic.Pointer[string]
	// FormatRefusal: what TakeFolder asks of the wiki's folder, and
	// LockSettings and ShareSettings once they hold the lock (nil:
	// nothing; zonewiki import leaves it so): an error where its format
	// isn't served (FormatRefusalIn), which a command refuses on, the lock
	// let go (commands.go). Set before the first take, never changed after.
	//
	//zone:door main
	FormatRefusal func(dir string) error

	// Importing: this run is zonewiki import, which starts over in a
	// folder an import didn't finish in: TakeFolder takes that one for it
	// alone (UnfinishedImport).
	//
	//zone:door main
	Importing bool

	// Clock: the time a test wants it to be (now, clock.go); nil, as it
	// is but in a test: the machine's.
	//
	//zone:door web wikitest
	Clock func() time.Time

	// pageStore: OpenPages' store, opened for the folder data: the
	// router of the wiki's stores, and the Pages it is handed out as.
	pageStore struct {
		sync.Mutex
		data   string
		pages  Pages
		router *router.Router
	}

	// StoreAsks counts how often a store was asked whether it may answer
	// (servedWay), once or more a call (a test's measure).
	//
	//zone:door web mcp
	StoreAsks atomic.Int64

	// The configuration (config.go).

	// Cfg: what is fixed for the process, from the environment (Config),
	// among it Data, the wiki's folder. nil in a new wiki: it is set once,
	// before the wiki answers anything (main, a command, a test's
	// testWiki).
	// Open to the doors as a setting, to the helpers for a test's wiki.
	//
	//zone:door main web mcp wikitest storetest accesstest
	Cfg *Config
}

// New: a store that keeps nothing yet, its table of stores refusing until
// it takes a folder (TakeFolder; errNotTaken), with its hooks: committed
// hears of each commit git made, settingsTaken of each change of the
// settings put in effect, homesMade of users' homes made while the server
// runs.
// None may be nil (a hook is called without a look): a wiki passes its
// own (NewWiki), a test of the store alone passes no-ops.
// Only the wiki makes its one: a second on the same folder would write its
// files and git unlocked against the first (data loss).
func New(committed func(c Commit), settingsTaken func(old, s *Settings), homesMade func()) *Store {
	st := &Store{
		Committed:     committed,
		SettingsTaken: settingsTaken,
		HomesMade:     homesMade,
	}
	if committed == nil || settingsTaken == nil || homesMade == nil {
		panic("store.New: a hook is nil")
	}
	st.setStores(nil, false, false, errNotTaken)
	return st
}

// NewIn: a store of the empty folder dir, which it fills first: each of
// pages (slug → text) as a page's file, and settings as the wiki's
// settings file. It is made by New with the three hooks, and opened as eval
// opens a wiki (LoadConfig, its settings in effect), with ZONE_DATA set to
// dir and nothing else of the environment, and without git or syncs
// (Config.Sync off: the suite pays no fsync per write); a test turns
// either on. Every test's
// store is made with it: the wiki's (NewWikiIn), access's (testAccess) and
// the store's own (testStore), so each is made the same way. Where a
// build keeps the wiki in another store (openStore: a test file under
// the tag sqlitestore sets it), the pages are landed in that store's
// database instead (pagesInStore), and the store's Caps are kept. The
// folder is taken (TakeFolder) before the pages are put, as a fresh
// folder: a test's pages laid out as stores per space (~/alice/home/x)
// are a test's, its table set by SplitStores, never read as a wiki
// whose format file went away.
//
//zone:door storetest
func NewIn(dir string, pages map[string]string, settings string, committed func(c Commit), settingsTaken func(old, s *Settings), homesMade func()) (*Store, error) {
	if err := settingsfile.Write(filepath.Join(dir, ".zone", "config"), settings); err != nil {
		return nil, err
	}
	st := New(committed, settingsTaken, homesMade)
	c, s, err := st.LoadConfig(func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] })
	if err != nil {
		return nil, err
	}
	if c.Sync = false; openStore == nil {
		c.Caps = gitCaps(false)
	}
	if err := st.TakeFolder(c); err != nil {
		return nil, err
	}
	if err := pagesInStore(dir, pages); err != nil {
		return nil, err
	}
	st.Current.Store(s)
	return st, nil
}

// PagesByHand: a test's pages (wiki rels without .md → text) put in the
// wiki's folder after its start (StartFolder), as a hand would put them
// (pagesInStore): files in the stores' folders, or, where the wiki is
// kept in another store, a version of its database, the pages store it
// holds open closed first (ClosePages), so its next use reads them. The
// test's wiki makers of a repository per space (wikitest.New), whose
// start refuses a folder already holding pages. Tests only
// (TestNamedOnlyWhereListed).
//
//zone:door wikitest
func (st *Store) PagesByHand(pages map[string]string) error {
	st.ClosePages()
	return pagesInStore(st.Cfg.Data, pages)
}

// pagesInStore: NewIn's pages put in the folder dir: each a page's file,
// or, where a build keeps the wiki in another store (openStore), landed
// in one version of its database there (DBName), as a hand would put
// them before Zonewiki starts: through a handle of their own (readRules),
// closed after, with no hook told and no author.
func pagesInStore(dir string, pages map[string]string) error {
	if openStore == nil {
		for slug, text := range pages {
			p := filepath.Join(dir, filepath.FromSlash(slug)+".md")
			if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
				return err
			}
			if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
				return err
			}
		}
		return nil
	}
	if len(pages) == 0 {
		return nil // no database made: the first OpenPages makes it
	}
	s, err := openStore.Open(filepath.Join(dir, DBName), readRules, false)
	if err != nil {
		return err
	}
	defer closeStore(s)
	writes := make([]storage.Write, 0, len(pages))
	for slug, text := range pages {
		writes = append(writes, storage.Write{Rel: slug + ".md", Text: &text})
	}
	_, err = s.Land(context.Background(), storage.Landing{Message: string(commitwords.InitialImport.Say()), Writes: writes})
	return err
}
