// The group operations (docs/spec/users.md, Groups), which the Groups page
// (groupsweb.go) asks: a group made, its people and owners set, left,
// renamed, ended, what it includes and which groups a user is in, and an
// owner dropped with a removed user. Who may do each, and which names are
// taken, is asked of groups.go first; each change is written to the settings
// file and looked at again there (changeGroups).

package spaces

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/tasksyntax"
)

// GroupShown: a group as the Groups page shows it to who manages it, and as
// its forms send it back to say what they were opened for: its id ("": it
// has none) and, as its fields have them, who is in it by name, its owners
// and the groups it includes, those with their ids too (IncludesIDs,
// GroupsWithIDs). A name can be another group's by the time a form is sent;
// an id can't (A form open while its group changes in docs/spec/users.md).
// Open to the doors as a type they show.
//
//zone:door
type GroupShown struct{ ID, People, Owners, Includes, IncludesIDs string }

// ShownGroup: group as the settings s have it.
// Open to the doors as a pure function of the settings.
//
//zone:door
func ShownGroup(s *people.Settings, group string) GroupShown {
	return GroupShown{s.GroupIDs[group], namesShown(s.DirectMembers(group)), namesShown(s.Owners[group]), namesShown(s.Includes[group]),
		GroupsWithIDs(s, s.Includes[group])}
}

// namesShown: names as a field shows them.
func namesShown(names []string) string { return strings.Join(names, ", ") }

// GroupsWithIDs: the groups named, each with its id in the settings s ("-":
// it has none), as a form whose field names groups says what it showed: two
// that swapped their names give the same names, but not this. No list of
// names alone, as a page from before an update has it, is one of these.
// Open to the doors as a pure function of the settings.
//
//zone:door
func GroupsWithIDs(s *people.Settings, groups []string) string {
	said := make([]string, len(groups))
	for i, g := range groups {
		said[i] = g + " " + cmp.Or(s.GroupIDs[g], "-")
	}
	return namesShown(said)
}

// stillShown: why a form of group, opened when its id was id, changes
// nothing, nil where it may: now, the settings in the file being changed,
// have the group, it is that one (or has no id still), and alike: what else
// the form showed is so too. Asked after who manages the group, to whom
// alone it says anything.
func stillShown(now *people.Settings, group, id string, alike bool) error {
	if !slices.Contains(access.KnownGroups(now), group) || now.GroupIDs[group] != id || !alike {
		return refusal.RefuseAs(refusal.RefusedConflict, msgGroupChanged, group)
	}
	return nil
}

// setMembers writes who is in group by name, in the file f whose settings
// are s: each user's groups gain or lose that one name, and nothing else of
// theirs changes.
func setMembers(f *settingsfile.File, s *people.Settings, group string, members []string) {
	for _, name := range tasksyntax.SortedKeys(s.Users) {
		groups := s.Users[name].Groups
		has, wanted := slices.Contains(groups, group), slices.Contains(members, name)
		if has == wanted {
			continue
		}
		groups = slices.DeleteFunc(slices.Clone(groups), func(g string) bool { return g == group })
		if wanted {
			groups = append(groups, group)
			slices.Sort(groups)
		}
		SetGroups(f, name, groups)
	}
}

// changeGroupsAsAdmin: ChangeAsAdmin of who is in which group, or of what
// a group includes, said done only where it is in effect (changeGroups).
// Not of a file with an error, which seems to have no group and no user
// (SettingsOf): the edit could write over the very line.
func (sps *Spaces) changeGroupsAsAdmin(user access.Asker, edit func(f *settingsfile.File) error) error {
	return sps.changeGroups(user.Name, nil, sps.asAdmin(user, func(f *settingsfile.File) error {
		if err := settingsError(f.Read); err != nil {
			return fmt.Errorf("not changed: %w", err)
		}
		return edit(f)
	}))
}

// changeGroups: changeSettings by an edit of the groups, and then the look
// whether what it set is in effect (SettingsTook; a renaming renamesHold,
// any other groupsHold): every change of a group made in the browser comes
// through here.
func (sps *Spaces) changeGroups(user string, renamed map[string]string, edit func(f *settingsfile.File) error) error {
	var was *people.Settings
	var written *settingsfile.File
	err := sps.changeSettings(user, renamed, func(f *settingsfile.File) error {
		was, _ = sps.settingsBefore(f.Text())
		if err := edit(f); err != nil {
			return err
		}
		written = f
		return nil
	})
	if err != nil {
		return err
	}
	made := SettingsOf(written.Text()) // with the ids saveConfig gave
	return sps.SettingsTook(user, "change of a group", func(now *people.Settings) bool {
		if len(renamed) > 0 {
			return renamesHold(renamed, made, now)
		}
		return groupsHold(was, made, now)
	})
}

// renamesHold: each group renamed (old → new name) in the settings made has
// its new name in the settings now, told by its id: who is in it may have
// changed since, and a group of that name with another id, or none, is
// another.
func renamesHold(renamed map[string]string, made, now *people.Settings) bool {
	for _, name := range renamed {
		if id := made.GroupIDs[name]; id == "" || now.GroupIDs[name] != id {
			return false
		}
	}
	return true
}

// groupsHold: what a change of the groups but a renaming set, from was to made, is so in
// the settings now: who came into a group and who left, and the same of
// its owners and of the groups it includes. Nothing else is compared, as
// another's change may have come since; nor who is no user any more, who is
// in nothing.
func groupsHold(was, made, now *people.Settings) bool {
	for name, u := range now.Users {
		if a, b := was.Users[name], made.Users[name]; a != nil && b != nil && !changeHolds(a.Groups, b.Groups, u.Groups) {
			return false
		}
	}
	for _, g := range slices.Concat(access.KnownGroups(was), access.KnownGroups(made)) {
		owners := slices.DeleteFunc(slices.Clone(made.Owners[g]), func(o string) bool { return now.Users[o] == nil })
		if !changeHolds(was.Owners[g], owners, now.Owners[g]) || !changeHolds(was.Includes[g], made.Includes[g], now.Includes[g]) {
			return false
		}
	}
	return true
}

// changeHolds: each name made has and was hasn't is in now, and none that
// was has and made hasn't.
func changeHolds(was, made, now []string) bool {
	for _, n := range made {
		if !slices.Contains(was, n) && !slices.Contains(now, n) {
			return false
		}
	}
	return !slices.ContainsFunc(was, func(n string) bool { return !slices.Contains(made, n) && slices.Contains(now, n) })
}

// mayMakeGroup, managesGroup, mayLeave: the access layer's MayMakeGroup,
// ManagesGroup and MayLeave as a write asks them, under the settings its
// request was let in under and those in effect (UnderBoth). Each write of a group asks again of the file it changes, as
// read for it.
func (sps *Spaces) mayMakeGroup(user access.Asker) bool {
	return sps.UnderBoth(user, func(u access.Asker) bool { return sps.MayMakeGroup(sps.SettingsUnder(u), u) })
}

func (sps *Spaces) managesGroup(user access.Asker, group string) bool {
	return sps.UnderBoth(user, func(u access.Asker) bool { return sps.ManagesGroup(sps.SettingsUnder(u), u.Name, group) })
}

func (sps *Spaces) mayLeave(user access.Asker, group string) bool {
	return sps.UnderBoth(user, func(u access.Asker) bool { return sps.MayLeave(sps.SettingsUnder(u), u, group) })
}

// MakeGroupOp makes the group name for user, who is in it and its owner,
// with the people named (users of the wiki): their names, and nothing else,
// no folder and no page. Refused for who may not write, and for a name that
// is taken (GroupNameTaken) or no group's (OneGroupName). An entry of a
// space's list that already names it is taken out before the settings are
// written (saveConfig): the group is in no space until a list names it.
func (sps *Spaces) MakeGroupOp(user access.Asker, nameText, people string) (string, error) {
	s := sps.Settings()
	if !sps.mayMakeGroup(user) {
		return "", refusal.RefuseSaid(refusal.RefusedReadOnly, sps.WriteRefused(user, place.Place{}))
	}
	name, err := access.OneGroupName(nameText)
	if err != nil {
		return "", err
	}
	members, err := access.UsersNamed(s, people)
	if err != nil {
		return "", err
	}
	if !slices.Contains(members, user.Name) {
		members = append(members, user.Name)
	}
	return name, sps.changeGroups(user.Name, nil, func(f *settingsfile.File) error {
		// Judged on the file as it is read for the change, not as it was a
		// moment ago: two who make the same group don't both get it.
		now := SettingsOf(f.Text())
		if !sps.MayMakeGroup(now, user) {
			user.Under = now // the words, too, are the file's
			return refusal.RefuseSaid(refusal.RefusedReadOnly, sps.WriteRefused(user, place.Place{}))
		}
		if access.GroupNameTaken(now, name) {
			return refusal.RefuseSaid(refusal.RefusedExists, access.GroupTakenMsg(name))
		}
		for _, m := range members {
			if now.Users[m] == nil {
				return refusal.Refuse(access.MsgGroupNotUser, m)
			}
		}
		setMembers(f, now, name, members)
		SetOwners(f, name, []string{user.Name})
		return nil
	})
}

// GroupPeopleOp sets who is in group by name, and its owners, for one who
// manages it (an owner, an admin); to anyone else there is no such group.
// Who is in it by way of a group it includes is not this field's. A group
// keeps an owner unless an admin takes the last out (it is an admin's
// then, as a group made on the host). was: the group as the form showed it;
// where it is another by now, or its people or owners are, nothing is done.
// Returns who is no longer in it.
func (sps *Spaces) GroupPeopleOp(user access.Asker, group string, was GroupShown, people, owners string) (left []string, err error) {
	before := sps.Settings()
	if !place.GroupNameRE.MatchString(group) || !slices.Contains(access.KnownGroups(before), group) || !sps.managesGroup(user, group) {
		return nil, refusal.ErrNotFound
	}
	members, err := access.UsersNamed(before, people)
	if err != nil {
		return nil, err
	}
	own, err := access.UsersNamed(before, owners)
	if err != nil {
		return nil, err
	}
	if len(own) == 0 && !sps.AdminWrites(user) {
		return nil, refusal.Refuse(msgGroupKeepsOwner)
	}
	err = sps.changeGroups(user.Name, nil, func(f *settingsfile.File) error {
		now := SettingsOf(f.Text())
		if !sps.ManagesGroup(now, user.Name, group) {
			return refusal.ErrNotFound
		}
		is := ShownGroup(now, group)
		if err := stillShown(now, group, was.ID, is.People == was.People && is.Owners == was.Owners); err != nil {
			return err
		}
		if len(own) == 0 && !now.IsAdmin(user.Name) {
			return refusal.Refuse(msgGroupKeepsOwner)
		}
		setMembers(f, now, group, members)
		SetOwners(f, group, own)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return LeftGroup(before, sps.Settings(), group), nil
}

// LeaveGroupOp takes user out of group, for themselves: the group's name
// goes from their groups, and with it what is the group's from their sight
// (to fewer, and only for the one who asks). Its owners put them back.
func (sps *Spaces) LeaveGroupOp(user access.Asker, group string) error {
	if !place.GroupNameRE.MatchString(group) || !sps.mayLeave(user, group) {
		return refusal.ErrNotFound
	}
	return sps.changeGroups(user.Name, nil, func(f *settingsfile.File) error {
		now := SettingsOf(f.Text())
		if !sps.MayLeave(now, user, group) {
			return refusal.ErrNotFound
		}
		SetGroups(f, user.Name, slices.DeleteFunc(slices.Clone(now.Users[user.Name].Groups), func(g string) bool { return g == group }))
		return nil
	})
}

// RenameGroupInFile gives the group old the name name wherever the settings
// file f (whose settings are s) names it: on the users, in the groups that
// include it, and its own section (with what it says, a was written before
// a group had no folder too). name is no group's (GroupNameTaken): a section
// by it is what is left of one that ended (people.EndedGroups), and goes.
func RenameGroupInFile(f *settingsfile.File, s *people.Settings, old, name string) {
	swap := func(groups []string) []string {
		out := slices.Clone(groups)
		for i, g := range out {
			if g == old {
				out[i] = name
			}
		}
		slices.Sort(out)
		return out
	}
	for _, u := range tasksyntax.SortedKeys(s.Users) {
		if groups := s.Users[u].Groups; slices.Contains(groups, old) {
			SetGroups(f, u, swap(groups))
		}
	}
	for _, g := range tasksyntax.SortedKeys(s.Includes) {
		if in := s.Includes[g]; slices.Contains(in, old) {
			SetIncludes(f, g, swap(in))
		}
	}
	f.RemoveGroup(name)
	f.RenameGroup(old, name)
}

// RenameGroupOp gives the group old the name nameText, for one who manages
// it: the settings name it anew (the users, the groups that include it, its
// section), and every space's list that names @old names the new name, with
// the role it had, in the same change (saveConfig): nothing moves, as a
// group has no folder. In this order: the entries already naming the new
// name are taken out first, then the new name is written beside the old in
// every list, then the settings are written, then the old name is taken out
// of the lists. A stop between any two leaves a name in some lists that is
// no group's and counts for no one: its people keep those spaces by the
// other, and nobody else is let in, as a group made later by the name left
// has such entries taken out first. A connection's limit names spaces, not
// groups, so it stays as it is. id: the group's as the form had it; another
// group that is called old by now stays as it is.
func (sps *Spaces) RenameGroupOp(user access.Asker, old, id, nameText string) (string, error) {
	s := sps.Settings()
	if !place.GroupNameRE.MatchString(old) || !slices.Contains(access.KnownGroups(s), old) || !sps.managesGroup(user, old) {
		return "", refusal.ErrNotFound
	}
	name, err := access.OneGroupName(nameText)
	if err != nil {
		return "", err
	}
	if name == old {
		return "", refusal.RefuseAs(refusal.RefusedUnchanged, msgGroupAlreadyCalled, old)
	}
	return name, sps.changeGroups(user.Name, map[string]string{old: name}, func(f *settingsfile.File) error {
		now := SettingsOf(f.Text())
		if !sps.ManagesGroup(now, user.Name, old) {
			return refusal.ErrNotFound
		}
		if err := stillShown(now, old, id, true); err != nil {
			return err
		}
		if access.GroupNameTaken(now, name) {
			return refusal.RefuseSaid(refusal.RefusedExists, access.GroupTakenMsg(name))
		}
		RenameGroupInFile(f, now, old, name)
		return nil
	})
}

// GroupIncludesOp sets which groups the group nameText names is made of,
// those includes names, for an admin. was: that group as Manage… showed it;
// where it has gone, is another by now or includes others, nothing is done.
// Without was (nil) it makes the group, and changes none there is. Returns
// the group's name, and who is no longer in it.
func (sps *Spaces) GroupIncludesOp(user access.Asker, nameText, includes string, was *GroupShown) (group string, left []string, err error) {
	if group, err = access.OneGroupName(nameText); err != nil {
		return "", nil, err
	}
	before := sps.Settings()
	err = sps.changeGroupsAsAdmin(user, func(f *settingsfile.File) error {
		now := SettingsOf(f.Text())
		if was == nil && access.GroupNameTaken(now, group) {
			return refusal.RefuseAs(refusal.RefusedExists, msgGroupExists, group)
		}
		if was != nil {
			if err := stillShown(now, group, was.ID, ShownGroup(now, group).IncludesIDs == was.IncludesIDs); err != nil {
				return err
			}
		}
		in, err := access.GroupsNamed(includes, access.KnownGroups(now))
		if err != nil {
			return err
		}
		SetIncludes(f, group, in)
		return nil
	})
	if err != nil {
		return "", nil, err
	}
	return group, LeftGroup(before, sps.Settings(), group), nil
}

// UserGroupsOp sets the groups the user name is in by name, those groups
// names, for an admin. was: their groups as the form showed them
// (GroupsWithIDs); where they are others by now, if only by their ids,
// nothing is done. No such user: refusal.ErrNotFound.
func (sps *Spaces) UserGroupsOp(user access.Asker, name, was, groups string) error {
	return sps.changeGroupsAsAdmin(user, func(f *settingsfile.File) error {
		now := SettingsOf(f.Text())
		u := now.Users[name]
		if u == nil {
			return refusal.ErrNotFound
		}
		if GroupsWithIDs(now, u.Groups) != was {
			return refusal.RefuseAs(refusal.RefusedConflict, msgUserGroupsChanged, name)
		}
		in, err := access.GroupsNamed(groups, access.KnownGroups(now))
		if err != nil {
			return err
		}
		SetGroups(f, name, in)
		return nil
	})
}

// removeGroupInFile takes the group name out of the settings file f (whose
// settings are s): off the users, out of the groups that include it, and
// its section.
func removeGroupInFile(f *settingsfile.File, s *people.Settings, name string) {
	without := func(groups []string) []string {
		return slices.DeleteFunc(slices.Clone(groups), func(g string) bool { return g == name })
	}
	for _, u := range tasksyntax.SortedKeys(s.Users) {
		if groups := s.Users[u].Groups; slices.Contains(groups, name) {
			SetGroups(f, u, without(groups))
		}
	}
	for _, g := range tasksyntax.SortedKeys(s.Includes) {
		if in := s.Includes[g]; g != name && slices.Contains(in, name) {
			SetIncludes(f, g, without(in))
		}
	}
	f.RemoveGroup(name)
}

// RemoveGroupOp ends the group, for one who manages it: the settings
// forget it (off its people, out of the groups made of it, its section),
// and every space's list takes its entries out right after they are
// written (saveConfig), the last entry that owns a space too, which leaves
// that space without an owner; for its other members the space stays as
// it is. Should that last step stop, the entries left name no group, count
// for no one, and are taken out when a group of the name is made. A group
// has no pages, so nothing else is asked; a group another includes is an
// admin's to end (GroupKept). id: as RenameGroupOp's.
func (sps *Spaces) RemoveGroupOp(user access.Asker, group, id string) error {
	s := sps.Settings()
	if !place.GroupNameRE.MatchString(group) || !slices.Contains(access.KnownGroups(s), group) || !sps.managesGroup(user, group) {
		return refusal.ErrNotFound
	}
	if err := sps.GroupKept(s, user, group); err != nil {
		return err
	}
	return sps.changeGroups(user.Name, nil, func(f *settingsfile.File) error {
		now := SettingsOf(f.Text())
		if !sps.ManagesGroup(now, user.Name, group) {
			return refusal.ErrNotFound
		}
		if err := stillShown(now, group, id, true); err != nil {
			return err
		}
		if err := sps.GroupKept(now, user, group); err != nil {
			return err
		}
		removeGroupInFile(f, now, group)
		return nil
	})
}

// RemoveUserInFile takes user out of the settings file f: their section, and
// their name off the owners of every group, as a user who is removed owns
// nothing, and whoever is added by that name later doesn't either. The
// owners are read once the section is gone: an error in it would hide them
// (SettingsOf), and goes with it. An error where the settings that leaves
// can't be saved (settingsMade), so whoever removes them asks before anything
// of theirs is ended.
// Open to the doors for the admin page and the commands, which edit the
// file's text with it.
//
//zone:door
func RemoveUserInFile(f *settingsfile.File, user string) error {
	f.RemoveUser(user)
	s := SettingsOf(f.Text())
	for _, g := range tasksyntax.SortedKeys(s.Owners) {
		if owners := s.Owners[g]; slices.Contains(owners, user) {
			SetOwners(f, g, slices.DeleteFunc(slices.Clone(owners), func(o string) bool { return o == user }))
		}
	}
	_, err := settingsMade(f)
	return err
}
