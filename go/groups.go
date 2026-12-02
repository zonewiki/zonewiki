// Groups (docs/spec/users.md, Groups): whoever may write makes one, of
// named people, without an admin: they are its owner (owners in its
// [group …] section), and its owners say who is in it and what it is
// called. An admin manages every group there, also what it includes (a
// group made of groups), and the folders in groups/ no one sees are found
// for them. Who is in a group is still said in one place, on the users
// (groups in their sections): an owner's change writes it there, for their
// group alone, as an admin's does for any. A rename takes the group's
// folder, the lists that are for it and the settings along
// (renameGroupOp). A group's name is never reused for another while a
// folder of it is there or has a history (groupNameTaken). What is done to
// the group's folder (moved with all that is in it, its pages moved to the
// wiki or deleted) is placefolders.go's, which this file calls and which
// uses nothing of it. The Groups page (/groups), which asks these
// operations, is groupsweb.go's.
package main

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/taskmodel"
)

// knownGroups: every group there is: someone is in it, it has a section
// (what it includes, its owners, even with nobody in it), or a group is
// said to include it. What a field takes as a group's name is one of these
// (groupsNamed).
func knownGroups(s *Settings) []string {
	out := s.groups()
	more := sortedKeys(s.Owners)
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

// strayGroupNames: the groups whose folder in groups/ no one sees, by the
// folder's name: an admin puts someone in one of them, and the folder is
// that group's again.
func (wk *Wiki) strayGroupNames() []string {
	var out []string
	for _, p := range wk.strayGroups() {
		if g := strings.ToLower(path.Base(p)); groupNameRE.MatchString(g) && isDir(filepath.Join(wk.cfg.Data, p)) {
			out = append(out, g)
		}
	}
	return out
}

// groupsNamed: the groups text names, each one of those given (a field
// takes only a group there is), or why not.
func groupsNamed(text string, known []string) ([]string, error) {
	named, bad := parseGroups(text)
	if bad != "" {
		return nil, refuse(msgGroupNameInvalid, bad, msgGroupNameRule.with())
	}
	for _, g := range named {
		if !slices.Contains(known, g) {
			return nil, refuse(msgNoGroup, g)
		}
	}
	return named, nil
}

// mayMakeGroup: user may make a group: a user who may write (no viewer,
// not disabled).
func (wk *Wiki) mayMakeGroup(s *Settings, user asker) bool {
	u := s.Users[user.Name]
	return u != nil && !u.Disabled && !user.ReadOnly && !s.isViewer(wk, user.Name)
}

// groupNameTaken: something goes by the group name already, so a new group
// (or one renamed) can't take it: a group there is (someone is in it, or it
// has a section), a name a group is said to include, a folder in groups/
// (whose pages would be the new group's: a group nobody is in keeps its
// folder), or a task list that is for it (which would be the new group's
// too). The names of the groups are no secret among a wiki's users (a
// list's Who it is for… completes from them), so saying "taken" tells
// nothing new.
//
// And what a group of that name left behind: its folder's history (a group
// renamed or ended: its pages' versions are still read at groups/<name>/…,
// by who is in a group of that name). A new group of the name would be
// shown it, so the name stays taken; but for the group that went by it
// (as: the group being renamed, whose was names it), which takes its own
// name back, and which alone does: a name in any group's was is taken for
// every other.
func (wk *Wiki) groupNameTaken(s *Settings, name, as string) bool {
	if wk.groupNameUsed(s, name) {
		return true
	}
	// A name another group went by is that group's to take back, with its
	// folder's history under it, whether the history holds a page yet or
	// not: else a group renamed before it had one would leave the name to
	// the next group, and take it back with that group's past once that one
	// moved on. And two that went by it (written so by hand) take it back
	// neither: its history is no one group's.
	for g, was := range s.Was {
		if g != as && slices.Contains(was, name) {
			return true
		}
	}
	if as != "" && slices.Contains(s.Was[as], name) {
		return false
	}
	return wk.folderHasHistory(groupFolder(name))
}

// groupNameUsed: something goes by the name now (groupNameTaken).
func (wk *Wiki) groupNameUsed(s *Settings, name string) bool {
	if s.isGroup(name) {
		return true
	}
	entries, _ := os.ReadDir(filepath.Join(wk.cfg.Data, groupsFolder()))
	for _, e := range entries {
		if strings.ToLower(e.Name()) == name {
			return true
		}
	}
	return false
}

// groupTakenMsg: what who asks for a name that is taken is told.
func groupTakenMsg(name string) said {
	return msgGroupNameTaken.with(name, groupsFolder())
}

// oneGroupName: the one group's name text names, or why it is none.
func oneGroupName(text string) (string, error) {
	named, bad := parseGroups(text)
	if bad != "" || len(named) != 1 {
		return "", refuse(msgGroupNameInvalid, strings.TrimSpace(text), msgGroupNameRule.with())
	}
	return named[0], nil
}

// usersNamed: the users text names, or the first that is none.
func usersNamed(s *Settings, text string) ([]string, error) {
	names, bad := parseNames(text)
	if bad == "" {
		for _, n := range names {
			if s.Users[n] == nil {
				bad = n
				break
			}
		}
	}
	if bad != "" {
		return nil, refuse(msgGroupNotUser, bad)
	}
	return names, nil
}

// setMembers writes who is in group by name, in the file f whose settings
// are s: each user's groups gain or lose that one name, and nothing else of
// theirs changes.
func setMembers(f *settingsfile.File, s *Settings, group string, members []string) {
	for _, name := range sortedKeys(s.Users) {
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
		setGroups(f, name, groups)
	}
}

// makeGroupOp makes the group name for user, who is in it and its owner,
// with the people named (users of the wiki). Refused for who may not write,
// and for a name that is taken (groupNameTaken).
func (wk *Wiki) makeGroupOp(user asker, nameText, people string) (string, error) {
	s := wk.latestSettings()
	if !wk.mayMakeGroup(s, user) {
		return "", errReadOnly
	}
	name, err := oneGroupName(nameText)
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
	return name, wk.changeSettings(user.Name, func(f *settingsfile.File) error {
		// Judged on the file as it is read for the change, not as it was a
		// moment ago: two who make the same group don't both get it.
		now := settingsOf(f.Text())
		if wk.groupNameTaken(now, name, "") {
			return refuseSaid(refusedExists, groupTakenMsg(name))
		}
		for _, m := range members {
			if now.Users[m] == nil {
				return refuse(msgGroupNotUser, m)
			}
		}
		setMembers(f, now, name, members)
		setOwners(f, name, []string{user.Name})
		return nil
	})
}

// groupPeopleOp sets who is in group by name, and its owners, for one who
// manages it (an owner, an admin); to anyone else there is no such group.
// Who is in it by way of a group it includes is not this field's. A group
// keeps an owner unless an admin takes the last out (it is an admin's
// then, as a group made on the host). Returns who is no longer in it.
func (wk *Wiki) groupPeopleOp(user asker, group, people, owners string) (left []string, err error) {
	before := wk.latestSettings()
	if !groupNameRE.MatchString(group) || !slices.Contains(knownGroups(before), group) || !before.managesGroup(wk, user.Name, group) {
		return nil, errNotFound
	}
	members, err := usersNamed(before, people)
	if err != nil {
		return nil, err
	}
	own, err := usersNamed(before, owners)
	if err != nil {
		return nil, err
	}
	if len(own) == 0 && !before.isAdmin(user.Name) {
		return nil, refuse(msgGroupKeepsOwner)
	}
	err = wk.changeSettings(user.Name, func(f *settingsfile.File) error {
		now := settingsOf(f.Text())
		if !now.managesGroup(wk, user.Name, group) {
			return errNotFound
		}
		setMembers(f, now, group, members)
		setOwners(f, group, own)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return leftGroup(before, wk.latestSettings(), group), nil
}

// mayLeave: user may take themselves out of group: its name is on them
// (who is in it by way of a group it includes leaves that one), it has
// owners (a group without is an admin's, and who is in it is the admin's
// to say), and they don't manage it (who does has Manage…, where a group
// keeps an owner). A viewer changes nothing.
func (wk *Wiki) mayLeave(s *Settings, user asker, group string) bool {
	u := s.Users[user.Name]
	return u != nil && !u.Disabled && !user.ReadOnly && !s.isViewer(wk, user.Name) && slices.Contains(u.Groups, group) &&
		len(s.Owners[group]) > 0 && !s.managesGroup(wk, user.Name, group)
}

// leaveGroupOp takes user out of group, for themselves: the group's name
// goes from their groups, and with it what is the group's from their sight
// (to fewer, and only for the one who asks). Its owners put them back.
func (wk *Wiki) leaveGroupOp(user asker, group string) error {
	if !groupNameRE.MatchString(group) || !wk.mayLeave(wk.latestSettings(), user, group) {
		return errNotFound
	}
	return wk.changeSettings(user.Name, func(f *settingsfile.File) error {
		now := settingsOf(f.Text())
		if !wk.mayLeave(now, user, group) {
			return errNotFound
		}
		setGroups(f, user.Name, slices.DeleteFunc(slices.Clone(now.Users[user.Name].Groups), func(g string) bool { return g == group }))
		return nil
	})
}

// renameGroupInFile gives the group old the name name wherever the settings
// file f (whose settings are s) names it: on the users, in the groups that
// include it, and its own section.
func renameGroupInFile(f *settingsfile.File, s *Settings, old, name string) {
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
	for _, u := range sortedKeys(s.Users) {
		if groups := s.Users[u].Groups; slices.Contains(groups, old) {
			setGroups(f, u, swap(groups))
		}
	}
	for _, g := range sortedKeys(s.Includes) {
		if in := s.Includes[g]; slices.Contains(in, old) {
			setIncludes(f, g, swap(in))
		}
	}
	f.RenameGroup(old, name)
	// The names it went by: its folder's history under them is its own.
	was := slices.DeleteFunc(append(slices.Clone(s.Was[old]), old), func(g string) bool { return g == name })
	slices.Sort(was)
	setGroupKey(f, name, "was", slices.Compact(was))
}

// renameGroupOp gives the group old the name nameText, for one who manages
// it: what is the group's by its name follows, so nobody loses anything.
// The lists that are for it are for the new name (one commit), its folder
// groups/<old>/ moves to groups/<name>/ with every link to its pages
// re-pointed and its files along (moveFolder's commit, and one for the
// files no page shows), and then the settings name it anew (the users, the
// groups that include it, its section). Until that last step nobody is in
// the new name's group, so what has moved is seen by no one for that
// moment, never by more. A step that fails puts the ones before it back;
// one that is made but for its commit counts as made, and the rename goes
// on to the settings: it returns the new name with that error, and the
// change is in the Uncommitted list. The caller holds pagesMu.
func (wk *Wiki) renameGroupOp(user asker, old, nameText string) (string, error) {
	s := wk.latestSettings()
	if !groupNameRE.MatchString(old) || !slices.Contains(knownGroups(s), old) || !s.managesGroup(wk, user.Name, old) {
		return "", errNotFound
	}
	name, err := oneGroupName(nameText)
	if err != nil {
		return "", err
	}
	if name == old {
		return "", refuseAs(refusedUnchanged, msgGroupAlreadyCalled, old)
	}
	if wk.groupNameTaken(s, name, old) {
		return "", refuseSaid(refusedExists, groupTakenMsg(name))
	}
	if err := wk.folderMoveRefused(user, groupFolder(old), groupFolder(name)); err != nil {
		return "", err
	}
	// The settings as they will be are good, before anything moves.
	f, err := readConfigFile(wk.configPath())
	if err != nil || f == nil {
		return "", writeFailed("The settings file can't be read", errOr(err, os.ErrNotExist))
	}
	renameGroupInFile(f, settingsOf(f.Text()), old, name)
	parsed, err := parseConfig(f.Text())
	if err == nil {
		_, err = loadSettings(parsed)
	}
	if err != nil {
		return "", err
	}
	// A step that fails undoes the ones before it and stops. One that is
	// made but for its commit (writtenAnyway) is made: the rename goes on,
	// since stopping there would leave the group's lists or pages under a
	// name the settings don't know, seen by no one, and says so at the end.
	// The group's lists and tasks are in its folder (groups/<group>/_tasks/),
	// so they go along with it.
	var uncommitted error
	if err := wk.moveGroupFolder(user, old, name); err != nil {
		if !writtenAnyway(err) {
			return "", err
		}
		uncommitted = err
	}
	err = wk.changeSettings(user.Name, func(f *settingsfile.File) error {
		renameGroupInFile(f, settingsOf(f.Text()), old, name)
		return nil
	})
	if err != nil {
		if back := wk.moveGroupFolder(user, name, old); back != nil && !writtenAnyway(back) {
			logf("renaming the group %s to %s failed (%v), and its pages are in %s still: %v", old, name, err, groupFolder(name), back)
		}
		return "", err
	}
	wk.watchesMoved(user, nil, groupFolder(old), groupFolder(name), true) // who watches its pages watches them where they are now
	return name, uncommitted
}

// groupKept: why the group can't be removed by user yet (nil: it can): it
// has task lists (a list has its own owners: theirs to move or delete
// first), or another group includes it and user is no admin (what a group
// is made of is an admin's). The lists user doesn't see are counted, not
// named.
func (wk *Wiki) groupKept(s *Settings, user asker, group string) error {
	var named []string
	hidden := 0
	at, _ := wk.placeAt(groupFolder(group)) // no one's for what is no group's name, and without users
	for _, l := range wk.taskFiles.ReadLists(taskmodel.GroupOwner(group)).Lists {
		if at.sees(wk, user) {
			named = append(named, "#"+l.Name)
		} else {
			hidden++
		}
	}
	if len(named)+hidden > 0 {
		names := strings.Join(named, ", ")
		var what fmt.Stringer = nameList(names)
		if hidden > 0 && names != "" {
			what = msgGroupListsAndHidden.with(names, hidden)
		} else if hidden > 0 {
			what = msgGroupListsHidden.with(hidden)
		}
		return refuseAs(refusedConflict, msgGroupHasTaskList, what)
	}
	if s.isAdmin(user.Name) {
		return nil
	}
	for _, g := range sortedKeys(s.Includes) {
		if slices.Contains(s.Includes[g], group) {
			return refuseAs(refusedConflict, msgGroupIncludedIn, g, group, g)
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
	for _, u := range sortedKeys(s.Users) {
		if groups := s.Users[u].Groups; slices.Contains(groups, name) {
			setGroups(f, u, without(groups))
		}
	}
	for _, g := range sortedKeys(s.Includes) {
		if in := s.Includes[g]; g != name && slices.Contains(in, name) {
			setIncludes(f, g, without(in))
		}
	}
	f.RemoveGroup(name)
}

// The answers to what becomes of a removed group's pages.
const (
	pagesMove   = "move"
	pagesDelete = "delete"
)

// removeGroupOp ends the group, for one who manages it. What is in its
// folder goes first, as pages says: **move** takes the pages to the folder
// folderText of the shared wiki (the group's name when empty: groups/dev/x
// is dev/x, its home dev/index), with every link re-pointed and the files
// they show, so everyone who uses the wiki sees them; **delete** deletes
// the pages and their files (they stay in git). A folder with anything in
// it wants one of the two. Then the settings forget the group: off its
// people, out of the groups made of it, its section. In that order, so
// nothing is in a folder no group is named as while the group is still
// there; a step that is made but for its commit counts as made
// (writtenAnyway), and the removal goes on and says so. A list that is for
// the group keeps it (groupKept). Returns the folder the pages are in now
// ("" when none moved). The caller holds pagesMu.
func (wk *Wiki) removeGroupOp(user asker, group, pages, folderText string) (folder string, err error) {
	s := wk.latestSettings()
	if !groupNameRE.MatchString(group) || !slices.Contains(knownGroups(s), group) || !s.managesGroup(wk, user.Name, group) {
		return "", errNotFound
	}
	if err := wk.groupKept(s, user, group); err != nil {
		return "", err
	}
	from := groupFolder(group)
	paths, holds := wk.folderHolds(from)
	var uncommitted error
	switch {
	case !holds:
	case pages == pagesMove:
		if folder = mdtext.ToSlug(strings.Trim(strings.TrimSpace(folderText), "/")); folder == "" {
			folder = group
		}
		if uncommitted, err = wk.moveFolderToShared(user, from, folder, paths, "Remove the group "+group, "removing the group "+group); err != nil {
			return "", err
		}
	case pages == pagesDelete:
		if uncommitted, err = wk.deletePlaceFolder(user, from, paths, "Remove the group "+group+": its pages"); err != nil {
			return "", err
		}
	default:
		return "", refuse(msgGroupHasPages)
	}
	if err := wk.changeSettings(user.Name, func(f *settingsfile.File) error {
		now := settingsOf(f.Text())
		if !now.managesGroup(wk, user.Name, group) {
			return errNotFound
		}
		removeGroupInFile(f, now, group)
		return nil
	}); err != nil {
		return folder, err
	}
	return folder, uncommitted
}

// moveGroupFolder moves the folder of the group old to that of the group
// name (movePlaceFolder), said as the group's: its commits say "The group
// old is called name", and a home that still says what Zonewiki wrote for
// old says the new name. Nothing to do for a group without a folder.
func (wk *Wiki) moveGroupFolder(user asker, old, name string) error {
	return wk.movePlaceFolder(user, groupFolder(old), groupFolder(name), "The group "+old+" is called "+name, "renaming the group "+old+" to "+name,
		"the group's", func(text string) (string, bool) { return groupHomeText(name), isGroupHomeText(text, old) })
}

// dropOwner takes user out of the owners of every group, in the settings
// file f: a user who is removed owns nothing, and whoever is added by that
// name later doesn't either.
func dropOwner(f *settingsfile.File, user string) {
	s := settingsOf(f.Text())
	for _, g := range sortedKeys(s.Owners) {
		if owners := s.Owners[g]; slices.Contains(owners, user) {
			setOwners(f, g, slices.DeleteFunc(slices.Clone(owners), func(o string) bool { return o == user }))
		}
	}
}
