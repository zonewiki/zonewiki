// Who is in a place (docs/spec/users.md; place.go says what a place is):
// everyone in everyone's, a user in their own, a group's members in the
// group's, who sees a task in the place of its files, no one in no one's.
// It is one question, place.member, asked for an asker (who is asking: a
// user, or an assistant's connection that was given less than its user
// has), and what a connection was given less is applied in it and nowhere
// else. Everything that asks who sees a place, whose it is, which places
// are an asker's and who a place's people are is built on it: sees, own,
// theirs, hasPrivate, lacksPrivate, groupPlaces, groupsFor, taskGroups,
// placeSeers, losers, listMembers. within is the other question, about
// every reader a place has or comes to have.
//
// Who is in a group is the settings' fact about people (memberOf, groupsOf,
// groupIn, groupMembers), which knows no connection: among the access code
// it is asked in this file alone, and outside it only where the question is
// about people, each use on a list (TestMembershipIsAskedInOnePlace,
// TestWhatIsTheirsIsAskedInOnePlace). Who may see and change what is kept
// in a place is access.go's, which asks here.
package main

import (
	"os"
	"path/filepath"
	"strings"
	askerpkg "zonewiki/internal/asker"
	"zonewiki/internal/taskfiles"
)

// asker: who is asking (package asker): a user, or an assistant's
// connection that was given less than its user has. Every function that
// answers who may see or change something takes one, so a limit a
// connection has holds wherever the question is asked; a function that
// only needs to know who someone is (a commit's author, whose Inbox) takes
// the name, asker.Name.
type asker = askerpkg.Asker

// asUser: the user name themselves, with all they may: what Zonewiki asks
// about a user it knows by name (whom a task is given to, who gets a mail),
// never about a request, whose asker is userOf(r).
func asUser(name string) asker { return askerpkg.User(name) }

// seesTaskFiles: user sees the files of the task id: who sees the task.
// Before there is a task of that id (its dialog is open and a file is
// pasted for the id it made up) they are who put the first one there's
// alone (unsavedBy), as theirs as their private place is; once there is
// none any more (deleted for good: the files stay, for the undo) no one's.
// Without users everyone's, as everything is.
func (wk *Wiki) seesTaskFiles(user asker, id string) bool {
	if user.Name == visitor || !taskFolderRE.MatchString(id) {
		return false
	}
	s := wk.settings()
	if s.Users == nil {
		return true
	}
	if u := s.Users[user.Name]; u == nil || u.Disabled {
		return false
	}
	if t := wk.taskFiles.Find(id); t != nil {
		// An id in another case is no task's (its folder is another, or on a
		// file system that ignores case the task's: no way in either way).
		return t.ID == id && wk.canSeeTask(user, t)
	}
	return place{ofUser, wk.unsavedBy(id)}.own(wk, user)
}

// tasksEveryReaderSees: the tasks refs name (resolveTaskRefs: an id or its
// start, a done task by the one it spawned) that every reader of what is
// kept at p sees, for what is made once for all of them (the tasks a
// page's text names, in the search index): asked as a personal place's
// user without their groups (a connection of theirs may lack one), and
// anywhere else as no one in particular, who sees what is shared alone.
// The asker it asks with stays here.
func (p place) tasksEveryReaderSees(wk *Wiki, refs []string) map[string]*Task {
	return wk.resolveTaskRefs(asUser(p.user()).WithGroups(nil), refs)
}

// membership: how an asker is in a place, which place.member answers: the
// question is who is in a place as what, so its answer names the way of
// being in one rather than saying yes or no. There is one way (asMember);
// a door asks in().
type membership int

const (
	notIn    membership = iota // the zero value: not in the place, which is then no place of theirs
	asMember                   // in it: what is kept there is theirs to see
)

// in: the asker is in the place, as whatever.
func (m membership) in() bool { return m != notIn }

// member: how user is in the place p, the one question about who is in a
// place: everyone is in everyone's; a user in their own; who is in a group
// (the settings' memberOf: named on them or by way of a group theirs is
// part of, and not disabled) in the group's; who sees a task in the place
// of its files (seesTaskFiles); no one in no one's. Everything that asks
// who sees a place, whose it is, which places are an asker's and who a
// place's people are is built on this (sees, own, theirs, inGroup,
// groupPlaces, groupsFor, hasPrivate, lacksPrivate, taskGroups; placeSeers,
// losers, listMembers), so the rule is said once.
//
// What a connection was given less than its user sees is applied here and
// nowhere else: not their private place (HasPrivate), only some of their
// groups (HasGroup). groupPlaces asks the settings for the user's groups
// only to know which to put to this question. Elsewhere the settings are
// asked who is in a group with the name of who asks only on the Groups page
// (groups.go), which a session reaches and no connection's token does:
// anywhere a connection comes, that would give a narrowed asker its user's
// groups back.
func (p place) member(wk *Wiki, user asker) membership {
	in := false
	switch p.kind {
	case ofEveryone:
		in = true
	case ofUser:
		in = p.name == user.Name && user.HasPrivate()
	case ofGroup:
		in = user.HasGroup(p.name) && wk.settings().memberOf(user.Name, p.name)
	case ofTask:
		in = wk.seesTaskFiles(user, p.name)
	}
	if in {
		return asMember
	}
	return notIn
}

// own: it is user's own, and theirs alone.
func (p place) own(wk *Wiki, user asker) bool { return p.kind == ofUser && p.member(wk, user).in() }

// sees: user sees what is kept there: who is in the place (member):
// everyone what is shared, a user their own, a group's members what is the
// group's (an admin who is none of them doesn't, as an admin sees no
// private page; nor a visitor, who is in no group).
func (p place) sees(wk *Wiki, user asker) bool { return p.member(wk, user).in() }

// inGroup: the group's place is user's: they are in the group, and an asker
// that was given only some of its user's groups was given this one (member).
func (wk *Wiki) inGroup(user asker, group string) bool {
	return place{ofGroup, group}.member(wk, user).in()
}

// groupPlaces: the groups' places user is in (member), A–Z by the group:
// for what lists them or their folders. The settings name the groups to ask
// about (groupsOf: those the user is in), and member says which of them
// are this asker's.
func (wk *Wiki) groupPlaces(user asker) []place {
	var out []place
	for _, g := range wk.settings().groupsOf(user.Name) {
		if p := (place{ofGroup, g}); p.member(wk, user).in() {
			out = append(out, p)
		}
	}
	return out
}

// groupsFor: the groups whose places are user's (groupPlaces), by their
// names, A–Z: for what offers or shows them by name (a form's choices, a
// menu, a connection's groups), as outside the access code a place isn't
// asked whose it is.
func (wk *Wiki) groupsFor(user asker) []string {
	var out []string
	for _, p := range wk.groupPlaces(user) {
		out = append(out, p.name)
	}
	return out
}

// taskGroups: the groups whose lists and tasks user reads and writes (the
// task store's Groups): those whose places are theirs (groupsFor), every
// group for Zonewiki itself (taskfiles.Everyone); none without users.
func (wk *Wiki) taskGroups(user asker) []string {
	if wk.settings().Users == nil {
		return nil
	}
	if user.Name == taskfiles.Everyone.Name {
		return knownGroups(wk.settings())
	}
	return wk.groupsFor(user)
}

// theirs: p is a user's or a group's place that user sees: their own
// folder, or one of a group they are in (not the shared wiki, which is
// everyone's, nor a place that is no one's). Where an upload of theirs is
// kept with its page, and which uploads they are served.
func (p place) theirs(wk *Wiki, user asker) bool {
	return (p.kind == ofUser || p.kind == ofGroup) && p.member(wk, user).in()
}

// placeSeers: the people of the place p: the users who are in it (member,
// each asked as themselves) and can sign in, A–Z. What asks for all of a
// place's people asks here: losers, listMembers, who sees a place in words
// (placeWho), who can be told of a page (mentionableOn), who a share
// reaches (shareTargets).
func (wk *Wiki) placeSeers(p place) []string {
	var out []string
	s := wk.settings()
	for _, name := range sortedKeys(s.Users) {
		if !s.Users[name].Disabled && p.sees(wk, asUser(name)) {
			out = append(out, name)
		}
	}
	return out
}

// losers: who sees what is kept at from and wouldn't at to: the people of
// from (placeSeers) who are not in to.
func (wk *Wiki) losers(from, to place) []string {
	var out []string
	for _, name := range wk.placeSeers(from) {
		if !to.sees(wk, asUser(name)) {
			out = append(out, name)
		}
	}
	return out
}

// within: everyone who sees what is kept at p sees what is kept at q too:
// q is the same place or a wider one. What a link's mark asks (does every
// reader of this page see its target), and a move (does it take the page
// from anyone). Between groups it goes by how they are made, not by who
// happens to be in them: dev is within product while product includes dev,
// and two groups of the same people are two. So it is not member's
// question, which is about one asker now: within is about every reader a
// place has or comes to have. Only a user's place has one reader for good,
// and it is within a group's while that user is in the group (the settings'
// fact about the person, whatever a connection of theirs was given).
func (p place) within(wk *Wiki, q place) bool {
	switch {
	case q.shared():
		return true
	case p.kind == ofUser:
		return q == p || q.kind == ofGroup && wk.settings().memberOf(p.name, q.name)
	case p.kind == ofGroup:
		return q.kind == ofGroup && (q.name == p.name || wk.settings().groupIn(p.name, q.name))
	}
	return false
}

// listMembers: the users who see a group's list l and can be given its
// tasks, A–Z: the people of the list's place (placeSeers), the group's
// members; none for any other list (a shared one is everyone's, a private
// one its user's alone).
func (wk *Wiki) listMembers(l ListInfo) []string {
	if l.Group() == "" {
		return nil
	}
	return wk.placeSeers(wk.ownerPlace(l.Owner))
}

// privateFolder: user's private folder ("private/alice", userFolder of
// their name), "" without users (or for Zonewiki itself, which has no
// user, and for a visitor).
func (wk *Wiki) privateFolder(user asker) string {
	if wk.settings().Users == nil || user.Name == "" || user.Name == visitor {
		return ""
	}
	return userFolder(user.Name)
}

// lacksPrivate: user is a user of this wiki whose private place isn't there
// for it (an assistant's connection that wasn't given it). Not the same as
// a wiki without users, where nothing is private and privateFolder is "":
// here the Inbox, the notes and the private lists are, and aren't its.
func (wk *Wiki) lacksPrivate(user asker) bool {
	return wk.privateFolder(user) != "" && !place{ofUser, user.Name}.own(wk, user)
}

// hasPrivate: user has a private place (privateFolder) and it is there for
// them (place.own): whose private pages, notes, lists and tasks are read
// and made (the task store's Private, a user's own registry of lists).
func (wk *Wiki) hasPrivate(user asker) bool {
	return wk.privateFolder(user) != "" && place{ofUser, user.Name}.own(wk, user)
}

// strayGroups: what lies in groups/ that no one sees, for a warning at
// start (and for a wiki that had a folder groups/ before group folders:
// docs/spec/users.md, Group pages): the folder of a group nobody is in, a
// folder no group can be named as, a page put in groups/ itself.
func (wk *Wiki) strayGroups() []string {
	s := wk.settings()
	if s.Users == nil {
		return nil
	}
	entries, _ := os.ReadDir(filepath.Join(wk.cfg.Data, groupsFolder()))
	var stray []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if !e.IsDir() || len(s.groupMembers(strings.ToLower(e.Name()))) == 0 {
			stray = append(stray, groupFolder(e.Name()))
		}
	}
	return stray
}
