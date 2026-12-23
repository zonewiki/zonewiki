// The settings in effect (docs/spec/users.md, docs/spec/deployment.md):
// the settings file, .zone/config, read again when it changes and put in
// effect at once (PutInEffect), so adding a user or changing a password
// needs no restart. What the file says and how it is parsed is
// package people's (internal/people/configfile.go).

package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
	_ "time/tzdata" // the timezones by name (LoadZone), on a host that has no database of them
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
)

// ConfigPath: the wiki's settings file, .zone/config in Zonewiki's folder
// (StatePath), which is never in git.
func (st *Store) ConfigPath() string { return st.StatePath("config") }

// SettingsLock: the settings file held for a change (LockSettings), so
// the settings commands and Zonewiki's own changes of it run one at a time
// and each writes only onto the file it read; no space's file is written
// meanwhile either (ShareSettings). Read and written through it (Text,
// Write, Remove) until Unlock.
type SettingsLock struct {
	path   string
	unlock func()
}

// LockSettings takes the settings file's lock, ConfigPath()+".lock" (a
// flock, .zone made first), exclusively: it waits while another holds it,
// in this process or another, a writer of a space's file too
// (ShareSettings), and says so first where a format holds it
// (FormatHeld). Taken once in a call chain: a second take waits on the
// first.
func (st *Store) LockSettings() (*SettingsLock, error) {
	unlock, err := st.takeSettingsLock(false)
	if err != nil {
		return nil, err
	}
	return &SettingsLock{path: st.ConfigPath(), unlock: unlock}, nil
}

// formatLockName: the file in Zonewiki's folder that a format holds
// locked (LockSettingsForFormat) as long as it runs, by which a command
// waiting for the settings lock tells a format from a moment's write.
const formatLockName = "format.lock"

// LockSettingsForFormat: LockSettings for a format, which holds it from
// its start to its end, so no settings or space's file changes under it;
// the format's own lock (formatLockName) taken first and let go with it,
// so a command that waits meanwhile, also while the format waits for the
// settings lock, says it waits for a format (FormatHeld).
func (st *Store) LockSettingsForFormat() (*SettingsLock, error) {
	if err := os.MkdirAll(filepath.Dir(st.ConfigPath()), 0o777); err != nil {
		return nil, err
	}
	unformat, err := LockFile(st.StatePath(formatLockName))
	if err != nil {
		return nil, err
	}
	now := time.Now()
	if err := os.Chtimes(st.StatePath(formatLockName), now, now); err != nil { // formatLockStamp: a command that waits from before tells it
		unformat()
		return nil, err
	}
	h, err := st.LockSettings()
	if err != nil {
		unformat()
		return nil, err
	}
	unlock := h.unlock
	h.unlock = func() { unlock(); unformat() }
	return h, nil
}

// ShareSettings takes the settings file's lock shared, for a write of a
// space's file (access's LockSpaceFile, which takes that file's own lock
// under it): the spaces' writers run beside each other and wait only
// while LockSettings is held (a change of the settings file, a format),
// which waits for them. Held until unlock.
//
// Two shared takes may nest in one goroutine because flock has no writer preference: a new shared
// take is granted beside the shared holders even while an exclusive
// take waits. A lock that held new readers back behind a waiting writer
// would deadlock there; the price is that LockSettings waits as long as
// shared holds overlap, which space writes, rare and each short or
// ending, don't keep up.
//
// The order: ShareSettings is never taken under LockSettings (that
// holder writes the spaces' files it changes itself: HeldSpaceFile), and
// nothing takes ReloadMu under a shared hold; the one taker of LockSettings
// under ReloadMu, the reload's naming (nameAtReload), runs only while
// the settings in effect have no users (loginTakenAway refuses a file
// that takes them all away).
func (st *Store) ShareSettings() (unlock func(), err error) { return st.takeSettingsLock(true) }

// takeSettingsLock: the settings file's lock, shared where shared, .zone
// made first. A settings command (FormatHeld set) that had to wait while
// a format held it, or began one, gets errFormatRan once it has it, the
// lock let go: what it checked before may be of the layout before; and
// FormatRefusal's error, once it has it, where that says one.
func (st *Store) takeSettingsLock(shared bool) (unlock func(), err error) {
	path := st.ConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return nil, err
	}
	formatLock := st.StatePath(formatLockName)
	var waited, sawFormat bool
	var before string
	held := func() {
		if st.FormatHeld == nil {
			return
		}
		waited, before = true, formatLockStamp(formatLock)
		if lockHeld(formatLock) {
			sawFormat = true
			st.FormatHeld()
		}
	}
	unlock, err = lockFileSaid(path+".lock", shared, true, held)
	if err != nil {
		return nil, err
	}
	if waited && (sawFormat || formatLockStamp(formatLock) != before) {
		unlock()
		return nil, errFormatRan
	}
	if st.FormatRefusal != nil {
		if err := st.FormatRefusal(st.Cfg.Data); err != nil {
			unlock()
			return nil, err
		}
	}
	return unlock, nil
}

// errFormatRan: a settings command (FormatHeld set) waited for the
// settings lock while a format ran, which may have changed the wiki's
// layout under what the command checked before it waited: it refuses
// rather than write on that.
var errFormatRan = errors.New("a format of the wiki ran while this waited: run it again, on the wiki as it is now")

// formatLockStamp: the format's lock file's time as LockSettingsForFormat
// set it when it took it last, "" where there is none: a change while a
// command waited tells it that a format began meanwhile.
func formatLockStamp(path string) string {
	fi, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fi.ModTime().String()
}

// Text: what the settings file says, and whether there is one; an error
// where it can't be read (one that isn't there is none).
func (h *SettingsLock) Text() (text string, there bool, err error) {
	b, err := os.ReadFile(h.path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return string(b), true, nil
}

// Write replaces the settings file with text (settingsfile.Write).
func (h *SettingsLock) Write(text string) error { return settingsfile.Write(h.path, text) }

// Remove: the settings file taken away, as before a change that made it.
func (h *SettingsLock) Remove() error { return os.Remove(h.path) }

// Unlock lets the next holder have the settings file.
func (h *SettingsLock) Unlock() { h.unlock() }

// Settings: the settings in effect. A new set takes effect whatever
// requests run (PutInEffect), so a request running across a change may be
// given two: an answer that must be of one set reads it once, or asks
// UnderOneSet. What it returns is shared by every request: read, never
// changed.
func (st *Store) Settings() *Settings { return st.Current.Load() }

// StartSettings: the settings Zonewiki starts with, the spaces' files read
// with them (those changed since s read them: LoadSpaceBook), and the
// file's state for reloads. What is put in effect is a copy of s
// (WithSpaceBook), not s itself: ask st.Settings() for it after.
func (st *Store) StartSettings(s *Settings) {
	if st.Cfg != nil {
		s = st.WithSpacesOf(s, s)
	}
	st.Current.Store(s)
	st.settingsErr.Store(nil)
	st.ReloadMu.Lock()
	st.LastStat, _ = os.Stat(st.ConfigPath())
	st.LastLook = time.Now()
	st.ReloadMu.Unlock()
	if st.LastStat != nil {
		people.WarnReadable(st.ConfigPath())
	}
	logNonASCIIEmails(s)
}

// WithSpacesOf: s with the spaces' files read into it (LoadSpaceBook),
// those unchanged since before's were read taken from it, and which spaces
// are going (goingSpaces): every reading of a running wiki's comes here.
func (st *Store) WithSpacesOf(s, before *Settings) *Settings {
	was := before.Spaces()
	book := people.LoadSpaceBook(st.StatePath(people.SpaceFilesDir), was)
	return s.WithSpaceBook(book.WithGoing(st.goingSpaces(was.Going())))
}

// SettingsError: why the file's last change wasn't taken ("": it was).
func (st *Store) SettingsError() string {
	if e := st.settingsErr.Load(); e != nil {
		return *e
	}
	return ""
}

// BeginRequest: a request starts, counted under FlightMu until its
// EndRequest, which every BeginRequest is paired with. Nothing waits for
// the count.
func (st *Store) BeginRequest() {
	st.FlightMu.Lock()
	st.InFlight++
	st.FlightMu.Unlock()
}

// EndRequest: a request counted by BeginRequest has ended.
func (st *Store) EndRequest() {
	st.FlightMu.Lock()
	st.InFlight--
	st.FlightMu.Unlock()
}

// PutInEffect: s in effect now, whatever requests run, and the stores read
// again by the registry it brings (rescanStores), so a space it makes has
// its store. Called with ReloadMu held, which keeps two changes apart;
// rest, always run by the caller once it let ReloadMu go and before the
// change is answered, is what else a change in effect does (tookRest), as
// that waits for the task files' and the commits' locks.
//
// What a layer above keeps of the settings it keeps by the set it was
// judged by (Pages.NoshareCache), as requests run across the swap. A set
// is put in effect once and never again, so what goes in is a copy of s,
// also where s was in effect before: an answer is known to be of one set
// by the same pointer before and after it (Access.UnderOneSet), which a
// set gone and come back would pass for.
func (st *Store) PutInEffect(s *Settings) (rest func()) {
	rest = st.swapSettings(s.WithSpaceBook(s.Spaces()))
	st.straysForgotten()
	st.rescanStores()
	return rest
}

// SettingsWrote: a change of the settings file: who made it ("" a command),
// the text it was written onto and the one it wrote. A set read from other
// text than Text, or put in effect over one of other text than From, holds
// someone else's change too, or theirs alone, and is named after no one.
type SettingsWrote struct{ By, From, Text string }

// swapSettings: s, a set never in effect before (PutInEffect), in effect;
// rest is PutInEffect's. Who made a change of the settings file is read
// here, under ReloadMu, so its log line names no later change's.
func (st *Store) swapSettings(s *Settings) (rest func()) {
	old := st.Current.Swap(s)
	by := ""
	if old == nil || !s.SameFile(old) {
		if w := st.SettingsWrote.Load(); w != nil && w.By != "" && old != nil && old.ReadFrom(w.From) && s.ReadFrom(w.Text) {
			by = " (by " + w.By + ")" // a change on the Users tab (ChangeSettings)
		}
	}
	return func() { st.tookRest(old, s, by) }
}

// SwapSpacesNow: the spaces' files read again and put in effect with the
// settings in effect, then the stores read again (scanStores), also where
// the files read as before: a space's deletion changed its folder and the
// list of the repositories. For a deletion for good, with ReloadMu and the
// task lock held; rest, always run by the caller once it let the task lock
// go, is PutInEffect's. err: the stores couldn't be read; the settings are
// swapped still.
func (st *Store) SwapSpacesNow() (rest func(), err error) {
	rest = st.SwapGoingNow()
	st.straysForgotten()
	_, err = st.scanStores()
	return rest, err
}

// SwapGoingNow: which spaces are going (WithSpacesOf) read again and in
// effect now, with the spaces' files: once a deletion's intent is written,
// before anyone is answered, and once it is removed. The stores are left
// as they are. With ReloadMu held; rest as SwapSpacesNow's.
func (st *Store) SwapGoingNow() (rest func()) {
	base := st.Settings()
	if base == nil {
		return func() {}
	}
	return st.swapSettings(st.WithSpacesOf(base, base))
}

// tookRest: what a change in effect does besides, once its stores are read
// again (the remote, then what the layers above do: SettingsTaken), and
// its lines in the log (require-email's where why it does nothing changed:
// WarnRequireEmailIdle; an old no-login line come: WarnNoLoginIgnored),
// by saying who made it; for a change of the spaces' files alone (the
// settings file read as before) that line alone. Run with ReloadMu let
// go, so two changes' may cross. A late one's sweeps only end more: a
// connection or a link the settings refuse by then, or one of a user made
// again or an admin raised again just then, which has to be made anew (an
// invite link already mailed opens nothing). Two changes of git-remote that
// cross (pointRemote reads it, then runs git) may leave the older one until
// the next change of it or start.
func (st *Store) tookRest(old, s *Settings, by string) {
	if old != nil && old.Spaces() != s.Spaces() {
		oplog.Logf("took up the spaces' files in %s/%s/: %s", people.StateDirName, people.SpaceFilesDir, people.SpacesChange(old.Spaces(), s.Spaces()))
	}
	if old != nil && s.SameFile(old) {
		return // the spaces' files alone
	}
	oplog.Logf("reloaded %s", people.ConfigName())
	st.WarnRequireEmailIdle(old, s)
	st.WarnNoLoginIgnored(old, s)
	if s.GitRemote != old.GitRemote {
		st.pointRemote()
	}
	// Not nil-guarded: NewWiki sets it, and a wiki without it panics here
	// rather than keep a gone user's connections or a former admin's links.
	st.SettingsTaken(old, s)
	// The file isn't in git (ExcludeState): the log is its history, names
	// and keys only, never a value.
	oplog.Logf("%s%s", people.SettingsChange(old, s), by)
}

// LatestSettings: the settings in effect (Settings): no change waits.
func (st *Store) LatestSettings() *Settings { return st.Settings() }

// TakeSettings: a changed file's settings, to put in effect; nil if the file is as it was or has an error (and
// the error). The stores read again first where the list of the
// repositories Zonewiki made changed (rescanIfReposChanged). Called with
// ReloadMu held.
func (st *Store) TakeSettings() (s *Settings, err error) {
	if time.Since(st.LastLook) < people.ReloadEvery {
		return nil, nil
	}
	st.LastLook = time.Now()
	st.rescanIfReposChanged() // the list of the repositories made is looked at with the file (F7)
	path := st.ConfigPath()
	fi, err := os.Stat(path)
	if err != nil {
		fi = nil
	}
	if fi == nil && st.LastStat == nil || fi != nil && st.LastStat != nil && os.SameFile(fi, st.LastStat) &&
		fi.ModTime().Equal(st.LastStat.ModTime()) && fi.Size() == st.LastStat.Size() {
		return nil, nil
	}
	if fi == nil {
		// Gone (or between an editor's delete and write): keep what Zonewiki
		// has, as taking it away could open the wiki.
		st.LastStat = nil
		err := fmt.Errorf("%s was removed: Zonewiki keeps the settings it had until it is back, or a restart", people.ConfigName())
		st.SettingsFailed(err)
		return nil, err
	}
	st.LastStat = fi
	f, err := people.ReadConfigFile(path)
	if err == nil {
		s, err = people.LoadSettings(f)
	}
	if err == nil {
		err = loginTakenAway(st.LatestSettings(), s)
	}
	if err != nil {
		st.SettingsFailed(err)
		return nil, err
	}
	st.settingsErr.Store(nil)
	people.WarnReadable(path)
	logNonASCIIEmails(s)
	return s, nil
}

// loginTakenAway: why the settings s, read from a changed file, aren't
// taken over old, those in effect. A wiki with users is named
// and stays so: its users' spaces/~/ and the made spaces stay theirs,
// whatever the file says besides (a wiki password). One not named yet
// keeps its password until it is named: without it, whoever reaches
// /setup first would name it, which only a restart takes, on purpose,
// and a history with users' changes refuses (StartKind); the wiki had
// a login a moment ago, so that is known without git (an emptied file,
// a truncation, is never taken). nil where s may be taken.
func loginTakenAway(old, s *Settings) error {
	switch {
	case old.Users != nil && s.Users == nil:
		return fmt.Errorf("%s names no user now: a wiki that has users keeps at least one (its files are theirs), "+
			"so Zonewiki keeps the settings it had. Restore %s from a backup, or add a user (zonewiki user add NAME)",
			people.ConfigName(), people.ConfigName())
	case old.AuthOn() && !s.AuthOn():
		return fmt.Errorf("%s takes the wiki's password away before the wiki is named: Zonewiki takes that only at its "+
			"next start, which then shows the setup page, where whoever comes first names the wiki (refused where its "+
			"history has users' changes). Name it now instead (zonewiki user add NAME), or put the password back",
			people.ConfigName())
	}
	return nil
}

// logNonASCIIEmails: each address from before the ASCII rule in the
// settings s, logged once each time they are taken.
func logNonASCIIEmails(s *Settings) {
	for _, line := range people.NonASCIIEmailLines(s) {
		oplog.Logf("%s", line)
	}
}

// SettingsFailed: the settings file's change err refused, logged and kept
// for SettingsError; the settings in effect stay.
func (st *Store) SettingsFailed(err error) {
	msg := err.Error() + " (Zonewiki keeps its settings from before)"
	st.settingsErr.Store(&msg)
	oplog.Logf("%s", msg)
}
