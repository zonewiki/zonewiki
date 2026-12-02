// Who is in a place (docs/spec/users.md; place.go says what a place is):
// everyone in everyone's, a user in their own, a group's members in the
// group's, who sees a task in the place of its files, no one in no one's.
// A place answers it from its member list (Place.members), but a task's
// files, which ask the task.
// It is one question, Place.member, asked for an asker (who is asking: a
// user, or an assistant's connection that was given less than its user
// has), and what a connection was given less is applied in it and nowhere
// else. Everything that asks who sees a place, whose it is, which places
// are an asker's and who a place's people are is built on it: Sees, Own,
// Theirs, hasPrivate, LacksPrivate, GroupPlaces, GroupsFor, taskGroups,
// PlaceSeers, losers, ListMembers. Within is the other question, about
// every reader a place has or comes to have.
//
// Who is in a group is the settings' fact about people (MemberOf, GroupsOf,
// groupIn, GroupMembers), which knows no connection: among the access code
// it is asked in this file alone, and outside it only where the question is
// about people, each use on a list (TestMembershipIsAskedInOnePlace,
// TestWhatIsTheirsIsAskedInOnePlace). Who may see and change what is kept
// in a place is access.go's, which asks here.

package wiki

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	askerpkg "zonewiki/internal/asker"
	"zonewiki/internal/taskfiles"
)

// Asker: who is asking (package asker): a user, or an assistant's
// connection that was given less than its user has. Every function that
// answers who may see or change something takes one, so a limit a
// connection has holds wherever the question is asked; a function that
// only needs to know who someone is (a commit's author, whose Inbox) takes
// the name, Asker.Name. The packages above the wiki name the type as
// asker.Asker; the wiki's exported functions take it under this name.
type Asker = askerpkg.Asker

// AsUser: the user name themselves, with all they may: what Zonewiki asks
// about a user it knows by name (whom a task is given to, who gets a mail),
// never about a request, whose asker is userOf(r).
func AsUser(name string) Asker { return askerpkg.User(name) }

// seesTaskFiles: user sees the files of the task id: who sees the task.
// Before there is a task of that id (its dialog is open and a file is
// pasted for the id it made up) they are who put the first one there's
// alone (unsavedBy), as theirs as their private place is; once there is
// none any more (deleted for good: the files stay, for the undo) no one's.
// Without users everyone's, as everything is.
func (wk *Wiki) seesTaskFiles(user Asker, id string) bool {
	if user.Name == Visitor || !taskFolderRE.MatchString(id) {
		return false
	}
	s := wk.Settings()
	if s.Users == nil {
		return true
	}
	if u := s.Users[user.Name]; u == nil || u.Disabled {
		return false
	}
	if t := wk.TaskFiles.Find(id); t != nil {
		// An id in another case is no task's (its folder is another, or on a
		// file system that ignores case the task's: no way in either way).
		return t.ID == id && wk.CanSeeTask(user, t)
	}
	return Place{OfUser, wk.unsavedBy(id)}.Own(wk, user)
}

// tasksEveryReaderSees: the tasks refs name (ResolveTaskRefs: an id or its
// start, a done task by the one it spawned) that every reader of what is
// kept at p sees, for what is made once for all of them (the tasks a
// page's text names, in the search index): asked as a personal place's
// user without their groups (a connection of theirs may lack one), and
// anywhere else as no one in particular, who sees what is shared alone.
// The asker it asks with stays here.
func (p Place) tasksEveryReaderSees(wk *Wiki, refs []string) map[string]*Task {
	return wk.ResolveTaskRefs(AsUser(p.User()).WithGroups(nil), refs)
}

// membership: how an asker is in a place, which Place.member answers: the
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

// memberEntry: one entry of a place's member list (Place.members): who it
// takes in (everyone, a user by name, or a group's members) and as what.
type memberEntry struct {
	who  entryKind
	name string // the user (aUser) or the group (aGroup), else ""
	as   memberRole
}

// entryKind: whom a member list's entry takes in.
type entryKind int

const (
	anyone entryKind = iota // every asker: a user, a visitor, Zonewiki itself
	aUser                   // the user of that name
	aGroup                  // who is in the group (the settings' MemberOf)
)

// memberRole: as what an entry takes its people in. Nothing decides by it:
// who writes is the account's (Place.Writes, ChangesNothing).
type memberRole int

const (
	roleWrites memberRole = iota + 1 // reads and writes what is kept there
	roleOwns                         // and it is theirs
)

// members: the place's member list, worked out from the place: everyone's
// [everyone, writes], a user's [that user, owns], a group's [@group,
// writes] (so whoever is in the group now, nobody too), no one's the empty
// list. ok false for a task's files, which have no list of their own: who
// sees the task is in them (seesTaskFiles).
func (p Place) members() (list []memberEntry, ok bool) {
	switch p.Kind {
	case OfEveryone:
		return []memberEntry{{anyone, "", roleWrites}}, true
	case OfUser:
		return []memberEntry{{aUser, p.Name, roleOwns}}, true
	case OfGroup:
		return []memberEntry{{aGroup, p.Name, roleWrites}}, true
	case ofTask:
		return nil, false
	}
	return nil, true
}

// takesIn: the entry takes user in: everyone any asker (a visitor, and
// Zonewiki itself, which has no name, too); a user the asker of that name;
// a group who is in it (MemberOf: named on them or by way of a group theirs
// is part of, and not disabled).
func (e memberEntry) takesIn(wk *Wiki, user Asker) bool {
	switch e.who {
	case aUser:
		return e.name == user.Name
	case aGroup:
		return wk.Settings().MemberOf(user.Name, e.name)
	}
	return true
}

// member: how user is in the place p, the one question about who is in a
// place, answered from the place's member list (members): an entry of it
// takes them in (takesIn), so everyone is in everyone's; a user in their
// own; who is in a group (the settings' MemberOf: named on them or by way
// of a group theirs is part of, and not disabled) in the group's; no one
// in no one's, whose list is empty. A task's files have no list: who sees
// the task is in them (seesTaskFiles). Everything that asks
// who sees a place, whose it is, which places are an asker's and who a
// place's people are is built on this (sees, own, theirs, inGroup,
// GroupPlaces, GroupsFor, hasPrivate, LacksPrivate, taskGroups; PlaceSeers,
// losers, ListMembers), so the rule is said once.
//
// What a connection was given less than its user sees is applied here and
// nowhere else, to the place before its list is read: not their private
// place (HasPrivate), only some of their groups (HasGroup). The answer
// doesn't go by an entry's role: who writes is Place.Writes'. GroupPlaces
// asks the settings for the user's groups
// only to know which to put to this question. Elsewhere the settings are
// asked who is in a group with the name of who asks only on the Groups page
// (groups.go), which a session reaches and no connection's token does:
// anywhere a connection comes, that would give a narrowed asker its user's
// groups back.
func (p Place) member(wk *Wiki, user Asker) membership {
	list, ok := p.members()
	switch {
	case !ok:
		if wk.seesTaskFiles(user, p.Name) {
			return asMember
		}
		return notIn
	case p.Kind == OfUser && !user.HasPrivate(), p.Kind == OfGroup && !user.HasGroup(p.Name):
		return notIn
	}
	for _, e := range list {
		if e.takesIn(wk, user) {
			return asMember
		}
	}
	return notIn
}

// Own: it is user's own, and theirs alone.
func (p Place) Own(wk *Wiki, user Asker) bool { return p.Kind == OfUser && p.member(wk, user).in() }

// Sees: user sees what is kept there: who is in the place (member):
// everyone what is shared, a user their own, a group's members what is the
// group's (an admin who is none of them doesn't, as an admin sees no
// private page; nor a visitor, who is in no group).
func (p Place) Sees(wk *Wiki, user Asker) bool { return p.member(wk, user).in() }

// inGroup: the group's place is user's: they are in the group, and an asker
// that was given only some of its user's groups was given this one (member).
func (wk *Wiki) inGroup(user Asker, group string) bool {
	return Place{OfGroup, group}.member(wk, user).in()
}

// GroupPlaces: the groups' places user is in (member), A–Z by the group:
// for what lists them or their folders. The settings name the groups to ask
// about (GroupsOf: those the user is in), and member says which of them
// are this asker's.
func (wk *Wiki) GroupPlaces(user Asker) []Place {
	var out []Place
	for _, g := range wk.Settings().GroupsOf(user.Name) {
		if p := (Place{OfGroup, g}); p.member(wk, user).in() {
			out = append(out, p)
		}
	}
	return out
}

// GroupsFor: the groups whose places are user's (GroupPlaces), by their
// names, A–Z: for what offers or shows them by name (a form's choices, a
// menu, a connection's groups), as outside the access code a place isn't
// asked whose it is.
func (wk *Wiki) GroupsFor(user Asker) []string {
	var out []string
	for _, p := range wk.GroupPlaces(user) {
		out = append(out, p.Name)
	}
	return out
}

// taskGroups: the groups whose lists and tasks user reads and writes (the
// task store's Groups): those whose places are theirs (GroupsFor), every
// group for Zonewiki itself (taskfiles.Everyone); none without users.
func (wk *Wiki) taskGroups(user Asker) []string {
	if wk.Settings().Users == nil {
		return nil
	}
	if user.Name == taskfiles.Everyone.Name {
		return KnownGroups(wk.Settings())
	}
	return wk.GroupsFor(user)
}

// Theirs: p is a user's or a group's place that user sees: their own
// folder, or one of a group they are in (not the shared wiki, which is
// everyone's, nor a place that is no one's). Where an upload of theirs is
// kept with its page, and which uploads they are served.
func (p Place) Theirs(wk *Wiki, user Asker) bool {
	return (p.Kind == OfUser || p.Kind == OfGroup) && p.member(wk, user).in()
}

// PlaceSeers: the people of the place p: the users who are in it (member,
// each asked as themselves) and can sign in, A–Z. What asks for all of a
// place's people asks here: losers, ListMembers, who sees a place in words
// (PlaceWho), who can be told of a page (MentionableOn), who a share
// reaches (ShareTargets).
func (wk *Wiki) PlaceSeers(p Place) []string {
	var out []string
	s := wk.Settings()
	for _, name := range SortedKeys(s.Users) {
		if !s.Users[name].Disabled && p.Sees(wk, AsUser(name)) {
			out = append(out, name)
		}
	}
	return out
}

// losers: who sees what is kept at from and wouldn't at to: the people of
// from (PlaceSeers) who are not in to.
func (wk *Wiki) losers(from, to Place) []string {
	var out []string
	for _, name := range wk.PlaceSeers(from) {
		if !to.Sees(wk, AsUser(name)) {
			out = append(out, name)
		}
	}
	return out
}

// Within: everyone who sees what is kept at p sees what is kept at q too:
// q is the same place or a wider one. What a link's mark asks (does every
// reader of this page see its target), and a move (does it take the page
// from anyone). Between groups it goes by how they are made, not by who
// happens to be in them: dev is within product while product includes dev,
// and two groups of the same people are two. So it is not member's
// question, which is about one asker now: within is about every reader a
// place has or comes to have. Only a user's place has one reader for good,
// and it is within a group's while that user is in the group (the settings'
// fact about the person, whatever a connection of theirs was given).
//
// It is asked of the member lists (members): every entry of p's is covered
// by an entry of q's (covers). A list with everyone in it takes in every
// reader there is, so every place is within everyone's, no one's and a
// task's files too. Short of that, an empty list (no one's) is within no
// place, as a list that is no list (a task's files) is, and no place is
// within either: a move out of no one's is to more people only when it is
// to everyone's.
func (p Place) Within(wk *Wiki, q Place) bool {
	outer, _ := q.members()
	if slices.ContainsFunc(outer, func(o memberEntry) bool { return o.who == anyone }) {
		return true
	}
	inner, ok := p.members()
	if !ok || len(inner) == 0 {
		return false
	}
	for _, e := range inner {
		if !slices.ContainsFunc(outer, func(o memberEntry) bool { return o.covers(wk, e) }) {
			return false
		}
	}
	return true
}

// covers: whoever the entry inner takes in, now or whoever joins, e takes
// in too: everyone covers every entry; a group itself, the groups it is
// made of (groupIn) and a user while that user is in it (MemberOf); a user
// only themselves.
func (e memberEntry) covers(wk *Wiki, inner memberEntry) bool {
	switch e.who {
	case anyone:
		return true
	case aUser:
		return inner.who == aUser && inner.name == e.name
	}
	switch inner.who {
	case aGroup:
		return inner.name == e.name || wk.Settings().groupIn(inner.name, e.name)
	case aUser:
		return wk.Settings().MemberOf(inner.name, e.name)
	}
	return false
}

// ListMembers: the users who see a group's list l and can be given its
// tasks, A–Z: the people of the list's place (PlaceSeers), the group's
// members; none for any other list (a shared one is everyone's, a private
// one its user's alone).
func (wk *Wiki) ListMembers(l ListInfo) []string {
	if l.Group() == "" {
		return nil
	}
	return wk.PlaceSeers(wk.OwnerPlace(l.Owner))
}

// PrivateFolder: user's private folder ("private/alice", UserFolder of
// their name), "" without users (or for Zonewiki itself, which has no
// user, and for a visitor).
func (wk *Wiki) PrivateFolder(user Asker) string {
	if wk.Settings().Users == nil || user.Name == "" || user.Name == Visitor {
		return ""
	}
	return UserFolder(user.Name)
}

// LacksPrivate: user is a user of this wiki whose private place isn't there
// for it (an assistant's connection that wasn't given it). Not the same as
// a wiki without users, where nothing is private and PrivateFolder is "":
// here the Inbox, the notes and the private lists are, and aren't its.
func (wk *Wiki) LacksPrivate(user Asker) bool {
	return wk.PrivateFolder(user) != "" && !Place{OfUser, user.Name}.Own(wk, user)
}

// hasPrivate: user has a private place (PrivateFolder) and it is there for
// them (Place.Own): whose private pages, notes, lists and tasks are read
// and made (the task store's Private, a user's own registry of lists).
func (wk *Wiki) hasPrivate(user Asker) bool {
	return wk.PrivateFolder(user) != "" && Place{OfUser, user.Name}.Own(wk, user)
}

// StrayGroups: what lies in groups/ that no one sees, for a warning at
// start (and for a wiki that had a folder groups/ before group folders:
// docs/spec/users.md, Group pages): the folder of a group nobody is in, a
// folder no group can be named as, a page put in groups/ itself.
func (wk *Wiki) StrayGroups() []string {
	s := wk.Settings()
	if s.Users == nil {
		return nil
	}
	entries, _ := os.ReadDir(filepath.Join(wk.Cfg.Data, GroupsFolder()))
	var stray []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if !e.IsDir() || len(s.GroupMembers(strings.ToLower(e.Name()))) == 0 {
			stray = append(stray, GroupFolder(e.Name()))
		}
	}
	return stray
}
