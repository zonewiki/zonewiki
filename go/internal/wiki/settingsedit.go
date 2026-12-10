// The settings file's edits, the same for the commands (commands.go) and
// the browser (the admin page, the Groups page, sign-up and the links): a
// user's role, groups and whether disabled, a group's section, a file
// saved only when the settings it makes are good and onto the file as it
// was read (SaveConfig), and a change the running Zonewiki takes at once
// (ChangeSettings). And a group in a line, and who a change took out of
// one.

package wiki

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
)

// SaveConfig writes f, if the settings it makes are good, and carries what
// it does to the users' and groups' names into the spaces' lists
// (saveConfig).
func (wk *Wiki) SaveConfig(f *settingsfile.File) error {
	_, moved, err := wk.saveConfig(f, "", nil)
	if moved {
		return fmt.Errorf("not changed: %s changed while this command ran. Run it again.", people.ConfigName())
	}
	return err
}

// errSettingsMoved: the settings file changed since it was read, so a
// write onto it is not made (saveConfig's moved).
var errSettingsMoved = errors.New("the settings file changed since it was read")

// saveConfig: SaveConfig, and the written file's stat, taken while the
// file is still locked (what a reload has seen: LastStat); moved: the file
// on disk isn't the one f was read from, and nothing is written.
//
// Under the same lock, what the change does to the names a space's list
// may name (spaceentries.go), against the settings before it
// (settingsBefore): a user or group it makes has every entry already
// naming it taken out first, and the file isn't written if that can't be
// done (entriesStuck), nor for a group of a name no group may have
// (GroupNameKept); after the write a user or group it ends has its entries
// taken out, and a group renamed (renamed: old → new name, by its
// operation) its entries carried to the new name; and each space whose
// people it changes by way of a group or admins has a line of who came
// in and left (logPeopleMoved). by is who a line of .zone/spaces.log
// names ("" for Zonewiki or the host).
func (wk *Wiki) saveConfig(f *settingsfile.File, by string, renamed map[string]string) (st os.FileInfo, moved bool, err error) {
	if len(f.Lines) == 0 || !strings.HasPrefix(strings.TrimSpace(f.Lines[0]), "#") {
		header := []string{"# Zonewiki's settings and users (docs/spec/users.md). " +
			"Zonewiki reloads this file when it changes."}
		if len(f.Lines) > 0 && strings.TrimSpace(f.Lines[0]) != "" {
			header = append(header, "")
		}
		f.Lines = append(header, f.Lines...)
	}
	parsed, err := people.ParseConfig(f.Text())
	var s *Settings
	if err == nil {
		s, err = people.LoadSettings(parsed)
	}
	if err == nil {
		err = people.KeepsAdmin(SettingsOf(f.Read), s)
	}
	if err == nil {
		err = noLoginBesideLogin(f, s)
	}
	if err != nil {
		return nil, false, fmt.Errorf("not changed: %w", err)
	}
	// One command at a time, and only onto the file it read: another's
	// change in between (a command, an editor) isn't overwritten.
	if err := os.MkdirAll(filepath.Dir(wk.ConfigPath()), 0o777); err != nil {
		return nil, false, err
	}
	unlock, err := store.LockFile(wk.ConfigPath() + ".lock")
	if err != nil {
		return nil, false, err
	}
	defer unlock()
	b, err := os.ReadFile(wk.ConfigPath())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, false, err
	}
	if string(b) != f.Read {
		return nil, true, errSettingsMoved
	}
	before, known := wk.settingsBefore(f.Read)
	if !known {
		// Which users and groups there were isn't known, so neither which
		// names the change makes, whose entries would have to be taken out
		// first: a user it makes would be in every space an entry of an
		// earlier one of their name left. Mended first, the file says.
		return nil, false, fmt.Errorf("not changed: %w", refusal.Refuse(msgSettingsUnknown, settingsError(f.Read)))
	}
	if err := keptNameCome(before, s); err != nil {
		return nil, false, fmt.Errorf("not changed: %w", err)
	}
	come, gone := namesChange(before, s)
	if file, err := wk.takeOutEntries(by, come); err != nil {
		return nil, false, fmt.Errorf("not changed: %w", entriesStuck(before, by, come, file, err))
	}
	if err := settingsfile.Write(wk.ConfigPath(), f.Text()); err != nil {
		return nil, false, err
	}
	st, err = os.Stat(wk.ConfigPath())
	wk.entriesAfter(by, gone, renamed, s)
	if known {
		wk.logPeopleMoved(by, before, s, renamed)
	}
	return st, false, err
}

// settingsError: what is wrong with the settings text makes, nil if
// nothing is.
func settingsError(text string) error {
	f, err := people.ParseConfig(text)
	if err == nil {
		_, err = people.LoadSettings(f)
	}
	return err
}

// settingsBefore: the settings a change of the file read as text starts
// from, for the names it makes and ends (namesChange): those text makes;
// where it has an error, those in effect, which Zonewiki took from the
// file when it last could (a reload keeps them over a file with an error;
// a name the change makes or ends against them has its entries taken out
// as any other's). known false when there are none (a host command run
// beside no Zonewiki): then the change isn't written, as which names it
// makes and ends isn't known (mended by hand, the file is read as a
// settings file changed by hand is, and touches no list). Never the empty
// settings SettingsOf gives for a file with an error, against which every
// user and group would count as made, and every entry naming one would be
// taken out.
func (wk *Wiki) settingsBefore(text string) (s *Settings, known bool) {
	if f, err := people.ParseConfig(text); err == nil {
		if s, err := people.LoadSettings(f); err == nil {
			return s, true
		}
	}
	if s := wk.Settings(); s != nil {
		return s, true
	}
	return nil, false
}

// entriesStuck: why a change that makes the names come isn't written,
// where the entries already naming them can't be taken out of file (err):
// to the host (by "") and an admin the file and why, to mend it; to anyone
// else (someone signing up, a group's maker) only that it can't be done
// now, no space named, and the log tells the host.
func entriesStuck(before *Settings, by string, come []string, file string, err error) error {
	if by == "" || before.IsAdmin(by) {
		return refusal.Refuse(msgEntriesFileStuck, strings.Join(come, ", "), file, err)
	}
	oplog.Logf("%s can't be changed (%v): %s isn't made for %s until the entries naming it there can be taken out", file, err, strings.Join(come, ", "), by)
	return refusal.RefuseAs(refusal.RefusedConflict, msgEntriesNotNow)
}

// noLoginBesideLogin: f, whose settings are s, without no-login beside a
// login. no-login = yes is consent given while the wiki had no
// login, which a file that later lost its users would start open on
// (StartKind), so no write leaves it beside a user or a password. Set
// now on a wiki with a login, it is refused; there already (a first user
// or a password added, or a file from before), it goes.
func noLoginBesideLogin(f *settingsfile.File, s *Settings) error {
	if !s.AuthOn() || !s.NoLogin {
		return nil
	}
	if was := SettingsOf(f.Read); was.AuthOn() && !was.NoLogin {
		return errors.New("no-login = yes means no login, and the wiki has users or a password. " +
			"A wiki with users keeps them; a password goes with zonewiki config unset password.")
	}
	f.Unset("", "no-login")
	return nil
}

// SettingsOf: the settings text makes; empty ones if it has an error (a
// file Zonewiki doesn't start with has no admin to keep).
func SettingsOf(text string) *Settings {
	if f, err := people.ParseConfig(text); err == nil {
		if s, err := people.LoadSettings(f); err == nil {
			return s
		}
	}
	return &Settings{}
}

// SetUserRole writes a user's role in the settings file (editor, the
// default: no key). One edit for the command and the admin page.
func SetUserRole(f *settingsfile.File, name, role string) {
	if role == people.RoleEditor {
		f.Unset(name, "role")
	} else {
		f.Set(name, "role", role)
	}
}

// SetUserDisabled writes whether a user is disabled; enabled, they are
// approved too (pending goes: a sign-up waiting for an admin). One edit
// for the command and the admin page.
func SetUserDisabled(f *settingsfile.File, name string, disabled bool) {
	if disabled {
		f.Set(name, "disabled", "yes")
		return
	}
	f.Unset(name, "disabled")
	f.Unset(name, "pending")
}

// SetGroups writes a user's groups in the settings file (none: no key).
func SetGroups(f *settingsfile.File, name string, groups []string) {
	if len(groups) == 0 {
		f.Unset(name, "groups")
	} else {
		f.Set(name, "groups", strings.Join(groups, ", "))
	}
}

// SetIncludes writes what a group includes in the settings file (nothing:
// no key, and no section when it says nothing else: the group is its name
// on users again).
func SetIncludes(f *settingsfile.File, name string, includes []string) {
	setGroupKey(f, name, "includes", includes)
}

// SetOwners writes a group's owners in the settings file (none: no key).
func SetOwners(f *settingsfile.File, name string, owners []string) {
	setGroupKey(f, name, "owners", owners)
}

// setGroupKey writes a key of a group's section (no values: the key goes,
// and with its last key the section).
func setGroupKey(f *settingsfile.File, name, key string, values []string) {
	if len(values) > 0 {
		f.SetGroup(name, key, strings.Join(values, ", "))
		return
	}
	f.UnsetGroup(name, key)
	if parsed, err := people.ParseConfig(f.Text()); err == nil {
		if g := parsed.Group(name); g != nil && len(g.Values) == 0 {
			f.RemoveGroup(name)
		}
	}
}

// GroupLine: a group as the commands and the admin page say it: "product
// includes dev, design: alice, bob", "dev: alice", "old: nobody is in it".
func GroupLine(s *Settings, group string) string {
	line := group
	if in := s.Includes[group]; len(in) > 0 {
		line += " includes " + strings.Join(in, ", ")
	}
	if owners := s.Owners[group]; len(owners) > 0 {
		line += " (owners: " + strings.Join(owners, ", ") + ")"
	}
	if members := s.GroupMembers(group); len(members) > 0 {
		return line + ": " + strings.Join(members, ", ")
	}
	return line + ": nobody is in it"
}

// LeftGroup: who was in group with the settings before and is no longer,
// A–Z: whom a narrowing takes its lists and pages from.
func LeftGroup(before, now *Settings, group string) []string {
	var left []string
	for _, name := range before.GroupMembers(group) {
		if !now.MemberOf(name, group) {
			left = append(left, name)
		}
	}
	return left
}

// ChangeSettings applies edit to the settings file and saves it as the
// commands do (SaveConfig), then has Zonewiki take it now instead of within
// the second (it takes effect once the requests running end, this one
// too). The log names user as who made it.
func (wk *Wiki) ChangeSettings(user string, edit func(f *settingsfile.File) error) error {
	return wk.changeSettings(user, nil, edit)
}

// changeSettings: ChangeSettings, renamed saying which groups the change
// renames (old → new name), so the spaces' lists carry them (saveConfig).
func (wk *Wiki) changeSettings(user string, renamed map[string]string, edit func(f *settingsfile.File) error) error {
	f, err := people.ReadConfigFile(wk.ConfigPath())
	if err != nil {
		return err
	}
	existed := f != nil
	if f == nil {
		f = settingsfile.Empty()
	}
	if err := edit(f); err != nil {
		return err
	}
	if _, moved, err := wk.saveConfig(f, user, renamed); moved {
		return fmt.Errorf("not changed: %s changed while this was saved. Try again.", people.ConfigName())
	} else if err != nil {
		return err
	}
	wk.SettingsAuthor.Store(&user)
	wk.ReloadMu.Lock()
	wk.LastLook = time.Time{}
	wk.ReloadMu.Unlock()
	if err := wk.reloadSettings(); err != nil {
		// Refused (the first users, where the naming can't be done): the
		// change is taken back, and its form says why.
		if back := wk.settingsChangeTakenBack(f, existed); back != nil {
			return fmt.Errorf("refused (%v), %w", err, back) // not SettingsRefused: the form isn't to say "not changed"
		}
		return &SettingsRefused{err}
	}
	return nil
}

// settingsChangeTakenBack: a change changeSettings wrote (f.Text()) and
// the reload refused, taken back: the file as it was before (f.Read, or
// none where there was none, existed false). An error where the file
// isn't that after (changed since, by a host or by a naming whose own
// take-back failed, or a write that failed): the change may be in it, so
// it isn't "not changed".
func (wk *Wiki) settingsChangeTakenBack(f *settingsfile.File, existed bool) error {
	now, err := os.ReadFile(wk.ConfigPath())
	if err == nil && string(now) == f.Text() {
		if existed {
			err = settingsfile.Write(wk.ConfigPath(), f.Read)
		} else {
			err = os.Remove(wk.ConfigPath())
		}
		if err == nil {
			return nil
		}
	} else if existed && err == nil && string(now) == f.Read || !existed && errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return fmt.Errorf("and %s couldn't be taken back as it was before the change (%v; it may hold the change): look at it",
		people.ConfigName(), cmp.Or(err, errSettingsMoved))
}

// ReloadSettings: if the settings file changed (looked at no more often than
// ReloadEvery), its settings take effect between requests (BetweenRequests).
// A file with an error, or one that is gone, keeps the settings from before,
// and the log says why (SettingsFailed).
func (wk *Wiki) ReloadSettings() { _ = wk.reloadSettings() }

// reloadSettings: ReloadSettings, one look at a time from the file's read
// to the settings put in effect (ReloadMu), so two never cross; the
// spaces' files are looked at with it, and where only they changed they
// are taken up with the settings as they are (TakeSpaces). Returns
// why the file's settings were refused, nil when they were taken or
// nothing changed. Only settings TakeSettings checked are put in effect:
// the first users (nameAtReload: the wiki named first, noshare in spaces/
// too) add to the file TakeSettings read, and where the file changed since, nothing
// is taken from this look and the next takes the newest through the checks.
func (wk *Wiki) reloadSettings() error {
	wk.ReloadMu.Lock()
	defer wk.ReloadMu.Unlock()
	due := time.Since(wk.LastLook) >= people.ReloadEvery
	s, f, err := wk.TakeSettings()
	if s == nil {
		if due {
			wk.TakeSpaces() // the settings as they are, a file with an error too: the spaces' files alone
		}
		return err
	}
	s, err = wk.nameAtReload(wk.LatestSettings(), s, f)
	if s != nil {
		s = s.WithSpaceBook(people.LoadSpaceBook(wk.StatePath(people.SpaceFilesDir), wk.LatestSettings().Spaces()))
	}
	switch {
	case errors.Is(err, errSettingsMoved):
		wk.LastStat = nil // the next look takes the newest file
		return nil
	case err != nil:
		wk.SettingsFailed(err)
		return err
	}
	wk.BetweenRequests(s)
	return nil
}

// SettingsRefused: a change of the settings file that was written and
// then not taken (reloadSettings refused it), so it was taken back; a
// form that made it shows Error to who made it.
type SettingsRefused struct{ err error }

func (e *SettingsRefused) Error() string { return "not changed: " + e.err.Error() }
