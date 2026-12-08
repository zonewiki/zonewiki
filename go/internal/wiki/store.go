// The store: what the process keeps of a wiki for its files, its git and
// its settings (the type Store, which Wiki embeds), and newStore. The
// store's files (gitstore.go, configfile.go, config.go, usage.go,
// storage.go, ...) declare its methods; they reach no field of Wiki and
// call none of its methods: what a commit or a change of the settings does
// in the layers above, it hears through the hooks Committed and
// SettingsTaken, handed in when the store is made.

package wiki

import (
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// Store is the part of a wiki its store keeps: the commit lock and the
// packs, the mail spool's lock, the drafts, the storage and usage counts,
// the settings in effect with their reloading and the wait for the
// requests running, the clock and the config, and the two hooks. It is
// made by newStore, embedded in Wiki (so wk.Cfg, wk.Current and the
// store's methods read as before), and never copied: its locks are its
// own.
type Store struct {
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

	// spoolMu: one mail is counted and written at a time, so the mail
	// folder never holds more than SpoolMax.
	spoolMu sync.Mutex
	// drafts: a page's file, as git names it (WikiRel) → the user whose
	// save last wrote it without a commit (the editor's auto-save, a ticked
	// checkbox), under draftsMu. In memory, as Zonewiki is one process;
	// after a restart an uncommitted file's author is unknown.
	draftsMu sync.Mutex
	drafts   map[string]string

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

	// SettingsTaken: what a change of the settings put in effect does in
	// the layers above (settingsTaken), called by tookSettings after
	// FlightMu's unlock, under reloadMu where the reload puts it in effect
	// at once (reloadSettings, takeSpacesNow). Handed to newStore; never nil.
	SettingsTaken func(old, s *Settings)
	// Committed: what a commit git made does in the layers above
	// (committed), called by commitChanged under CommitMu, after the
	// commit. Handed to newStore; never nil.
	Committed func(c Commit)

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

	// settingsAuthor: who made the settings change being reloaded, so its
	// line in the log names them (tookSettings); "" for a change by hand or
	// a command.
	settingsAuthor atomic.Pointer[string]

	// The settings: those in effect, their reloading when the file
	// changes, and the wait for the requests running before a change takes
	// effect (configfile.go; the reload is in settingsedit.go).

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

// newStore: a store that keeps nothing yet, with its hooks: committed
// hears of each commit git made, settingsTaken of each change of the
// settings put in effect. Neither may be nil (a hook is called without a
// look): a wiki passes its own (NewWiki), a test of the store alone
// passes no-ops.
func newStore(committed func(c Commit), settingsTaken func(old, s *Settings)) *Store {
	st := &Store{
		drafts:        map[string]string{},
		Committed:     committed,
		SettingsTaken: settingsTaken,
	}
	if committed == nil || settingsTaken == nil {
		panic("newStore: a hook is nil")
	}
	st.flightDone = sync.NewCond(&st.FlightMu)
	return st
}
