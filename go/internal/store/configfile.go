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
// Open to main as a path, no page, to the helpers for a test's settings
// file.
//
//zone:door main wikitest accesstest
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
// (ShareSettings). Taken once in a call chain: a second take waits on the
// first.
// Open to main for adopt and the import, which write a wiki's settings
// under it.
//
//zone:door main
func (st *Store) LockSettings() (*SettingsLock, error) {
	unlock, err := st.takeSettingsLock(false)
	if err != nil {
		return nil, err
	}
	return &SettingsLock{path: st.ConfigPath(), unlock: unlock}, nil
}

// ShareSettings takes the settings file's lock shared, for a write of a
// space's file (access's LockSpaceFile, which takes that file's own lock
// under it): the spaces' writers run beside each other and wait only
// while LockSettings is held (a change of the settings file), which waits for them. Held until unlock.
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
// nothing takes ReloadMu under a shared hold. LockSettings is taken under
// ReloadMu, by the reload's naming (nameAtReload, only while the settings in
// effect have no users) and by a space's deletion for good on any wiki
// (eraseLocked), so ReloadMu is never taken under LockSettings: the two
// would wait on each other. Only adopt does, in a command's own process,
// which runs neither.
// Open to main for the user commands, to storetest for a test's start.
//
//zone:door main storetest
func (st *Store) ShareSettings() (unlock func(), err error) { return st.takeSettingsLock(true) }

// takeSettingsLock: the settings file's lock, shared where shared, .zone
// made first, and kept out of a repository around the wiki where it was
// (IgnoreState): the commands before a first start and an import write
// their secrets under this lock. FormatRefusal's error, once it has it,
// where that says one, the lock let go.
func (st *Store) takeSettingsLock(shared bool) (unlock func(), err error) {
	path := st.ConfigPath()
	if err := os.MkdirAll(st.Cfg.Data, 0o777); err != nil {
		return nil, err
	}
	if err := os.Mkdir(filepath.Dir(path), 0o777); err == nil {
		st.IgnoreState()
	} else if !errors.Is(err, fs.ErrExist) {
		return nil, err
	}
	unlock, err = lockFile(path+".lock", shared, true)
	if err != nil {
		return nil, err
	}
	if st.FormatRefusal != nil {
		if err := st.FormatRefusal(st.Cfg.Data); err != nil {
			unlock()
			return nil, err
		}
	}
	return unlock, nil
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
// Open to the doors as a setting, to the helpers for a test's wiki.
//
//zone:door main web mcp wikitest storetest accesstest
func (st *Store) Settings() *Settings { return st.Current.Load() }

// StartSettings: the settings Zonewiki starts with, the spaces' files read
// with them (those changed since s read them: LoadSpaceBook), and the
// file's state for reloads. What is put in effect is a copy of s
// (WithSpaceBook), not s itself: ask st.Settings() for it after.
// Open to main for a start, to wikitest for a test's.
//
//zone:door main wikitest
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
	logOddLines(s)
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
// Open as a setting, no page.
//
//zone:door main web
func (st *Store) SettingsError() string {
	if e := st.settingsErr.Load(); e != nil {
		return *e
	}
	return ""
}

// PutInEffect: s in effect now, whatever requests run, and the stores read
// again by the registry it brings (rescanStores), so a space it makes has
// its store. Called with ReloadMu held, which keeps two changes apart;
// rest, always run by the caller once it let ReloadMu go and before it
// answers (a change another request's look took may be answered before
// that look's rest ends), is what else a change in effect does: the
// stores of the spaces and users it brings made (MakeStores), then
// tookRest, which writes in a new editor's home; as those wait for the
// settings file's, the task files' and the commits' locks.
//
// What a layer above keeps of the settings it keeps by the set it was
// judged by (Pages.NoshareCache), as requests run across the swap. A set
// is put in effect once and never again, so what goes in is a copy of s,
// also where s was in effect before: an answer is known to be of one set
// by the same pointer before and after it (Access.UnderOneSet), which a
// set gone and come back would pass for.
func (st *Store) PutInEffect(s *Settings) (rest func()) {
	took := st.swapSettings(s.WithSpaceBook(s.Spaces()))
	st.straysForgotten()
	st.rescanStores()
	return func() {
		st.MakeStores()
		took()
	}
}

// SettingsWrote: a change of the settings file: who made it ("" a command),
// the text it was written onto and the one it wrote. A set read from other
// text than Text, or put in effect over one of other text than From, holds
// someone else's change too, or theirs alone, and is named after no one.
type SettingsWrote struct{ By, From, Text string }

// swapSettings: s, a set never in effect before (PutInEffect), in effect;
// rest is tookRest of it. Who made a change of the settings file is read
// here, under ReloadMu, so its log line names no later change's.
func (st *Store) swapSettings(s *Settings) (rest func()) {
	old := st.Current.Swap(s)
	by := ""
	if old == nil || !s.SameFile(old) {
		if w := st.SettingsWrote.Load(); w != nil && w.By != "" && old != nil && old.ReadFrom(w.From) && s.ReadFrom(w.Text) {
			by = " (by " + w.By + ")" // a change on the Users tab (ChangeSettings)
			// Named once: the same change made by hand later is no one's.
			st.SettingsWrote.CompareAndSwap(w, nil)
		}
	}
	return func() { st.tookRest(old, s, by) }
}

// SwapSpacesNow: the spaces' files read again and put in effect with the
// settings in effect, then the stores read again (scanStores), also where
// the files read as before: a space's deletion changed its folder and the
// list of the repositories. For a deletion for good, with ReloadMu and the
// task lock held. err: the stores couldn't be read; the settings are
// swapped still.
func (st *Store) SwapSpacesNow() error {
	st.SwapGoingNow()
	st.straysForgotten()
	_, err := st.scanStores()
	return err
}

// SwapGoingNow: which spaces are going (WithSpacesOf) read again and in
// effect now, with the spaces' files: once a deletion's intent is written,
// before anyone is answered, and once it is removed. The stores are left
// as they are. With ReloadMu held; as the settings file's are those in
// effect, nothing of tookRest is to do but the spaces' files' line.
func (st *Store) SwapGoingNow() {
	base := st.Settings()
	if base == nil {
		return
	}
	s := st.WithSpacesOf(base, base)
	st.Current.Store(s)
	logSpacesTaken(base, s)
}

// logSpacesTaken: the log's line on the spaces' files s took up over old's;
// none where they read as before.
func logSpacesTaken(old, s *Settings) {
	if old.Spaces() != s.Spaces() {
		oplog.Logf("took up the spaces' files in %s/%s/: %s", people.StateDirName, people.SpaceFilesDir, people.SpacesChange(old.Spaces(), s.Spaces()))
	}
}

// tookRest: what a change in effect does besides, once its stores are read
// again (what the layers above do: SettingsTaken, before it that
// git-remote is ignored: sayRemoteIgnored), and
// its lines in the log (require-email's where why it does nothing changed:
// WarnRequireEmailIdle; an old no-login line come: WarnNoLoginIgnored),
// by saying who made it; for a change of the spaces' files alone (the
// settings file read as before) that line alone. Run with ReloadMu let
// go, so two changes' may cross. A late one's sweeps only end more: a
// connection or a link the settings refuse by then, or one of a user made
// again or an admin raised again just then, which has to be made anew (an
// invite link already mailed opens nothing).
func (st *Store) tookRest(old, s *Settings, by string) {
	if old != nil {
		logSpacesTaken(old, s)
		if s.SameFile(old) {
			return // the spaces' files alone
		}
	}
	oplog.Logf("reloaded %s", people.ConfigName())
	st.WarnRequireEmailIdle(old, s)
	st.WarnNoLoginIgnored(old, s)
	if s.GitRemote != old.GitRemote {
		st.sayRemoteIgnored()
	}
	// Not nil-guarded: NewWiki sets it, and a wiki without it panics here
	// rather than keep a gone user's connections or a former admin's links.
	st.SettingsTaken(old, s)
	// The file isn't in git (ExcludeState): the log is its history, names
	// and keys only, never a value.
	oplog.Logf("%s%s", people.SettingsChange(old, s), by)
}

// TakeSettings: a changed file's settings, to put in effect; nil if the
// file is as it was, can't be read or has an error (and the error); one
// that can't be read is read again at the next look, changed or not. The
// stores read again first where the list of the repositories Zonewiki made
// changed (rescanIfReposChanged). Called with ReloadMu held.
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
	same := sameStat(fi, st.LastStat)
	if same && !st.unread {
		return nil, nil
	}
	if fi == nil {
		// Gone (or between an editor's delete and write): keep what Zonewiki
		// has, as taking it away could open the wiki.
		st.LastStat, st.unread = nil, false
		err := fmt.Errorf("%s was removed: Zonewiki keeps the settings it had until it is back, or a restart", people.ConfigName())
		st.SettingsFailed(err)
		return nil, err
	}
	st.LastStat = fi
	f, err := people.ReadConfigFile(path)
	st.unread = errors.As(err, new(*fs.PathError))
	if same && st.unread {
		return nil, err // said at the first look that couldn't read it
	}
	if err == nil {
		s, err = people.LoadSettings(f)
	}
	if err == nil {
		err = loginTakenAway(st.Settings(), s)
	}
	if err != nil {
		st.SettingsFailed(err)
		return nil, err
	}
	st.settingsErr.Store(nil)
	people.WarnReadable(path)
	logOddLines(s)
	return s, nil
}

// sameStat: a and b are one file, unchanged by its time and size, or both
// nil, no file.
func sameStat(a, b os.FileInfo) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return os.SameFile(a, b) && a.ModTime().Equal(b.ModTime()) && a.Size() == b.Size()
}

// loginTakenAway: why the settings s, read from a changed file, aren't
// taken over old, those in effect. A wiki with users is named
// and stays so: its users' ~/ folders and the made spaces stay theirs,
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

// logOddLines: what the settings s take from the file but no longer write
// so, each logged once each time they are taken: an address from before the
// ASCII rule, and a group's id that is none.
func logOddLines(s *Settings) {
	for _, line := range append(people.NonASCIIEmailLines(s), people.GroupIDLines(s)...) {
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
