// The store: what the process keeps of a wiki for its files, its git and
// its settings (the type Store, which Wiki holds as its field Store), and New. The
// store's files (gitstore.go, configfile.go, config.go, usage.go,
// storage.go, ...) declare its methods; they reach no field of Wiki and
// call none of its methods: what a commit or a change of the settings does
// in the layers above, it hears through the hooks Committed,
// SettingsSwapped and SettingsTaken, handed in when the store is made.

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
	"zonewiki/internal/place"
	"zonewiki/internal/router"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/storage"
)

// Store is the part of a wiki its store keeps: the commit lock and the
// packs, the mail spool's lock, the drafts, the storage and usage counts,
// the settings in effect with their reloading and the wait for the
// requests running, the clock and the config, and the two hooks. It is
// made by New, held by Wiki as its field Store (wk.Store.Cfg,
// wk.Store.Settings()) and embedded by the layers above (Access, through
// it Shared and the rest), the one pointer every layer holds, and never
// copied: its locks are its own.
type Store struct {
	// CommitMu: one commit at a time (GitCommit), and no commit while a
	// pack removes the loose objects it made superfluous (PackNow,
	// JoinPacks): one for the whole wiki, every repository's (repos.go
	// says the order of the locks).
	CommitMu sync.Mutex
	// Packing: the repository ""'s pack counters (its repo's packing):
	// the commits since its last pack, and whether a pack or a join runs
	// now; its own lock. Read by tests waiting for a pack; whether any
	// repository packs is PackingNow.
	Packing packing

	// repos: the wiki's git repositories (repos.go), each made the first
	// time it is asked for (repoOf), and how the wiki is split among them:
	// layout (place.StoreOf's), and keys, those a start sets up and packs
	// (none: the one ""), and whether a message naming another store's
	// rel is refused (namesRefused, a test's split wiki: otherStoresNamed),
	// why each key that can't be opened can't (unopenable: listed, its
	// folder without a repository; scanStores), why the table refuses
	// every read and write (refused: the folder not taken, its stores not
	// scanned yet, or its first scan failed), and how many times it was
	// set or given a key made (gen: a scan begun before writes over no
	// newer table), the gen at which each key entered (marks: another for
	// one that left and came back, as a space deleted for good and made
	// anew, DropSpaceRepo; the pages' router tells them apart by it), and
	// whether its keys are read from the wiki's folders (found: set by
	// TakeFolder; a test's table isn't), where GitSetup finds a store's
	// repository and never makes one in place (unopenableInPlace).
	// Its own lock, held over the table alone.
	repos struct {
		sync.Mutex
		layout       place.StoreLayout
		keys         []storage.StoreKey
		namesRefused bool
		unopenable   map[storage.StoreKey]error
		refused      error
		gen          uint64
		marks        map[storage.StoreKey]uint64
		found        bool
		by           map[storage.StoreKey]*repo
	}

	// redirects: where the old layout's addresses lead (redirects.go); nil:
	// nowhere.
	redirects atomic.Pointer[place.Redirects]

	// unmadeLog: the last refusal unmadePath logged, by store, and the
	// registry's, by scope ("" or a user); its own lock (unmadeSaid).
	unmadeLog struct {
		sync.Mutex
		last     map[storage.StoreKey]string
		registry map[storage.StoreKey]string
	}

	// scanMu: one scan of the stores at a time (scanStores), from its
	// read of the table through its put; held before pageStore and repos.
	// Never scan (scanStores, tookSettings) holding pageStore, repos or a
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
	// sequence (sequenceEntryStray) since the start or the last reload
	// (tookSettings clears it), so each is said once, not at every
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
	// the layers above (settingsTaken), called by tookSettings after
	// FlightMu's unlock, under ReloadMu where the reload puts it in effect
	// at once (reloadSettings, TakeSpacesNow). Handed to New; never nil.
	SettingsTaken func(old, s *Settings)
	// SettingsSwapped: what the layers above keep of the settings,
	// forgotten in the step that puts new ones in effect (swapSettings,
	// under FlightMu, so no request begins meanwhile; none is running
	// either, but for one past DrainWait, which the log names): a request
	// begun after the swap sees no answer of the old settings beside the
	// new (content's noshare tags, ForgetSettingsCaches). Quick, and
	// takes no lock of the store's. Handed to New; never nil.
	SettingsSwapped func()
	// Committed: what a commit git made does in the layers above
	// (committed), called by Land's hook (landed) under CommitMu, after the
	// commit. Handed to New; never nil.
	Committed func(c Commit)
	// Steps: a test's stop of a write (Land) at a step, a non-nil error
	// stopping it there; set before the test writes. nil, as in Zonewiki
	// itself: no stop.
	Steps func(step Step, l Landing) error
	// Routed: a test's look at every rel told its store (layoutOf: each
	// read, stat, path or file of a page or file by its name), before the
	// store is asked; set before the test reads. nil, as in Zonewiki
	// itself (wikitest.ProbeWiki fails its test on a name its asker
	// doesn't see).
	Routed func(rel string)
	// UsageStats: the counts in memory, as the files have them plus what
	// came since the last write. on: this process serves the wiki (a
	// command's commits, a test's, count nothing). seen: each user's last
	// active day ("": days from before the naming, which pruneUsage drops).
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

	// SettingsAuthor: who made the settings change being reloaded, so its
	// line in the log names them (tookSettings); "" for a change by hand or
	// a command.
	SettingsAuthor atomic.Pointer[string]

	// The settings: those in effect, their reloading when the file
	// changes, and the wait for the requests running before a change takes
	// effect (configfile.go; the reload is in settingsedit.go).

	// Current: the settings in effect, which Settings() reads; a change
	// replaces them whole (BetweenRequests, EndRequest).
	Current atomic.Pointer[Settings]
	// ReloadMu locks what the reload (ReloadSettings, which looks at the
	// file at most every ReloadEvery) keeps of the file: LastLook, its last
	// look, and LastStat. settingsErr: why the file's last change wasn't
	// taken (SettingsError).
	ReloadMu    sync.Mutex
	LastLook    time.Time
	LastStat    os.FileInfo // the file as last read; nil: there was none
	settingsErr atomic.Pointer[string]
	// FormatHeld: what LockSettings and ShareSettings do once before
	// they wait for a format, which holds the settings lock
	// (LockSettingsForFormat; nil: nothing): a settings command says
	// "waiting for a running format" (commands.go). Set before the first
	// take, never changed after.
	FormatHeld func()
	// FormatRefusal: what TakeFolder asks of the wiki's folder, and
	// LockSettings and ShareSettings once they hold the lock (nil:
	// nothing; zonewiki format and import leave it so): an error where
	// its format isn't served (FormatRefusalIn: cut off in its switch,
	// format 3 or older), which a command refuses on, the lock let go;
	// the format holds the lock throughout and takes it again to
	// resume, so no window opens between the check and the write
	// (commands.go). Set before the first take, never changed after.
	FormatRefusal func(dir string) error

	// Importing: this run is zonewiki import, which starts over in a
	// folder an import didn't finish in: TakeFolder takes that one for it
	// alone (UnfinishedImport).
	Importing bool
	// The wait for the requests running (BeginRequest, EndRequest,
	// BetweenRequests: a change takes effect only when none is): FlightMu
	// locks InFlight, the requests running, waiting and waits; flightDone,
	// on FlightMu, is broadcast when the last one ends or a wait's time is
	// up.
	FlightMu   sync.Mutex
	flightDone *sync.Cond
	InFlight   int
	waiting    *Settings // a change waiting for the requests running; the newest
	waits      int       // the waits begun (BetweenRequests): which one is current
	// Draining: the waits running, each until it put its change in effect
	// (or another did): a test's folder goes only after them (testWiki),
	// since what a change does besides (tookSettings) reads cfg.
	Draining sync.WaitGroup

	// Clock: the time a test wants it to be (now, clock.go); nil, as it
	// is but in a test: the machine's.
	Clock func() time.Time

	// pageStore: OpenPages' store, opened for the folder data: the
	// router of the wiki's stores, and the Pages it is handed out as.
	pageStore struct {
		sync.Mutex
		data   string
		pages  Pages
		router *router.Router
	}

	// The configuration (config.go).

	// Cfg: what is fixed for the process, from the environment (Config),
	// among it Data, the wiki's folder. nil in a new wiki: it is set once,
	// before the wiki answers anything (main, a command, a test's
	// testWiki).
	Cfg *Config
}

// New: a store that keeps nothing yet, with its hooks: committed
// hears of each commit git made, settingsSwapped of each swap of the
// settings, settingsTaken of each change of the settings put in effect.
// None may be nil (a hook is called without a look): a wiki passes its
// own (NewWiki), a test of the store alone passes no-ops.
func New(committed func(c Commit), settingsSwapped func(), settingsTaken func(old, s *Settings)) *Store {
	st := &Store{
		Committed:       committed,
		SettingsSwapped: settingsSwapped,
		SettingsTaken:   settingsTaken,
	}
	if committed == nil || settingsSwapped == nil || settingsTaken == nil {
		panic("store.New: a hook is nil")
	}
	st.flightDone = sync.NewCond(&st.FlightMu)
	return st
}

// NewIn: a store of the empty folder dir, which it fills first: each of
// pages (slug → text) as a page's file, and settings as the wiki's
// settings file. It is made by New with the two hooks, and opened as eval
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
func NewIn(dir string, pages map[string]string, settings string, committed func(c Commit), settingsSwapped func(), settingsTaken func(old, s *Settings)) (*Store, error) {
	if err := settingsfile.Write(filepath.Join(dir, ".zone", "config"), settings); err != nil {
		return nil, err
	}
	st := New(committed, settingsSwapped, settingsTaken)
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
// (TestOnlyTestsSplitStores).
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
	_, err = s.Land(context.Background(), storage.Landing{Message: commitwords.InitialImport.Say(), Writes: writes})
	return err
}
