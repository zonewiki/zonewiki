// A space's member list (docs/spec/users.md, A space's member list): what
// one may hold (CheckSpaceEntries, namedInFile, keepsOwner), how it is
// typed and written, and its changes, by who manages the space
// (SpaceMembersOp), by who leaves it (LeaveSpaceOp) and by the host
// (SpaceMembersOnHost), each onto the list the space's file has, under the
// file's lock (editSpaceMembers). What a change is asked with is
// spacemembersask.go's, what becomes of a name in every list
// spaceentries.go's. What holds for every space operation is said in
// spaceops.go.

package spaces

import (
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
)

// CheckSpaceEntries: why the entries can't be a space's member list, nil
// when they can: an entry that doesn't read back as itself (ParseSpaceEntry:
// a role it doesn't know, a name no entry can have), one named twice, or
// one that names no user and no group of the wiki in the settings s (everyone and admins name no one and
// are always there). Whether it keeps an owner is keepsOwner's.
func CheckSpaceEntries(s *people.Settings, entries []people.SpaceEntry) error {
	if _, err := access.MemberWords(entries); err != nil {
		return err
	}
	named := entryNames(s)
	for _, e := range entries {
		if e.Who != place.EveryoneEntry && e.Who != place.AdminsEntry && !named[e.Who] {
			return refusal.RefuseAs(refusal.RefusedInvalid, msgSpaceNoOne, e.Who)
		}
	}
	return nil
}

// namedInFile: CheckSpaceEntries of the entries a change by by brings into
// a space's list, against the settings file as it is now. The settings in
// effect may be older for a moment and still know a group or user the file
// has renamed or ended, whose entry would name no one once they follow, or
// whoever is given the name later. Asked under the settings lock, held
// shared by every writer of a space's file (LockSpaceFile): no Zonewiki
// changes the file, nor what the lists name for it (saveConfig), before the
// list is written. It takes no lock. Where the file doesn't say who is there
// (settingsInFile's error) it refuses, the settings in effect never taken
// in its place (settingsBefore): the host and an admin are told why, anyone
// else only that it can't be done now, as the error may name users and
// their addresses. The host's entries (by "") that name no user or group
// (everyone, admins, or none: names only taken out) ask nothing of the file.
func (sps *Spaces) namedInFile(by string, entries []people.SpaceEntry) error {
	if by == "" && !slices.ContainsFunc(entries, func(e people.SpaceEntry) bool { return e.Who != place.EveryoneEntry && e.Who != place.AdminsEntry }) {
		return nil
	}
	s, err := sps.settingsInFile()
	if err == nil {
		return CheckSpaceEntries(s, entries)
	}
	if by == "" || sps.Settings().IsAdmin(by) {
		return refusal.RefuseAs(refusal.RefusedConflict, msgSettingsUnknown, err)
	}
	oplog.Logf("a space's member list isn't written for %s, as who the settings file names can't be told: %v", by, err)
	return refusal.RefuseAs(refusal.RefusedConflict, msgNamesNotNow)
}

// ParseSpaceEntries: the entries text writes, commas or spaces between
// them ("@family, bob:owns"; writes where no role is said), checked
// (CheckSpaceEntries) against the settings s.
// Open to the doors as a pure function of the settings and what was typed.
//
//zone:door
func ParseSpaceEntries(s *people.Settings, text string) ([]people.SpaceEntry, error) {
	var entries []people.SpaceEntry
	for _, w := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' }) {
		e, ok := people.ParseSpaceEntry(w)
		if !ok {
			return nil, refusal.Refuse(msgSpaceNoEntries, w)
		}
		entries = append(entries, e)
	}
	return entries, CheckSpaceEntries(s, entries)
}

// SpaceEntriesText: the entries as a form's field and a confirmation write
// them ("@family:writes, bob:owns").
// Open to the doors as a pure function, for the forms and the commands.
//
//zone:door
func SpaceEntriesText(entries []people.SpaceEntry) string {
	words := make([]string, len(entries))
	for i, e := range entries {
		words[i] = e.String()
	}
	return strings.Join(words, ", ")
}

// SpaceListShown: sp's list as a form of it was opened on, which its save
// sends back (SpaceMembersOp's was): its entries, and after them those that
// can't be read, quoted, which Spaces shows beside it and a save takes out.
// Open to the doors as a pure function, for the forms.
//
//zone:door
func SpaceListShown(sp people.Space) string {
	shown := SpaceEntriesText(sp.Entries)
	for _, e := range sp.Unread {
		shown += " " + strconv.QuoteToASCII(e)
	}
	return shown
}

// keepsOwner: one of the entries owns.
func keepsOwner(entries []people.SpaceEntry) bool {
	return slices.ContainsFunc(entries, func(e people.SpaceEntry) bool { return e.Role == people.SpaceOwns })
}

// withOwner: the entries with name's own entry owning: raised where it is
// there, added at the end where it isn't.
func withOwner(entries []people.SpaceEntry, name string) []people.SpaceEntry {
	out := slices.Clone(entries)
	for i, e := range out {
		if e.Who == name {
			out[i].Role = people.SpaceOwns
			return out
		}
	}
	return append(out, people.SpaceEntry{Who: name, Role: people.SpaceOwns})
}

// SpaceMembersOp sets the member list of the space name to entries, for
// user, who manages it, by a form opened when the list was was
// (SpaceListShown). Where the space's file has another list by now, an
// entry that can't be read among them, it is
// refused and nothing is asked: a group renamed since has its new name
// there, and the form's old one may be another group's. A space keeps an owner: a list without an entry
// that owns is refused. A change that takes the space from anyone, or
// shows it to anyone new, is asked first (AskError) unless confirmed is the
// Digest of the question it returns (membersAsked), asked from the list it
// has now: a yes to one list is none to another, nor to the same list once another owner
// has changed it meanwhile, nor once the people it named have changed.
// The question is asked, and its yes checked, on the list in the space's
// file under its lock, the lock the write is made under: another owner's
// change written meanwhile, taken up yet or not, is never undone unasked.
// It holds at the people's next request. That user manages the space is
// asked again under that lock (as for its title, listed and archived), of
// that list too (spaceToEdit): they may have been lowered while this
// waited for it. The names are checked there once more, against the
// settings file (namedInFile), before anything is asked.
func (sps *Spaces) SpaceMembersOp(user access.Asker, name, was string, entries []people.SpaceEntry, confirmed string) error {
	if _, _, err := sps.spaceToManage(user, name); err != nil {
		return err
	}
	if err := CheckSpaceEntries(sps.Settings(), entries); err != nil {
		return err
	}
	if !keepsOwner(entries) {
		return refusal.Refuse(msgSpaceKeepsOwner)
	}
	return sps.editSpaceMembers(user.Name, name, func(now people.Space, mends string) ([]people.SpaceEntry, error) {
		if err := sps.spaceToEdit(user, now); err != nil {
			return nil, err
		}
		if SpaceListShown(now) != was {
			return nil, refusal.RefuseAs(refusal.RefusedConflict, msgSpaceListChanged, now.Title)
		}
		if err := sps.namedInFile(user.Name, entries); err != nil {
			return nil, err
		}
		if asked := sps.membersAsked(now, mends, entries); asked != nil && confirmed != asked.Digest() {
			return nil, asked
		}
		return entries, nil
	})
}

// editSpaceMembers changes the member list of the space name as change
// says, onto the list its file has under the file's lock (so a change made
// meanwhile isn't lost), by by: change returns the new list, or why not,
// and then nothing is written; it is handed the list it is of, and why the
// file can't be read where the change mends it (mends, else ""). An ended space's list stays as it stood
// (ended or gone meanwhile: refused as no space to change, thereAndOpen).
// An emptied file is mended by a list that takes someone in, and by no
// other, unless it may be a deleted space's (mendedByList).
func (sps *Spaces) editSpaceMembers(by, name string, change func(was people.Space, mends string) ([]people.SpaceEntry, error)) error {
	return sps.ChangeSpaceFile(by, name, func(f *settingsfile.File, was people.Space, line *people.SpaceLogLine) error {
		listed := sps.mendedByList(was)
		if err := sps.thereAndOpen(listed); err != nil {
			return err
		}
		entries, err := change(listed, was.Broken)
		if err == nil && len(entries) == 0 {
			err = sps.thereAndOpen(was)
		}
		if err != nil {
			return err
		}
		if !keepsOwner(entries) && keepsOwner(was.Entries) {
			return refusal.Refuse(msgSpaceKeepsOwner)
		}
		words, err := access.MemberWords(entries)
		if err != nil {
			return err
		}
		f.Set("", "members", strings.Join(words, ", "))
		line.Diff(was, entries)
		return nil
	})
}

// mendedByList: the space was, as its file is read under its lock, for a
// change of its list: an emptied file no longer Broken, as the list mends
// it. Left Broken, for thereAndOpen to refuse, where the file may have been a
// deleted space's (MayBeErased): the space has no folder (SpaceFolderThere:
// one without a page yet is one), or it can't be told.
func (sps *Spaces) mendedByList(was people.Space) people.Space {
	if was.MayBeErased {
		there, err := sps.SpaceFolderThere(was.Name)
		if err != nil {
			oplog.Logf("the list of the space %s isn't changed, as its file is empty and its folder can't be told: %v", was.Name, err)
			was.Broken = msgSpaceEmptiedFolderUnread.With(place.SpaceFolder(was.Name)).String()
			return was
		}
		if !there {
			return was
		}
	}
	was.Broken, was.MayBeErased = "", false
	return was
}

// LeaveSpaceOp takes user's own entry out of the space name's list, for
// themselves: whoever the list names by their name, unless theirs is the
// last entry that owns (in a list that has none any more, anyone's goes).
// Who is in it only through a group, everyone or admins leaves by leaving
// that. To anyone not in it there is no such space.
func (sps *Spaces) LeaveSpaceOp(user access.Asker, name string) error {
	p, ok := managedPlace(name)
	_, there := sps.spaceOf(name)
	if !ok || !there || !sps.Sees(p, user) || sps.Settings().Users[user.Name] == nil {
		return refusal.ErrNotFound
	}
	if err := sps.CapRefused(user, p); err != nil {
		return err
	}
	return sps.editSpaceMembers(user.Name, name, func(was people.Space, _ string) ([]people.SpaceEntry, error) {
		i := slices.IndexFunc(was.Entries, func(e people.SpaceEntry) bool { return e.Who == user.Name })
		if i < 0 {
			return nil, refusal.Refuse(msgSpaceLeaveNotNamed, was.Title)
		}
		rest := slices.Delete(slices.Clone(was.Entries), i, i+1)
		if was.Entries[i].Role == people.SpaceOwns && !keepsOwner(rest) {
			return nil, refusal.Refuse(msgSpaceLeaveLast, was.Title)
		}
		return rest, nil
	})
}

// SpaceMembersOnHost changes the member list of the space name (main: the
// main space) for zonewiki space members, by the host, onto the list its
// file has: each entry of add added or given its role, each name of
// remove taken out. The rules are the page's: entries that name someone,
// writes or owns, and a list that had an owner keeps one.
func (sps *Spaces) SpaceMembersOnHost(name string, add []people.SpaceEntry, remove []string) error {
	if sp, ok := sps.spaceOf(name); !ok || sp.Ended {
		return refusal.ErrNotFound
	}
	if err := CheckSpaceEntries(sps.Settings(), add); err != nil {
		return err
	}
	return sps.editSpaceMembers("", name, func(was people.Space, _ string) ([]people.SpaceEntry, error) {
		if err := sps.namedInFile("", add); err != nil { // add alone: an entry left over naming no one is in no one's way
			return nil, err
		}
		out := slices.DeleteFunc(slices.Clone(was.Entries), func(e people.SpaceEntry) bool {
			return slices.Contains(remove, e.Who) || slices.ContainsFunc(add, func(a people.SpaceEntry) bool { return a.Who == e.Who })
		})
		return append(out, add...), nil
	})
}
