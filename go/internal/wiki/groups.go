// Groups (docs/spec/users.md, Groups): a group is a named set of people
// and nothing else: it has no folder, no pages and no lists of its own. A
// space's member list may name it (@dev), and then whoever is in it is in
// that space (spacefile.go, membership.go). Whoever may write makes one, of
// named people, without an admin: they are its owner (owners in its
// [group …] section), and its owners say who is in it and what it is
// called. An admin manages every group there, also what it includes (a
// group made of groups). Who is in a group is still said in one place, on
// the users (groups in their sections): an owner's change writes it there,
// for their group alone, as an admin's does for any. A rename carries the
// group's name into every space's list that names it, and an end takes it
// out of them, in the same change of the settings file (saveConfig,
// spaceentries.go). The Groups page (/groups), which asks these
// operations, is groupsweb.go's.

package wiki

import (
	"slices"
	"strings"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/tasksyntax"
)

// KnownGroups: every group there is: someone is in it, it has a section
// (what it includes, its owners, even with nobody in it), or a group is
// said to include it. What a field takes as a group's name is one of these
// (GroupsNamed).
func KnownGroups(s *Settings) []string {
	out := s.Groups()
	more := tasksyntax.SortedKeys(s.Owners)
	for _, in := range s.Includes {
		more = append(more, in...)
	}
	for _, g := range more {
		if !slices.Contains(out, g) {
			out = append(out, g)
		}
	}
	slices.Sort(out)
	return out
}

// GroupsNamed: the groups text names, each one of those given (a field
// takes only a group there is), or why not.
func GroupsNamed(text string, known []string) ([]string, error) {
	named, bad := people.ParseGroups(text)
	if bad != "" {
		return nil, refusal.RefuseSaid(refusal.RefusedInvalid, people.GroupNameWhy(bad))
	}
	for _, g := range named {
		if !slices.Contains(known, g) {
			return nil, refusal.Refuse(msgNoGroup, g)
		}
	}
	return named, nil
}

// MayMakeGroup: user may make a group: a user who may write (no viewer,
// not disabled).
func (wk *Wiki) MayMakeGroup(s *Settings, user Asker) bool {
	u := s.Users[user.Name]
	return u != nil && !u.Disabled && !user.ReadOnly && !wk.IsViewer(s, user.Name)
}

// GroupNameTaken: a group goes by the name already, so a new group (or one
// renamed) can't take it: someone is in it, it has a section, or a group
// is said to include it (KnownGroups). Nothing else keeps a group's name:
// a group has no folder, so neither a folder in spaces/ nor its history is
// the group's, and what the history holds there is read by who is in the
// made space of that name (HistoryPlaceOf), whichever groups there are. An
// entry of a space's list that already names it is taken out when the
// group is made (saveConfig), so the new group is in no space by its name
// alone. The names of the groups are no secret among a wiki's users (a
// field completes from them), so saying "taken" tells nothing new.
func GroupNameTaken(s *Settings, name string) bool {
	return slices.Contains(KnownGroups(s), name)
}

// GroupTakenMsg: what who asks for a name that is taken is told.
func GroupTakenMsg(name string) said {
	return msgGroupNameTaken.With(name)
}

// OneGroupName: the one group's name text names, or why it is none: also
// a name no group may have (GroupNameKept).
func OneGroupName(text string) (string, error) {
	named, bad := people.ParseGroups(text)
	if people.NoGroupsName(bad) {
		return "", refusal.RefuseSaid(refusal.RefusedInvalid, people.GroupNameWhy(bad))
	}
	if bad != "" || len(named) != 1 {
		return "", refusal.Refuse(people.MsgGroupNameInvalid, strings.TrimSpace(text), people.MsgGroupNameRule.With())
	}
	if people.GroupNameKept(named[0]) {
		return "", refusal.RefuseAs(refusal.RefusedInvalid, msgGroupNameKept, named[0])
	}
	return named[0], nil
}

// usersNamed: the users text names, or the first that is none.
func usersNamed(s *Settings, text string) ([]string, error) {
	names, bad := people.ParseNames(text)
	if bad == "" {
		for _, n := range names {
			if s.Users[n] == nil {
				bad = n
				break
			}
		}
	}
	if bad != "" {
		return nil, refusal.Refuse(msgGroupNotUser, bad)
	}
	return names, nil
}

// setMembers writes who is in group by name, in the file f whose settings
// are s: each user's groups gain or lose that one name, and nothing else of
// theirs changes.
func setMembers(f *settingsfile.File, s *Settings, group string, members []string) {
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

// MakeGroupOp makes the group name for user, who is in it and its owner,
// with the people named (users of the wiki): their names, and nothing else,
// no folder and no page. Refused for who may not write, and for a name that
// is taken (GroupNameTaken) or no group's (OneGroupName). An entry of a
// space's list that already names it is taken out before the settings are
// written (saveConfig): the group is in no space until a list names it.
func (wk *Wiki) MakeGroupOp(user Asker, nameText, people string) (string, error) {
	s := wk.LatestSettings()
	if !wk.MayMakeGroup(s, user) {
		return "", errReadOnly
	}
	name, err := OneGroupName(nameText)
	if err != nil {
		return "", err
	}
	members, err := usersNamed(s, people)
	if err != nil {
		return "", err
	}
	if !slices.Contains(members, user.Name) {
		members = append(members, user.Name)
	}
	return name, wk.ChangeSettings(user.Name, func(f *settingsfile.File) error {
		// Judged on the file as it is read for the change, not as it was a
		// moment ago: two who make the same group don't both get it.
		now := SettingsOf(f.Text())
		if GroupNameTaken(now, name) {
			return refusal.RefuseSaid(refusal.RefusedExists, GroupTakenMsg(name))
		}
		for _, m := range members {
			if now.Users[m] == nil {
				return refusal.Refuse(msgGroupNotUser, m)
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
// then, as a group made on the host). Returns who is no longer in it.
func (wk *Wiki) GroupPeopleOp(user Asker, group, people, owners string) (left []string, err error) {
	before := wk.LatestSettings()
	if !place.GroupNameRE.MatchString(group) || !slices.Contains(KnownGroups(before), group) || !wk.ManagesGroup(before, user.Name, group) {
		return nil, refusal.ErrNotFound
	}
	members, err := usersNamed(before, people)
	if err != nil {
		return nil, err
	}
	own, err := usersNamed(before, owners)
	if err != nil {
		return nil, err
	}
	if len(own) == 0 && !before.IsAdmin(user.Name) {
		return nil, refusal.Refuse(msgGroupKeepsOwner)
	}
	err = wk.ChangeSettings(user.Name, func(f *settingsfile.File) error {
		now := SettingsOf(f.Text())
		if !wk.ManagesGroup(now, user.Name, group) {
			return refusal.ErrNotFound
		}
		setMembers(f, now, group, members)
		SetOwners(f, group, own)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return LeftGroup(before, wk.LatestSettings(), group), nil
}

// MayLeave: user may take themselves out of group: its name is on them
// (who is in it by way of a group it includes leaves that one), it has
// owners (a group without is an admin's, and who is in it is the admin's
// to say), and they don't manage it (who does has Manage…, where a group
// keeps an owner). A viewer changes nothing.
func (wk *Wiki) MayLeave(s *Settings, user Asker, group string) bool {
	u := s.Users[user.Name]
	return u != nil && !u.Disabled && !user.ReadOnly && !wk.IsViewer(s, user.Name) && slices.Contains(u.Groups, group) &&
		len(s.Owners[group]) > 0 && !wk.ManagesGroup(s, user.Name, group)
}

// LeaveGroupOp takes user out of group, for themselves: the group's name
// goes from their groups, and with it what is the group's from their sight
// (to fewer, and only for the one who asks). Its owners put them back.
func (wk *Wiki) LeaveGroupOp(user Asker, group string) error {
	if !place.GroupNameRE.MatchString(group) || !wk.MayLeave(wk.LatestSettings(), user, group) {
		return refusal.ErrNotFound
	}
	return wk.ChangeSettings(user.Name, func(f *settingsfile.File) error {
		now := SettingsOf(f.Text())
		if !wk.MayLeave(now, user, group) {
			return refusal.ErrNotFound
		}
		SetGroups(f, user.Name, slices.DeleteFunc(slices.Clone(now.Users[user.Name].Groups), func(g string) bool { return g == group }))
		return nil
	})
}

// RenameGroupInFile gives the group old the name name wherever the settings
// file f (whose settings are s) names it: on the users, in the groups that
// include it, and its own section (with what it says, a was written before
// a group had no folder too).
func RenameGroupInFile(f *settingsfile.File, s *Settings, old, name string) {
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
	f.RenameGroup(old, name)
}

// RenameGroupOp gives the group old the name nameText, for one who manages
// it: the settings name it anew (the users, the groups that include it, its
// section), and every space's list that names @old names the new name, with
// the role it had, in the same change (saveConfig): nothing moves, as a
// group has no folder. In this order: the entries already naming the new
// name are taken out first, then the settings are written, then the
// entries of the old name carried. A stop between the last two leaves
// lists naming @old, which names no group then and counts for no one: its
// people miss those spaces until an owner names the group again, and
// nobody else is let in, as a group made later as old has such entries
// taken out first. A connection's limit names spaces, not groups, so it
// stays as it is.
func (wk *Wiki) RenameGroupOp(user Asker, old, nameText string) (string, error) {
	s := wk.LatestSettings()
	if !place.GroupNameRE.MatchString(old) || !slices.Contains(KnownGroups(s), old) || !wk.ManagesGroup(s, user.Name, old) {
		return "", refusal.ErrNotFound
	}
	name, err := OneGroupName(nameText)
	if err != nil {
		return "", err
	}
	if name == old {
		return "", refusal.RefuseAs(refusal.RefusedUnchanged, msgGroupAlreadyCalled, old)
	}
	return name, wk.changeSettings(user.Name, map[string]string{old: name}, func(f *settingsfile.File) error {
		now := SettingsOf(f.Text())
		if !wk.ManagesGroup(now, user.Name, old) {
			return refusal.ErrNotFound
		}
		if GroupNameTaken(now, name) {
			return refusal.RefuseSaid(refusal.RefusedExists, GroupTakenMsg(name))
		}
		RenameGroupInFile(f, now, old, name)
		return nil
	})
}

// GroupKept: why the group can't be removed by user yet (nil: it can):
// another group includes it and user is no admin (what a group is made of
// is an admin's).
func (wk *Wiki) GroupKept(s *Settings, user Asker, group string) error {
	if s.IsAdmin(user.Name) {
		return nil
	}
	for _, g := range tasksyntax.SortedKeys(s.Includes) {
		if slices.Contains(s.Includes[g], group) {
			return refusal.RefuseAs(refusal.RefusedConflict, msgGroupIncludedIn, g, group, g)
		}
	}
	return nil
}

// removeGroupInFile takes the group name out of the settings file f (whose
// settings are s): off the users, out of the groups that include it, and
// its section.
func removeGroupInFile(f *settingsfile.File, s *Settings, name string) {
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
// and every space's list takes its entries out after the settings are
// written (saveConfig), the last entry that owns a space too, which leaves
// that space without an owner; for its other members the space stays as
// it is. Should that last step stop, the entries left name no group, count
// for no one, and are taken out when a group of the name is made. A group
// has no pages, so nothing else is asked; a group another includes is an
// admin's to end (GroupKept).
func (wk *Wiki) RemoveGroupOp(user Asker, group string) error {
	s := wk.LatestSettings()
	if !place.GroupNameRE.MatchString(group) || !slices.Contains(KnownGroups(s), group) || !wk.ManagesGroup(s, user.Name, group) {
		return refusal.ErrNotFound
	}
	if err := wk.GroupKept(s, user, group); err != nil {
		return err
	}
	return wk.ChangeSettings(user.Name, func(f *settingsfile.File) error {
		now := SettingsOf(f.Text())
		if !wk.ManagesGroup(now, user.Name, group) {
			return refusal.ErrNotFound
		}
		if err := wk.GroupKept(now, user, group); err != nil {
			return err
		}
		removeGroupInFile(f, now, group)
		return nil
	})
}

// DropOwner takes user out of the owners of every group, in the settings
// file f: a user who is removed owns nothing, and whoever is added by that
// name later doesn't either.
func DropOwner(f *settingsfile.File, user string) {
	s := SettingsOf(f.Text())
	for _, g := range tasksyntax.SortedKeys(s.Owners) {
		if owners := s.Owners[g]; slices.Contains(owners, user) {
			SetOwners(f, g, slices.DeleteFunc(slices.Clone(owners), func(o string) bool { return o == user }))
		}
	}
}
