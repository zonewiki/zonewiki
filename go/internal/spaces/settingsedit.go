// The settings file's edits, the same for the commands (commands.go) and
// the browser (the admin page, the Groups page, sign-up and the links): a
// user's role, groups and whether disabled, a group's section, a file
// saved only when the settings it makes are good and onto the file as it
// was read (SaveConfig), and a change the running Zonewiki takes at once
// (ChangeSettings). And a group in a line, and who a change took out of
// one.

package spaces

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// SaveConfig writes f, if the settings it makes are good, and carries what
// it does to the users' and groups' names into the spaces' lists
// (saveConfig). A command's: the share links of who lost their right by it
// end with it (sharesWritten); where they couldn't, SharesLeft of the error,
// and the change stands.
func (sps *Spaces) SaveConfig(f *settingsfile.File) error { return sps.SaveConfigFor(f, NotSaid) }

// SaveConfigFor: SaveConfig of the wiki's first user with their answer who
// the wiki is for (keepWhoFor): the main space's list is on disk before the
// user is. AnswerNotKept where it can't be, and nothing is written.
func (sps *Spaces) SaveConfigFor(f *settingsfile.File, answer WhoFor) error {
	st, err := sps.saveConfig(f, "", nil, answer)
	if errors.Is(err, errSettingsMoved) {
		return settingsMovedError()
	}
	if err == nil {
		err = st.sharesErr
	}
	return err
}

// sharesLeftError: SaveConfig's where the change is made and the share links
// it ends are left.
type sharesLeftError struct{ err error }

// Error: what is left, and what to do.
func (e sharesLeftError) Error() string {
	return fmt.Sprintf("the change is made, but the share links whose makers lost the right to them couldn't be ended: %v. "+
		"They open nothing while the right is gone, and would again once it is given back: mend %s/share-links "+
		"(the file, its folder, its owner, the disk), then run this again or restart Zonewiki first", e.err, people.StateDirName)
}

// Unwrap: why, for errors.Is and errors.As.
func (e sharesLeftError) Unwrap() error { return e.err }

// SharesLeft: err, SaveConfig's or SharesSwept's, says that the change is made and share links
// are left that it should have ended.
// Open to the doors, for the commands.
//
//zone:door
func SharesLeft(err error) bool { return errors.As(err, new(sharesLeftError)) }

// sharesWritten: the share links the settings s, which a command has just
// written, refuse with the spaces' lists as they are, ended, the settings'
// lock held: no Zonewiki may be running, or none look before the right is
// given back. By the file alone, not the command's own ZONE_SHARE_LINKS: a
// server beside it may have them on.
func (sps *Spaces) sharesWritten(s *people.Settings) error {
	if _, err := sps.SweepShares(sps.WithSpaceFiles(s)); err != nil {
		return sharesLeftError{err}
	}
	return nil
}

// SharesSwept: for a command that changed a space, whose share links ended
// with it as its list was taken up, or only a line in the log says why not:
// that error (SharesLeft), the sweep tried once more, as what is left to do
// is kept in the command's process alone.
func (sps *Spaces) SharesSwept() error { return sps.sharesWritten(sps.Settings()) }

// settingsMovedError: a command's words where the settings file changed
// since it read it (SaveConfig, ReadyForFirstUser).
func settingsMovedError() error {
	return fmt.Errorf("not changed: %s changed while this command ran. Run it again.", people.ConfigName())
}

// errSettingsMoved: the settings file changed since it was read, so a
// write onto it is not made (saveConfig).
var errSettingsMoved = errors.New("the settings file changed since it was read")

// settingsStep: a change of the settings as saveConfig makes it, with what it
// does in the spaces' lists. In memory for this one change: nothing of it is
// stored.
type settingsStep struct {
	by            string // who made it ("" for the host)
	before, after *people.Settings
	renamed       map[string]string // as saveConfig was told: old → new name
	gone          []string          // the names it ended, a renamed group's old one not among them
	twins         map[string]string // the entries of a renamed group: "@old" → "@new" (twinsOf)
	whoFor        WhoFor            // the answer of who adds the first user (keepWhoFor)
	sharesErr     error             // the share links a command's change ends are left (sharesWritten)
}

// namedInBrowser: the change makes a wiki's first users at /setup. The look
// after it (nameAtReload) may refuse it, and writes the main space's list,
// so who came in by it is logged after that look (changeSettings); a
// command's are logged with the change, as any.
func (st *settingsStep) namedInBrowser() bool { return len(st.before.Users) == 0 && st.by != "" }

// saveConfig: SaveConfig; errSettingsMoved where the file on disk isn't the
// one f was read from, and nothing is written.
//
// All of it under one hold of the settings' lock, what the change does to
// the names a space's list may name (spaceentries.go) too, against the
// settings before it (settingsBefore): a user or group it makes has every
// entry already naming it taken out first, and the file isn't written if
// that can't be done (entriesStuck), nor for a group of a name no group may
// have (GroupNameKept); a group renamed (renamed: old → new name, by its
// operation) has its new name written beside the old in every list before
// the file is (writeWithEntries). After the write the entries of a user or
// group it ends are taken out (entriesAfter), a renamed group's old name
// only once the settings are in effect (oldNamesOut), and who came into a space and left it is logged
// (logPeopleMoved), but by /setup (namedInBrowser). by is who a line of
// .zone/spaces.log names ("" for Zonewiki or the host). whoFor is the first
// user's answer, written as the main space's list right before the file.
//
// Each group the change makes gets an id in the same write, and each whose
// id can't be one a new one (people.GiveGroupIDs), once the names the change
// makes are known: an id adds none to them.
func (sps *Spaces) saveConfig(f *settingsfile.File, by string, renamed map[string]string, whoFor WhoFor) (*settingsStep, error) {
	before, s, err := sps.settingsMade(f)
	if err != nil {
		return nil, err
	}
	// One command at a time, and only onto the file it read: another's
	// change in between (a command, an editor) isn't overwritten.
	h, err := sps.LockSettings()
	if err != nil {
		return nil, err
	}
	defer h.Unlock()
	now, _, err := h.Text()
	if err != nil {
		return nil, err
	}
	if now != f.Read {
		return nil, errSettingsMoved
	}
	if err := keptNameCome(before, s); err != nil {
		return nil, fmt.Errorf("not changed: %w", err)
	}
	come, gone := namesChange(before, s)
	if err := giveIDs(f, come); err != nil {
		return nil, fmt.Errorf("not changed: %w", err)
	}
	st := &settingsStep{by: by, before: before, after: s, renamed: renamed, twins: twinsOf(renamed, come, gone), whoFor: whoFor}
	st.gone = slices.DeleteFunc(gone, func(n string) bool { return st.twins[n] != "" })
	if err := sps.writeWithEntries(h, f, st, come); err != nil {
		return nil, err
	}
	sps.entriesAfter(h, by, st.gone)
	if !st.namedInBrowser() {
		sps.logPeopleMoved(st)
	}
	if by == "" { // the browser's is in effect at once, and swept then
		st.sharesErr = sps.sharesWritten(s)
	}
	return st, nil
}

// settingsMade: the settings before the change f (settingsBefore) and those
// f makes as a write leaves it (tidySettings), refused where those have an
// error, where the ones before aren't known, and where the wiki had an admin
// or a user by them and has none now: no reload takes such a file.
func (sps *Spaces) settingsMade(f *settingsfile.File) (before, made *people.Settings, err error) {
	tidySettings(f)
	parsed, err := people.ParseConfig(f.Text())
	if err == nil {
		made, err = people.LoadSettings(parsed)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("not changed: %w", err)
	}
	before, known := sps.settingsBefore(f.Read)
	if !known {
		// Which users and groups there were isn't known, so neither which
		// names the change makes, whose entries would have to be taken out
		// first: a user it makes would be in every space an entry of an
		// earlier one of their name left. Mended first, the file says.
		return nil, nil, fmt.Errorf("not changed: %w", refusal.Refuse(msgSettingsUnknown, settingsError(f.Read)))
	}
	if err := people.KeepsAdmin(before, made); err != nil {
		return nil, nil, fmt.Errorf("not changed: %w", err)
	}
	if before.Users != nil && made.Users == nil {
		return nil, nil, errors.New("not changed: that leaves the wiki without a user.")
	}
	return before, made, nil
}

// tidySettings: what every write of the settings file f does to it first: it
// starts with a line that says what it is, an old no-login line, which nothing
// reads, goes, and so does the section of a group that has ended
// (dropEndedGroups).
func tidySettings(f *settingsfile.File) {
	if len(f.Lines) == 0 || !strings.HasPrefix(strings.TrimSpace(f.Lines[0]), "#") {
		header := []string{"# Zonewiki's settings and users (docs/spec/users.md). " +
			"Zonewiki reloads this file when it changes."}
		if len(f.Lines) > 0 && strings.TrimSpace(f.Lines[0]) != "" {
			header = append(header, "")
		}
		f.Lines = append(header, f.Lines...)
	}
	f.Unset("", "no-login") // of 0.8, ignored (WarnNoLoginIgnored): a write drops it
	dropEndedGroups(f)
}

// dropEndedGroups takes the section of each group out that says only its id
// and that nothing names any more (people.EndedGroups): without the id its last key would have taken the
// section with it (setGroupKey), and the group ends as one without a section
// does. A file with an error loses nothing here: it isn't written
// (saveConfig).
func dropEndedGroups(f *settingsfile.File) {
	parsed, err := people.ParseConfig(f.Text())
	if err != nil {
		return
	}
	s, err := people.LoadSettings(parsed)
	if err != nil {
		return
	}
	for _, g := range people.EndedGroups(parsed, s.Users, s.Includes) {
		f.RemoveGroup(g)
	}
}

// giveIDs: people.GiveGroupIDs for the groups among the names come a change
// of the settings makes ("@ops", as an entry writes a group's: namesChange).
func giveIDs(f *settingsfile.File, come []string) error {
	var made []string
	for _, n := range come {
		if g, group := strings.CutPrefix(n, "@"); group {
			made = append(made, g)
		}
	}
	return people.GiveGroupIDs(f, made)
}

// writeWithEntries: f written as the settings file, under the settings lock
// h, and before it what the spaces' lists need for it: the entries naming a
// name it makes (come) taken out, then beside each entry of a group it
// renames the same one of the new name (st.twins: "@old" → "@new"), so that
// the group's people are in its spaces by whichever name the settings have, and
// a stop at any step takes nobody out and lets nobody in. Where a list or
// the file can't be written, the twins are taken out again and nothing is
// changed.
//
// Refused as errSettingsMoved: a renaming while the settings in effect
// still have a group of the new name, which the file has lost since (the
// next look takes that up): a twin would let its people in until then. And
// where the file isn't f.Read any more once the lists are written: a host's
// edit takes no lock, and one saved until then isn't overwritten (one saved
// between that read and the write, some milliseconds, still is). The answer
// of st is written after that read, so it is never beside another's first user.
func (sps *Spaces) writeWithEntries(h *store.SettingsLock, f *settingsfile.File, st *settingsStep, come []string) error {
	made := slices.Collect(maps.Values(st.twins))
	if inEffect := sps.Settings(); inEffect != nil {
		if names := entryNames(inEffect); slices.ContainsFunc(made, func(n string) bool { return names[n] }) {
			return errSettingsMoved
		}
	}
	if err := sps.whoForStill(st); err != nil {
		return err
	}
	if file, err := sps.takeOutEntries(h, st.by, come); err != nil {
		return fmt.Errorf("not changed: %w", entriesStuck(st, come, file, err))
	}
	if file, err := sps.rewriteEntries(h, st.by, st.twins, true); err != nil {
		sps.entriesAfter(h, st.by, made)
		return fmt.Errorf("not changed: %w", entriesStuck(st, made, file, err))
	}
	now, _, err := h.Text()
	if err == nil && now != f.Read {
		err = errSettingsMoved
	}
	if err == nil {
		err = sps.keepWhoFor(h, st)
	}
	if err == nil {
		sps.SettingsWrote.Store(&store.SettingsWrote{By: st.by, From: f.Read, Text: f.Text()}) // before the write: a look may read it at once
		err = h.Write(f.Text())
	}
	if err != nil {
		sps.entriesAfter(h, st.by, made)
	}
	return err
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
func (sps *Spaces) settingsBefore(text string) (s *people.Settings, known bool) {
	if f, err := people.ParseConfig(text); err == nil {
		if s, err := people.LoadSettings(f); err == nil {
			return s, true
		}
	}
	if s := sps.Settings(); s != nil {
		return s, true
	}
	return nil, false
}

// entriesStuck: why the change of st, which makes the names come, isn't
// written, where the entries already naming them can't be taken out of file,
// or a renamed group's new name not be written in it (err):
// to the host (by "") and an admin the file and why, to mend it (never to
// remove an open deletion's record, nor the spaces' files' folder, which
// holds every list); to anyone
// else (someone signing up, a group's maker) only that it can't be done
// now, no space named, and the log tells the host.
func entriesStuck(st *settingsStep, come []string, file string, err error) error {
	if st.by == "" || st.before.IsAdmin(st.by) {
		if len(st.twins) > 0 {
			return refusal.Refuse(msgEntriesRenameStuck, strings.Join(come, ", "), file, err)
		}
		if strings.HasPrefix(file, moveIntentsFolder) {
			return refusal.Refuse(msgEntriesMoveStuck, strings.Join(come, ", "), file, err)
		}
		if file == spaceFilesPath {
			return refusal.Refuse(msgEntriesFolderStuck, strings.Join(come, ", "), file, err)
		}
		return refusal.Refuse(msgEntriesFileStuck, strings.Join(come, ", "), file, err)
	}
	oplog.Logf("%s can't be changed (%v): %s isn't made for %s until it can", file, err, strings.Join(come, ", "), st.by)
	return linkSays{refusal.RefuseAs(refusal.RefusedConflict, msgEntriesNotNow)}
}

// SettingsOf: the settings text makes; empty ones if it has an error (a
// file Zonewiki doesn't start with has no admin to keep).
// Open to the doors as a pure function of the settings file's text.
//
//zone:door
func SettingsOf(text string) *people.Settings {
	if f, err := people.ParseConfig(text); err == nil {
		if s, err := people.LoadSettings(f); err == nil {
			return s
		}
	}
	return &people.Settings{}
}

// SetUserRole writes a user's role in the settings file (editor, the
// default: no key). One edit for the command and the admin page.
//
//zone:door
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
//
//zone:door
func SetUserDisabled(f *settingsfile.File, name string, disabled bool) {
	if disabled {
		f.Set(name, "disabled", "yes")
		return
	}
	f.Unset(name, "disabled")
	f.Unset(name, "pending")
}

// SetGroups writes a user's groups in the settings file (none: no key).
// Open to the doors for the admin page and the commands, which edit the
// file's text with it.
//
//zone:door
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
// Open to the doors for the admin page and the commands, which edit the
// file's text with it.
//
//zone:door
func SetIncludes(f *settingsfile.File, name string, includes []string) {
	setGroupKey(f, name, "includes", includes)
}

// SetOwners writes a group's owners in the settings file (none: no key).
// Open to the doors for the admin page and the commands, which edit the
// file's text with it.
//
//zone:door
func SetOwners(f *settingsfile.File, name string, owners []string) {
	setGroupKey(f, name, "owners", owners)
}

// setGroupKey writes a key of a group's section (no values: the key goes,
// and with its last key the section; one left with its id alone goes at the
// write, if nothing names the group: dropEndedGroups).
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
// Open to the doors as a pure function of the settings.
//
//zone:door
func GroupLine(s *people.Settings, group string) string {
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
// Open to the doors as a pure function of the settings.
//
//zone:door
func LeftGroup(before, now *people.Settings, group string) []string {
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
// the second: it is in effect as this returns, whatever requests run. The
// log names user as who made it.
func (sps *Spaces) ChangeSettings(user string, edit func(f *settingsfile.File) error) error {
	return sps.changeSettings(user, nil, NotSaid, edit)
}

// TookEffect: an error, for whoever changed the user name, where their
// change (what, for the log), which ChangeSettings just made, isn't in
// effect: the host may have saved the file over it before it was read.
// holds: the change is in name as the settings in effect have them (nil:
// no such user). A file that couldn't be read then is ChangeSettings' own
// error: whether the change is in it isn't known.
func (sps *Spaces) TookEffect(name, what string, holds func(u *people.User) bool) error {
	return sps.SettingsTook(name, what, func(now *people.Settings) bool { return holds(now.Users[name]) })
}

// SettingsTook: TookEffect of a change that isn't of one user (groups, the
// wiki's own settings), holds asked of all the settings in effect; name
// made it.
func (sps *Spaces) SettingsTook(name, what string, holds func(now *people.Settings) bool) error {
	if holds(sps.Settings()) {
		return nil
	}
	oplog.Logf("%s's %s: another change of %s was in effect instead of its own", name, what, people.ConfigName())
	return errors.New("not changed: the settings were changed at the same time. Try again.")
}

// ChangeAsAdmin: ChangeSettings by an admin, asked once more as the change
// is made whether user still is one (stillAdmin): a request's body may come
// slowly, and who was disabled, removed or demoted meanwhile changes
// nothing (ErrNotFound). Asked of the file as read for the edit, and it is
// written only while it is still that file (saveConfig, under the settings
// lock), so no change in between is passed over.
func (sps *Spaces) ChangeAsAdmin(user access.Asker, edit func(f *settingsfile.File) error) error {
	return sps.ChangeSettings(user.Name, sps.asAdmin(user, edit))
}

// asAdmin: edit, made only while user is an admin still (ChangeAsAdmin).
func (sps *Spaces) asAdmin(user access.Asker, edit func(f *settingsfile.File) error) func(f *settingsfile.File) error {
	return func(f *settingsfile.File) error {
		if err := sps.stillAdmin(user, f.Read); err != nil {
			return err
		}
		return edit(f)
	}
}

// WhileAdmin does what an admin does beside the settings file (an invite or
// a reset link made or revoked), user asked as ChangeAsAdmin asks and the
// settings lock held until it is done, so they are an admin all the while.
// do takes no settings lock itself.
func (sps *Spaces) WhileAdmin(user access.Asker, do func() error) error {
	h, err := sps.LockSettings()
	if err != nil {
		return err
	}
	defer h.Unlock()
	text, _, err := h.Text()
	if err != nil {
		return err
	}
	if err := sps.stillAdmin(user, text); err != nil {
		return err
	}
	return do()
}

// ForAdmin has read put together what an admin alone is shown, of one set of
// settings in which user is one (UnderOneSet); false, and whatever read made
// not to be shown, where they are none. read starts from nothing each time
// it is run and only reads.
func (sps *Spaces) ForAdmin(user access.Asker, read func()) (admin bool) {
	sps.UnderOneSet(user, func(*people.Settings) {
		if admin = sps.AdminWrites(user); admin {
			read()
		}
	})
	return admin
}

// stillAdmin: ErrNotFound unless user is an admin by every set there is:
// those AdminWrites asks, and those of the settings file's text, which may
// hold a change not yet in effect (one with an error counts for nothing, as
// everywhere: settingsBefore).
func (sps *Spaces) stillAdmin(user access.Asker, text string) error {
	if s, known := sps.settingsBefore(text); !known || !s.IsAdmin(user.Name) || !sps.AdminWrites(user) {
		return refusal.ErrNotFound
	}
	return nil
}

// changeSettings: ChangeSettings, renamed saying which groups the change
// renames (old → new name), so the spaces' lists carry them, and whoFor the
// first user's answer (saveConfig).
func (sps *Spaces) changeSettings(user string, renamed map[string]string, whoFor WhoFor, edit func(f *settingsfile.File) error) error {
	f, err := people.ReadConfigFile(sps.ConfigPath())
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
	st, err := sps.saveConfig(f, user, renamed, whoFor)
	if errors.Is(err, errSettingsMoved) {
		return fmt.Errorf("not changed: %w (%s, while this was saved). Try again.", errSettingsMoved, people.ConfigName())
	}
	// Taken up as this returns, by whoever's look, or not written, taken back,
	// written over or left to a later look, which names no one: nothing later
	// is named after this change. Not where the file moved: the record is
	// another's then, maybe of the same change sent twice.
	defer func() {
		if w := sps.SettingsWrote.Load(); w != nil && w.From == f.Read && w.Text == f.Text() {
			sps.SettingsWrote.CompareAndSwap(w, nil)
		}
	}()
	if err != nil {
		return err
	}
	if err := sps.takeSettingsNow(); err != nil {
		if len(st.before.Users) == 0 {
			return sps.namingRefused(f, existed, err)
		}
		// Any other isn't taken back, as the spaces' lists have followed it. A
		// later look takes it once the file can be read (TakeSettings); a
		// renamed group's old name stays beside the new one, as after a stop.
		return takeBackFailed{fmt.Errorf("%s couldn't be taken up (%v); it may hold the change: look at it", people.ConfigName(), err)}
	}
	if st.namedInBrowser() {
		sps.logPeopleMoved(st)
	}
	sps.oldNamesOut(st)
	sps.makeHomesOfNew(f.Read)
	return nil
}

// namingRefused: what the change f that brings a wiki its first users is
// answered where the look after it refused it (why: the naming can't be
// done): it is taken back, and its form says why. It ends and renames no
// name, so no list has lost an entry that the file from before names.
// Nothing is taken back where another request's look has named the wiki by
// it since (a file that could be read again): the file would name no user
// then. ReloadMu keeps such a look out meanwhile.
func (sps *Spaces) namingRefused(f *settingsfile.File, existed bool, why error) error {
	sps.ReloadMu.Lock()
	defer sps.ReloadMu.Unlock()
	if len(sps.Settings().Users) > 0 {
		return takeBackFailed{fmt.Errorf("refused at first (%v), then taken: the wiki has users now", why)}
	}
	if back := sps.settingsChangeTakenBack(f, existed); back != nil {
		return fmt.Errorf("refused (%v), %w", why, takeBackFailed{back}) // not SettingsRefused: the form isn't to say "not changed"
	}
	return &SettingsRefused{why}
}

// makeHomesOfNew: the homes' repositories of the users the settings have
// now and the settings file's text from before a change hadn't (MakeStore
// each): another request's look may have taken the change and be making
// them still. One that can't be made is said in the log, the user added.
func (sps *Spaces) makeHomesOfNew(before string) {
	was, known := sps.settingsBefore(before)
	if !known {
		return
	}
	for user := range sps.Settings().Users {
		if was.Users[user] == nil {
			sps.MakeStore(storage.StoreKey(place.UserFolder(user)))
		}
	}
}

// settingsChangeTakenBack: a naming changeSettings wrote (f.Text()) and
// the reload refused, taken back: the file as it was before (f.Read, or
// none where there was none, existed false). An error where the file
// isn't that after (changed since, by a host or by a naming whose own
// take-back failed, or a write that failed): the change may be in it, so
// it isn't "not changed". Under the file's lock (store's LockSettings,
// taken here: saveConfig has let it go), so a host's command can't land
// between the compare and the write.
func (sps *Spaces) settingsChangeTakenBack(f *settingsfile.File, existed bool) error {
	h, err := sps.LockSettings()
	if err == nil {
		defer h.Unlock()
		var now string
		var there bool
		now, there, err = h.Text()
		switch {
		case err == nil && there && now == f.Text():
			if existed {
				err = h.Write(f.Read)
			} else {
				err = h.Remove()
			}
			if err == nil {
				return nil
			}
		case err == nil && (existed && there && now == f.Read || !existed && !there):
			return nil
		}
	}
	return fmt.Errorf("and %s couldn't be taken back as it was before the change (%v; it may hold the change): look at it",
		people.ConfigName(), cmp.Or(err, errSettingsMoved))
}

// ReloadSettings: if the settings file changed (looked at no more often than
// ReloadEvery), its settings are put in effect (PutInEffect).
// A file with an error, or one that is gone, keeps the settings from before,
// and the log says why (SettingsFailed).
func (sps *Spaces) ReloadSettings() { _ = sps.reloadSettings() }

// reloadSettings: ReloadSettings, one look at a time from the file's read
// to the settings put in effect (ReloadMu), so two never cross; the
// spaces' files are looked at with it, and where only they changed they
// are taken up with the settings as they are (TakeSpaces). Returns
// why the file's settings were refused, nil when they were taken or
// nothing changed. Only settings TakeSettings checked are put in effect,
// the first users after the wiki is named (nameAtReload). What else a
// change does (PutInEffect's rest) runs with ReloadMu let go.
func (sps *Spaces) reloadSettings() error {
	look := func() (func(), error) {
		sps.ReloadMu.Lock()
		defer sps.ReloadMu.Unlock()
		return sps.lookAtSettings()
	}
	rest, err := look()
	rest()
	return err
}

// takeSettingsNow: reloadSettings at once, for a change written to the
// settings file: the reset of the last look and the look come under one
// hold of ReloadMu, so no other request's look falls between them. One
// before them may have taken the change, or refused it: then the file is
// as it was looked at last, and why that look refused it is returned
// (SettingsError). So it is where a third look read an error written over a
// change in effect already: the file isn't written over then, and the
// refusal says that it may hold the change (settingsChangeTakenBack,
// changeSettings).
func (sps *Spaces) takeSettingsNow() error {
	look := func() (func(), error) {
		sps.ReloadMu.Lock()
		defer sps.ReloadMu.Unlock()
		sps.LastLook = time.Time{}
		rest, err := sps.lookAtSettings()
		if why := sps.SettingsError(); err == nil && why != "" {
			err = errors.New(why)
		}
		return rest, err
	}
	rest, err := look()
	rest()
	return err
}

// lookAtSettings: reloadSettings' look, with ReloadMu held; rest, never
// nil, is PutInEffect's.
func (sps *Spaces) lookAtSettings() (rest func(), err error) {
	due := time.Since(sps.LastLook) >= people.ReloadEvery
	s, err := sps.TakeSettings()
	if s == nil {
		rest = func() {}
		if due {
			rest = sps.TakeSpaces() // the settings as they are, a file with an error too: the spaces' files alone
		}
		return rest, err
	}
	if err := sps.nameAtReload(sps.Settings(), s); err != nil {
		sps.SettingsFailed(err)
		return func() {}, err
	}
	return sps.PutInEffect(sps.WithSpaceFiles(s)), nil
}

// takeBackFailed: a change the look after it didn't take, and which may be in
// the file: it couldn't be taken back (settingsChangeTakenBack's error), or
// wasn't (changeSettings).
type takeBackFailed struct{ err error }

// Error: the error as before it was marked.
func (e takeBackFailed) Error() string { return e.err.Error() }

// Unwrap: the error marked, for errors.Is and errors.As.
func (e takeBackFailed) Unwrap() error { return e.err }

// SettingsRefused: a change of the settings file that was written and
// then not taken (reloadSettings refused it), so it was taken back; a
// form that made it shows Error to who made it.
// Open to the doors, which tell it apart.
//
//zone:door
type SettingsRefused struct{ err error }

func (e *SettingsRefused) Error() string { return "not changed: " + e.err.Error() }
