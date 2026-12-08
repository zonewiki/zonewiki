// The settings in effect (docs/spec/users.md, docs/spec/deployment.md):
// the settings file, .zone/config, read again when it changes and put in
// effect between requests (betweenRequests), so adding a user or changing a
// password needs no restart. What the file says and how it is parsed is
// package people's (internal/people/configfile.go).

package wiki

import (
	"errors"
	"fmt"
	"os"
	"time"
	_ "time/tzdata" // the timezones by name (LoadZone), on a host that has no database of them
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
)

// ConfigPath: the wiki's settings file, .zone/config in Zonewiki's folder
// (StatePath), which is never in git.
func (wk *Wiki) ConfigPath() string { return wk.StatePath("config") }

// Settings: the settings in effect. A new set takes effect only between
// requests (betweenRequests), so a request sees one set from its checks to
// its answer. What it returns is shared by every request: read, never
// changed.
func (wk *Wiki) Settings() *Settings { return wk.Current.Load() }

// StartSettings: the settings Zonewiki starts with, the spaces' files read
// with them (those changed since s read them: LoadSpaceBook), and the
// file's state for reloads. What is put in effect is a copy of s
// (WithSpaceBook), not s itself: ask wk.Settings() for it after.
func (wk *Wiki) StartSettings(s *Settings) {
	if wk.Cfg != nil {
		s = s.WithSpaceBook(people.LoadSpaceBook(wk.StatePath(people.SpaceFilesDir), s.Spaces()))
	}
	wk.Current.Store(s)
	wk.settingsErr.Store(nil)
	wk.reloadMu.Lock()
	wk.lastStat, _ = os.Stat(wk.ConfigPath())
	wk.lastLook = time.Now()
	wk.reloadMu.Unlock()
	if wk.lastStat != nil {
		people.WarnReadable(wk.ConfigPath())
	}
	logNonASCIIEmails(s)
}

// SettingsError: why the file's last change wasn't taken ("": it was).
func (wk *Wiki) SettingsError() string {
	if e := wk.settingsErr.Load(); e != nil {
		return *e
	}
	return ""
}

// ReloadSettings: if the settings file changed (looked at no more often than
// ReloadEvery), its settings take effect between requests (betweenRequests).
// A file with an error, or one that is gone, keeps the settings from before,
// and the log says why (settingsFailed).
func (wk *Wiki) ReloadSettings() { _ = wk.reloadSettings() }

// reloadSettings: ReloadSettings, one look at a time from the file's read
// to the settings put in effect (reloadMu), so two never cross; the
// spaces' files are looked at with it, and where only they changed they
// are taken up with the settings as they are (takeSpaces). Returns
// why the file's settings were refused, nil when they were taken or
// nothing changed. Only settings takeSettings checked are put in effect:
// the first users (usersCame: format 2 first, noshare in spaces/ too) add
// to the file takeSettings read, and where the file changed since, nothing
// is taken from this look and the next takes the newest through the checks.
func (wk *Wiki) reloadSettings() error {
	wk.reloadMu.Lock()
	defer wk.reloadMu.Unlock()
	due := time.Since(wk.lastLook) >= people.ReloadEvery
	s, f, err := wk.takeSettings()
	if s == nil {
		if due {
			wk.takeSpaces() // the settings as they are, a file with an error too: the spaces' files alone
		}
		return err
	}
	s, err = wk.usersCame(wk.LatestSettings(), s, f)
	if s != nil {
		s = s.WithSpaceBook(people.LoadSpaceBook(wk.StatePath(people.SpaceFilesDir), wk.LatestSettings().Spaces()))
	}
	switch {
	case errors.Is(err, errSettingsMoved):
		wk.lastStat = nil // the next look takes the newest file
		return nil
	case err != nil:
		wk.settingsFailed(err)
		return err
	}
	wk.betweenRequests(s)
	return nil
}

// BeginRequest: a request starts, counted under FlightMu until its
// EndRequest, which every BeginRequest is paired with: a change of the
// settings waits for it.
func (wk *Wiki) BeginRequest() {
	wk.FlightMu.Lock()
	wk.InFlight++
	wk.FlightMu.Unlock()
}

// EndRequest: the last request to end puts a change waiting in effect
// itself, under FlightMu, so no request begins in between: one that began
// before a goroutine got to it would hold the change up again (an admin's
// next page, right after the one that demoted them, still saw them admin).
func (wk *Wiki) EndRequest() {
	wk.FlightMu.Lock()
	wk.InFlight--
	var old, s *Settings
	if wk.InFlight == 0 {
		if wk.waiting != nil {
			s, wk.waiting = wk.waiting, nil
			old = wk.Current.Swap(s)
		}
		wk.flightDone.Broadcast()
	}
	wk.FlightMu.Unlock()
	if s != nil {
		wk.tookSettings(old, s)
	}
}

// betweenRequests puts s in effect once no request is running: now if
// none is, else when the last one ends (EndRequest). A goroutine sees to
// it that a request that doesn't end holds it up at most DrainWait (it
// then sees the change, as the log says). A change while one waits
// replaces it.
func (wk *Wiki) betweenRequests(s *Settings) {
	wk.FlightMu.Lock()
	if wk.InFlight == 0 && wk.waiting == nil {
		old := wk.Current.Swap(s)
		wk.FlightMu.Unlock()
		wk.tookSettings(old, s)
		return
	}
	already := wk.waiting != nil
	wk.waiting = s
	if !already {
		wk.waits++
	}
	wait := wk.waits
	wk.FlightMu.Unlock()
	if already {
		return
	}
	wk.Draining.Add(1)
	go func() {
		defer wk.Draining.Done()
		timer := time.AfterFunc(people.DrainWait, func() {
			wk.FlightMu.Lock()
			wk.flightDone.Broadcast()
			wk.FlightMu.Unlock()
		})
		defer timer.Stop()
		deadline := time.Now().Add(people.DrainWait)
		wk.FlightMu.Lock()
		// Until EndRequest took the change: then this wait is over, also
		// when a later change already started a wait of its own.
		for wk.waiting != nil && wk.waits == wait && wk.InFlight > 0 && time.Now().Before(deadline) {
			wk.flightDone.Wait()
		}
		if wk.waiting == nil || wk.waits != wait {
			wk.FlightMu.Unlock()
			return
		}
		if wk.InFlight > 0 {
			oplog.Logf("a request still running after %s sees the settings change", people.DrainWait)
		}
		s := wk.waiting
		wk.waiting = nil
		old := wk.Current.Swap(s)
		wk.FlightMu.Unlock()
		wk.tookSettings(old, s)
	}()
}

// tookSettings: what a change in effect does besides (the remote, the
// noshare cache), and its line in the log; for a change of the spaces'
// files alone (the settings file read as before) that line alone.
func (wk *Wiki) tookSettings(old, s *Settings) {
	if old != nil && old.Spaces() != s.Spaces() {
		oplog.Logf("took up the spaces' files in %s/%s/: %s", people.StateDirName, people.SpaceFilesDir, people.SpacesChange(old.Spaces(), s.Spaces()))
	}
	if old != nil && s.SameFile(old) {
		return // the spaces' files alone
	}
	oplog.Logf("reloaded %s", people.ConfigName())
	wk.applySettings(old, s)
	// Who has an address, and the wiki's timezone, say when the morning's
	// mail is due: its loop looks again now, and says so in .zone/wake.
	wk.kickDigests()
	by := ""
	if a := wk.settingsAuthor.Swap(nil); a != nil && *a != "" {
		by = " (by " + *a + ")" // a change on the Users tab (ChangeSettings)
	}
	// The file isn't in git (ExcludeState): the log is its history, names
	// and keys only, never a value.
	oplog.Logf("%s%s", people.SettingsChange(old, s), by)
}

// LatestSettings: the settings in effect, or the change waiting for the
// requests running.
func (wk *Wiki) LatestSettings() *Settings {
	wk.FlightMu.Lock()
	defer wk.FlightMu.Unlock()
	if wk.waiting != nil {
		return wk.waiting
	}
	return wk.Current.Load()
}

// takeSettings: a changed file's settings, to put in effect, and the file
// they were read from; nil if the file is as it was or has an error (and
// the error). Called with reloadMu held.
func (wk *Wiki) takeSettings() (s *Settings, f *settingsfile.File, err error) {
	if time.Since(wk.lastLook) < people.ReloadEvery {
		return nil, nil, nil
	}
	wk.lastLook = time.Now()
	path := wk.ConfigPath()
	st, err := os.Stat(path)
	if err != nil {
		st = nil
	}
	if st == nil && wk.lastStat == nil || st != nil && wk.lastStat != nil && os.SameFile(st, wk.lastStat) &&
		st.ModTime().Equal(wk.lastStat.ModTime()) && st.Size() == wk.lastStat.Size() {
		return nil, nil, nil
	}
	if st == nil {
		// Gone (or between an editor's delete and write): keep what Zonewiki
		// has, as taking it away could open the wiki.
		wk.lastStat = nil
		err := fmt.Errorf("%s was removed: Zonewiki keeps the settings it had until it is back, or a restart", people.ConfigName())
		wk.settingsFailed(err)
		return nil, nil, err
	}
	wk.lastStat = st
	f, err = people.ReadConfigFile(path)
	if err == nil {
		s, err = wk.LoadRunning(f)
	}
	if old := wk.LatestSettings(); err == nil && old.AuthOn() && !s.AuthOn() {
		// The users (or the password) gone: everyone could get in, and
		// spaces/ would be an ordinary folder. Only on purpose, a restart,
		// which a wiki with users in its history takes only with no-login =
		// yes (MissingUsers). The wiki had a login a moment ago, so that is
		// known without git: whatever the file says, no-login = yes too
		// (an emptied file, a truncation, is never taken).
		err = fmt.Errorf("%s sets no users and no password now, which leaves the wiki without a login "+
			"(and %s/ open to everyone): Zonewiki takes that only at its next start, "+
			"and where its history has users' changes only with no-login = yes", people.ConfigName(), place.SpacesFolder())
	}
	if err != nil {
		wk.settingsFailed(err)
		return nil, nil, err
	}
	wk.settingsErr.Store(nil)
	people.WarnReadable(path)
	logNonASCIIEmails(s)
	return s, f, nil
}

// logNonASCIIEmails: each address from before the ASCII rule in the
// settings s, logged once each time they are taken.
func logNonASCIIEmails(s *Settings) {
	for _, line := range people.NonASCIIEmailLines(s) {
		oplog.Logf("%s", line)
	}
}

// LoadRunning: the settings f sets, as this deployment (wk.Cfg) takes
// them, or why it doesn't: what LoadSettings refuses, and require-email
// where the deployment sends no mail (requireEmailRefused). A reload, a
// write of the file and zonewiki config check ask it, so none of them
// takes what the next start would refuse.
func (wk *Wiki) LoadRunning(f *settingsfile.File) (*Settings, error) {
	s, err := people.LoadSettings(f)
	if err == nil {
		err = requireEmailRefused(wk.Cfg, s)
	}
	return s, err
}

func (wk *Wiki) settingsFailed(err error) {
	msg := err.Error() + " (Zonewiki keeps its settings from before)"
	wk.settingsErr.Store(&msg)
	oplog.Logf("%s", msg)
}

// applySettings: what changes with the settings beyond reading them: the
// git remote, the noshare cache, the links of who is no admin, and the
// connections of who is no user any more, however they went (the admin
// page ends them too, at once): else one came alive again for a user later
// made under that name.
func (wk *Wiki) applySettings(old, s *Settings) {
	wk.endGoneUsersGrants(s)
	if s.GitRemote != old.GitRemote {
		wk.setGitRemote()
	}
	wk.noshareMu.Lock()
	clear(wk.noshareCache)
	wk.noshareMu.Unlock()
	wk.endFormerAdminsLinks(s)
}
