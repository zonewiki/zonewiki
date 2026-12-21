// The settings in effect (docs/spec/users.md, docs/spec/deployment.md):
// the settings file, .zone/config, read again when it changes and put in
// effect between requests (BetweenRequests), so adding a user or changing a
// password needs no restart. What the file says and how it is parsed is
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
// Two shared takes may nest in one goroutine (Make private holds the
// space's file while it writes the private space's: moveIntoPrivate,
// setPrivateTitle) because flock has no writer preference: a new shared
// take is granted beside the shared holders even while an exclusive
// take waits. A lock that held new readers back behind a waiting writer
// would deadlock there; the price is that LockSettings waits as long as
// shared holds overlap, which space writes, rare and each short or
// ending, don't keep up.
//
// The order: ShareSettings is never taken under LockSettings (that
// holder writes the spaces' files it changes itself: HeldSpaceFile), and
// nothing takes ReloadMu under a shared hold but setPrivateTitle's
// TakeSpacesNow under moveIntoPrivate's; the one taker of LockSettings
// under ReloadMu, the reload's naming (nameAtReload), runs only while
// the settings in effect have no users (loginTakenAway refuses a file
// that takes them all away), when no user's Make private can run.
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

// Write replaces the settings file with text (settingsfile.Write) and
// gives what it wrote as the disk has it, for the reload to compare
// (LastStat): nil where that can't be looked at after the write, an error
// only where the write failed.
func (h *SettingsLock) Write(text string) (fs.FileInfo, error) {
	if err := settingsfile.Write(h.path, text); err != nil {
		return nil, err
	}
	fi, err := os.Stat(h.path)
	if err != nil {
		return nil, nil
	}
	return fi, nil
}

// Remove: the settings file taken away, as before a change that made it.
func (h *SettingsLock) Remove() error { return os.Remove(h.path) }

// Unlock lets the next holder have the settings file.
func (h *SettingsLock) Unlock() { h.unlock() }

// Settings: the settings in effect. A new set takes effect only between
// requests (BetweenRequests), so a request sees one set from its checks to
// its answer. What it returns is shared by every request: read, never
// changed.
func (st *Store) Settings() *Settings { return st.Current.Load() }

// StartSettings: the settings Zonewiki starts with, the spaces' files read
// with them (those changed since s read them: LoadSpaceBook), and the
// file's state for reloads. What is put in effect is a copy of s
// (WithSpaceBook), not s itself: ask st.Settings() for it after.
func (st *Store) StartSettings(s *Settings) {
	if st.Cfg != nil {
		s = s.WithSpaceBook(people.LoadSpaceBook(st.StatePath(people.SpaceFilesDir), s.Spaces()))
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

// SettingsError: why the file's last change wasn't taken ("": it was).
func (st *Store) SettingsError() string {
	if e := st.settingsErr.Load(); e != nil {
		return *e
	}
	return ""
}

// BeginRequest: a request starts, counted under FlightMu until its
// EndRequest, which every BeginRequest is paired with: a change of the
// settings waits for it.
func (st *Store) BeginRequest() {
	st.FlightMu.Lock()
	st.InFlight++
	st.FlightMu.Unlock()
}

// EndRequest: the last request to end puts a change waiting in effect
// itself, under FlightMu, so no request begins in between: one that began
// before a goroutine got to it would hold the change up again (an admin's
// next page, right after the one that demoted them, still saw them admin).
func (st *Store) EndRequest() {
	st.FlightMu.Lock()
	st.InFlight--
	var old, s *Settings
	if st.InFlight == 0 {
		if st.waiting != nil {
			s, st.waiting = st.waiting, nil
			old = st.swapSettings(s)
		}
		st.flightDone.Broadcast()
	}
	st.FlightMu.Unlock()
	if s != nil {
		st.tookSettings(old, s)
	}
}

// BetweenRequests puts s in effect once no request is running: now if
// none is, else when the last one ends (EndRequest). A goroutine sees to
// it that a request that doesn't end holds it up at most DrainWait (it
// then sees the change, as the log says). A change while one waits
// replaces it.
func (st *Store) BetweenRequests(s *Settings) {
	st.FlightMu.Lock()
	if st.InFlight == 0 && st.waiting == nil {
		old := st.swapSettings(s)
		st.FlightMu.Unlock()
		st.tookSettings(old, s)
		return
	}
	already := st.waiting != nil
	st.waiting = s
	if !already {
		st.waits++
	}
	wait := st.waits
	st.FlightMu.Unlock()
	if already {
		return
	}
	st.Draining.Add(1)
	go func() {
		defer st.Draining.Done()
		// The timer says when the wait is over (expired, under FlightMu),
		// not a deadline read from the clock: a timer that fired a moment
		// before such a deadline woke the loop to find time left, and it
		// slept again with nothing left to wake it, so a request that
		// didn't end held the change up for good.
		expired := false
		timer := time.AfterFunc(people.DrainWait, func() {
			st.FlightMu.Lock()
			expired = true
			st.flightDone.Broadcast()
			st.FlightMu.Unlock()
		})
		defer timer.Stop()
		st.FlightMu.Lock()
		// Until EndRequest took the change: then this wait is over, also
		// when a later change already started a wait of its own.
		for st.waiting != nil && st.waits == wait && st.InFlight > 0 && !expired {
			st.flightDone.Wait()
		}
		if st.waiting == nil || st.waits != wait {
			st.FlightMu.Unlock()
			return
		}
		if st.InFlight > 0 {
			oplog.Logf("a request still running after %s sees the settings change", people.DrainWait)
		}
		s := st.waiting
		st.waiting = nil
		old := st.swapSettings(s)
		st.FlightMu.Unlock()
		st.tookSettings(old, s)
	}()
}

// swapSettings: s in effect, under FlightMu, and what the layers above
// keep of the old settings forgotten in the same step (SettingsSwapped):
// tookSettings runs after the unlock, a request may run meanwhile, and
// must not be answered from the old settings' caches (a page a new
// noshare tag hides shown while git is told of a new remote). The
// settings before.
func (st *Store) swapSettings(s *Settings) *Settings {
	old := st.Current.Swap(s)
	st.SettingsSwapped()
	return old
}

// tookSettings: what a change in effect does besides (the remote, then
// what the layers above do: SettingsTaken), and its lines in the log
// (require-email's where why it does nothing changed:
// WarnRequireEmailIdle; an old no-login line come: WarnNoLoginIgnored);
// for a change of the spaces' files alone (the settings file read as
// before) that line alone. First of all the stores read again by the
// registry now in effect (rescanStores), so the layers above see them.
func (st *Store) tookSettings(old, s *Settings) {
	st.straysForgotten()
	st.rescanStores()
	st.tookRest(old, s)
}

// SwapSpacesNow: the spaces' files read again and put in effect now
// with the settings in effect or the change waiting (LatestSettings),
// not between requests: under FlightMu the waiting change dropped (its
// drain ends on its own) and the settings swapped, also where the
// spaces' files read as before; then the stores read again
// (rescanStores), also then: a space's move changed its folders and the
// list of the repositories, which the book doesn't show. Called with
// ReloadMu held (a space's move, under its task lock). The returned
// rest is what else a change in effect does (tookRest: the log, the
// remote, SettingsTaken), for the caller to run once it let the task
// lock go (SettingsTaken seeds tabs under it); err is the stores'
// read's (scanStores) where it failed, the table then as its rules
// leave it, not known to be at the move's new key: the caller stops
// there (the move's intent kept before "renamed"), and still runs rest,
// as the settings are swapped. A reload between the
// swap and rest may run SettingsTaken with newer settings before rest
// runs it with these: harmless, as SettingsTaken reads the settings in
// effect, not the ones it is handed. Without settings in
// effect, the stores alone are read again, which fails (no registry
// judges them: scanStores' error).
func (st *Store) SwapSpacesNow() (rest func(), err error) {
	base := st.LatestSettings()
	if base == nil {
		_, err := st.scanStores()
		return func() {}, err
	}
	s := base.WithSpaceBook(people.LoadSpaceBook(st.StatePath(people.SpaceFilesDir), base.Spaces()))
	st.FlightMu.Lock()
	st.waiting = nil
	old := st.swapSettings(s)
	st.FlightMu.Unlock()
	st.straysForgotten()
	_, err = st.scanStores()
	return func() { st.tookRest(old, s) }, err
}

// tookRest: tookSettings after the stores are read again.
func (st *Store) tookRest(old, s *Settings) {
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
	by := ""
	if a := st.SettingsAuthor.Swap(nil); a != nil && *a != "" {
		by = " (by " + *a + ")" // a change on the Users tab (ChangeSettings)
	}
	// The file isn't in git (ExcludeState): the log is its history, names
	// and keys only, never a value.
	oplog.Logf("%s%s", people.SettingsChange(old, s), by)
}

// LatestSettings: the settings in effect, or the change waiting for the
// requests running.
func (st *Store) LatestSettings() *Settings {
	st.FlightMu.Lock()
	defer st.FlightMu.Unlock()
	if st.waiting != nil {
		return st.waiting
	}
	return st.Current.Load()
}

// TakeSettings: a changed file's settings, to put in effect, and the file
// they were read from; nil if the file is as it was or has an error (and
// the error). The stores read again first where the list of the
// repositories Zonewiki made changed (rescanIfReposChanged). Called with
// ReloadMu held.
func (st *Store) TakeSettings() (s *Settings, f *settingsfile.File, err error) {
	if time.Since(st.LastLook) < people.ReloadEvery {
		return nil, nil, nil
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
		return nil, nil, nil
	}
	if fi == nil {
		// Gone (or between an editor's delete and write): keep what Zonewiki
		// has, as taking it away could open the wiki.
		st.LastStat = nil
		err := fmt.Errorf("%s was removed: Zonewiki keeps the settings it had until it is back, or a restart", people.ConfigName())
		st.SettingsFailed(err)
		return nil, nil, err
	}
	st.LastStat = fi
	f, err = people.ReadConfigFile(path)
	if err == nil {
		s, err = people.LoadSettings(f)
	}
	if err == nil {
		err = loginTakenAway(st.LatestSettings(), s)
	}
	if err != nil {
		st.SettingsFailed(err)
		return nil, nil, err
	}
	st.settingsErr.Store(nil)
	people.WarnReadable(path)
	logNonASCIIEmails(s)
	return s, f, nil
}

// loginTakenAway: why the settings s, read from a changed file, aren't
// taken over old, those in effect. A wiki with users is named (format 2)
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
		return fmt.Errorf("%s names no user now: a wiki that has users keeps at least one (its files are theirs in format %d), "+
			"so Zonewiki keeps the settings it had. Restore %s from a backup, or add a user (zonewiki user add NAME)",
			people.ConfigName(), SpacesFormat, people.ConfigName())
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
