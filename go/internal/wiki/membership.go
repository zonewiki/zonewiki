// Who is in a place (docs/spec/users.md; place.go says what a place is):
// whoever the main space's file takes in (spacefile.go) in the main space
// (everyone without users), a user in their own, whoever a made space's
// file takes in in that space, who sees a task in the place of its files,
// no one in no one's. A place answers it from its member list
// (members), but a task's files, which ask the task; the answer says
// as what (a member, an owner).
// It is one question, member, asked for an asker (who is asking: a
// user, or an assistant's connection that was given less than its user
// has), and what a connection was given less is applied in it and nowhere
// else. Everything that asks who sees a place, whose it is, which places
// are an asker's and who a place's people are is built on it: Sees, Own,
// Theirs, hasPrivate, LacksPrivate, SpacePlaces, SpacesFor, SpacesWritten,
// taskSpaces, taskPrivateSpaces, PlaceSeers, losers, ListMembers. Within
// is the other question, about every reader a place has or comes to have.
//
// Who is in a group is the settings' fact about people (MemberOf, GroupsOf,
// groupIn, GroupMembers), which knows no connection: among the access code
// it is asked in this file alone, and outside it only where the question is
// about people, each use on a list (TestMembershipIsAskedInOnePlace,
// TestWhatIsTheirsIsAskedInOnePlace). Who may see and change what is kept
// in a place is access.go's, which asks here.

package wiki

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	askerpkg "zonewiki/internal/asker"
	"zonewiki/internal/place"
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
	s := wk.settingsOf(user)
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
	return wk.Own(Place{Kind: place.OfUser, Name: wk.unsavedBy(id)}, user)
}

// tasksEveryReaderSees: the tasks refs name (ResolveTaskRefs: an id or its
// start, a done task by the one it spawned) that every reader of what is
// kept at p sees, for what is made once for all of them (the tasks a
// page's text names, in the search index): asked as a personal place's
// user given no space but that one (a connection of theirs may lack every
// other, the main space too); in the main space, and in the wiki's guide
// (found only by who is in the main space: Finds), the main space's, where
// every reader of p is in it (Within); anywhere else none, as a connection
// given that space alone may lack the main space and every other. The
// asker it asks with stays here.
func (wk *Wiki) tasksEveryReaderSees(p Place, refs []string) map[string]*Task {
	if p.Kind == place.OfUser {
		return wk.ResolveTaskRefs(AsUser(p.User()).WithSpaces(nil), refs)
	}
	main := place.Everyone()
	return wk.resolveTaskRefsWhere(func(t *Task) bool {
		return wk.OwnerPlace(t.Owner) == main && (p == main || p.Kind == place.OfGuide) && wk.Within(p, main)
	}, refs)
}

// membership: how an asker is in a place, which member answers: the
// question is who is in a place as what, so its answer names the way of
// being in one rather than saying yes or no: as a member, who sees and
// writes what is kept there, or as an owner, who also says who is in it
// (the highest role of the entries that take them in), or as a reader, who
// sees what a member sees and changes nothing there. A door asks in(),
// writes() or owns().
type membership int

const (
	notIn        membership = iota // the zero value: not in the place, which is then no place of theirs
	asReader                       // in it to read alone: as one its list takes in to read (reads), and in an ended space whoever its list takes in
	asEndedOwner                   // in an ended space to read alone, as one its list takes in as an owner: who may restore it (RestoredBy), and owns nothing while it is ended
	asMember                       // in it: what is kept there is theirs to see (and to write, where they write at all)
	asOwner                        // in it as an owner: who says who is in it

	// asArchivedOwner: in an archived space as one its list takes in as
	// an owner: who manages it (OwnedBy: its list, its title, Unarchive,
	// ending it) and writes nothing in it.
	asArchivedOwner
)

// in: the asker is in the place, as whatever.
func (m membership) in() bool { return m != notIn }

// owns: the asker is in the place as an owner, an archived space's too,
// who says who is in it and writes nothing there (writes).
func (m membership) owns() bool { return m == asOwner || m == asArchivedOwner }

// writes: the asker is in the place to write there, as a member or an
// owner: not to read alone (asReader, asEndedOwner), nor as an archived
// space's owner (asArchivedOwner).
func (m membership) writes() bool { return m == asMember || m == asOwner }

// membershipAs: the way of being in a place that the role r gives: reads
// a reader, writes a member, owns an owner; no role none.
func membershipAs(r SpaceRole) membership {
	switch r {
	case SpaceReads:
		return asReader
	case SpaceWrites:
		return asMember
	case SpaceOwns:
		return asOwner
	}
	return notIn
}

// memberEntry: one entry of a place's member list (members): who it
// takes in (everyone, a user by name, a group's members, every user, the
// admins) and as what. Its zero value takes in no one and covers nothing.
type memberEntry struct {
	who  entryKind
	name string    // the user (aUser) or the group (aGroup), else ""
	role SpaceRole // what it lets them do there
}

// entryKind: whom a member list's entry takes in.
type entryKind int

const (
	noEntry   entryKind = iota // the zero value: no one
	anyone                     // every asker: a user, a visitor, Zonewiki itself (the main space's everyone alone)
	aUser                      // the user of that name
	aGroup                     // who is in the group (the settings' MemberOf)
	everyUser                  // every user of the wiki, those who join later too: a made space's everyone, never a visitor
	theAdmins                  // whoever has the admin role
)

// memberList: a place's member list (members): its entries, and for
// a made space's and the main space's, the lookups that answer who is in
// it at the size of a company (by a user's name, by a group's), and that
// no account that can't be used is in it.
type memberList struct {
	entries []memberEntry
	made    bool                 // a made space's list: no one is in it whose account is disabled or waits for approval, nor anyone without one
	main    bool                 // the main space's list: no one is in it whose account is disabled or waits for approval; its everyone takes in who has none too
	closed  bool                 // an ended space's: who it takes in reads alone (asReader), and no one writes or owns there
	users   map[string]SpaceRole // a made space's user entries, by the name; nil for any other list
	groups  map[string]SpaceRole // a made space's group entries, by the group
	words   []memberEntry        // the entries the lookups don't hold (everyone, admins; all of a list without them)

	// archived: an archived space's: who it takes in reads alone, its
	// owners managing it (asArchivedOwner); the one place the file's
	// archived is turned into what people may do (membershipIn).
	archived bool
}

// Entries: the list's entries as written (members): shared, read, never
// changed.
func (l memberList) Entries() []memberEntry { return l.entries }

// Closed: the list is an ended space's (closed).
func (l memberList) Closed() bool { return l.closed }

// Archived: the list is an archived space's (archived).
func (l memberList) Archived() bool { return l.archived }

// Role: what the entry lets whom it takes in do.
func (e memberEntry) Role() SpaceRole { return e.role }

// Anyone: the entry takes in every asker (anyone: the main space's
// everyone).
func (e memberEntry) Anyone() bool { return e.who == anyone }

// Fact: the entry as a move's facts write it (memberFacts): whom it takes
// in, the name and the role, as numbers and a quoted name ("2:\"bob\":1").
func (e memberEntry) Fact() string { return fmt.Sprintf("%d:%q:%d", e.who, e.name, e.role) }

// word: the entry as a member list writes it, without its role ("bob",
// "@family", "everyone", "admins"); "" for one that takes in no one.
func (e memberEntry) word() string {
	switch e.who {
	case anyone, everyUser:
		return place.EveryoneEntry
	case theAdmins:
		return place.AdminsEntry
	case aGroup:
		return "@" + e.name
	}
	return e.name
}

// fixedList: a member list of these entries alone, worked out from a
// place, without lookups.
func fixedList(entries ...memberEntry) memberList {
	return memberList{entries: entries, words: entries}
}

// listOf: a space's member list, as its file says it (spacefile.go): the
// entries that were read, each as the kind it names, with the lookups;
// none for a file that can't be read, so the space is no one's. A made
// space that is ended keeps its list as it stood, closed: who it takes in
// reads what the space keeps (its history, its Deleted Pages) and changes
// nothing there. A made space that is archived keeps its list too, every
// entry read alone, its owners still managing it (membershipIn); a file
// that can't be read is no one's, archived or not.
// The main space's everyone takes in every asker (anyone: a public wiki's
// visitor, Zonewiki itself) but a user whose account can't be used; a made
// space's every user of the wiki.
func listOf(sp Space) memberList {
	main := sp.Name == place.MainSpaceFile
	l := memberList{made: !main, main: main, closed: sp.Ended && !main, archived: sp.Archived && !main,
		users: map[string]SpaceRole{}, groups: map[string]SpaceRole{}}
	every := everyUser
	if main {
		every = anyone
	}
	if sp.Broken != "" {
		return l
	}
	for _, e := range sp.Entries {
		group, isGroup := strings.CutPrefix(e.Who, "@")
		switch {
		case e.Who == place.EveryoneEntry:
			l.words = append(l.words, memberEntry{every, "", e.Role})
		case e.Who == place.AdminsEntry:
			l.words = append(l.words, memberEntry{theAdmins, "", e.Role})
		case isGroup:
			l.entries = append(l.entries, memberEntry{aGroup, group, e.Role})
			l.groups[group] = max(l.groups[group], e.Role)
			continue
		default:
			l.entries = append(l.entries, memberEntry{aUser, e.Who, e.Role})
			l.users[e.Who] = max(l.users[e.Who], e.Role)
			continue
		}
		l.entries = append(l.entries, l.words[len(l.words)-1])
	}
	return l
}

// members: the place's member list: the main space's what its file says
// (none without a file, or with one that can't be read; without users
// [everyone], every asker, worked out from the place), a user's [that
// user, who owns], the wiki's guide's [every user reads, admins write]
// (fixed, as a personal space's is), a made space's what its file says (none without a
// file, or with one that can't be read), no one's (and a place of a kind
// it doesn't know) the empty list. ok false for a task's files, which have
// no list of their own: who sees the task is in them (seesTaskFiles).
func (wk *Wiki) members(p Place) (list memberList, ok bool) { return wk.Settings().membersIn(p) }

// membersIn: members under the settings s, which a whole move reads once
// (WatchesMoved).
func (s *Settings) membersIn(p Place) (list memberList, ok bool) {
	switch p.Kind {
	case place.OfEveryone:
		if s == nil || s.Users == nil { // no settings yet: a text function's test
			return fixedList(memberEntry{anyone, "", SpaceWrites}), true
		}
		if k := s.spaces.mainKept(); k != nil {
			return k.list, true
		}
		return memberList{main: true}, true
	case place.OfUser:
		return fixedList(memberEntry{aUser, p.Name, SpaceOwns}), true
	case place.OfGuide:
		l := fixedList(memberEntry{everyUser, "", SpaceReads}, memberEntry{theAdmins, "", SpaceWrites})
		l.made = true
		return l, true
	case place.OfSpace:
		if k := s.spaces.space(p.Name); k != nil {
			return k.list, true
		}
		return memberList{made: true}, true
	case place.OfTask:
		return memberList{}, false
	}
	return memberList{}, true
}

// takesIn: the entry takes user in: everyone any asker (a visitor, and
// Zonewiki itself, which has no name, too); a user the asker of that name;
// a group who is in it (MemberOf: named on them or by way of a group theirs
// is part of, and not disabled); every user a user of the wiki; the admins
// whoever is an admin (and not disabled).
func (e memberEntry) takesIn(s *Settings, name string) bool {
	switch e.who {
	case anyone:
		return true
	case aUser:
		return e.name == name
	case aGroup:
		return s.MemberOf(name, e.name)
	case everyUser:
		return s.Users[name] != nil
	case theAdmins:
		return s.IsAdmin(name)
	}
	return false
}

// roleIn: the highest role of the entries of l that take the user of that
// name in under the settings s, none where none does: in a made space's
// list none for whom no account of the wiki is (a visitor, Zonewiki
// itself), and in a made space's and the main space's none whose account
// is disabled or waits for approval, whatever names them. A lookup each
// for their name and their groups, and the few entries that are words.
// The settings needn't be those in effect: who a list took in before a
// change of the settings (logPeopleMoved).
func (l memberList) roleIn(s *Settings, name string) SpaceRole {
	switch u := s.Users[name]; {
	case l.made && (u == nil || u.Disabled), l.main && u != nil && u.Disabled:
		return 0
	}
	best := l.users[name]
	if len(l.groups) > 0 {
		for _, g := range s.GroupsOf(name) {
			best = max(best, l.groups[g])
		}
	}
	for _, e := range l.words {
		if e.takesIn(s, name) {
			best = max(best, e.role)
		}
	}
	return best
}

// peopleChange: what a change of the settings from before to after does
// to the people of the groups and to who is an admin, worked out once for
// every space's list (peopleMoved, logPeopleMoved): every user before or
// after, A–Z, whether who is an admin changes, and the groups (by the name
// before and after, a renamed one's differing) whose people do.
type peopleChange struct {
	before, after *Settings
	users         []string
	admins        bool
	groups        map[[2]string]bool
	was, now      *settingsPeople
}

// newPeopleChange: the change from before to after (peopleChange).
func newPeopleChange(before, after *Settings) *peopleChange {
	c := &peopleChange{before: before, after: after, groups: map[[2]string]bool{}, was: before.people(), now: after.people()}
	seen := map[string]bool{}
	for _, s := range []*Settings{before, after} {
		for u := range s.Users {
			seen[u] = true
		}
	}
	c.users = slices.Sorted(maps.Keys(seen))
	c.admins = !slices.Equal(c.was.where(before.IsAdmin), c.now.where(after.IsAdmin))
	return c
}

// groupMoved: who is in the group old before the change isn't who is in
// the group now after it (MemberOf: the same users, who can use the wiki).
func (c *peopleChange) groupMoved(old, now string) bool {
	k := [2]string{old, now}
	moved, ok := c.groups[k]
	if !ok {
		moved = !slices.Equal(c.was.groups[old], c.now.groups[now])
		c.groups[k] = moved
	}
	return moved
}

// movesAny: the change moves someone into or out of some group (renamed:
// old → new name, the new one compared with the old) or the admins, so a
// list may be touched; else no list is.
func (c *peopleChange) movesAny(renamed map[string]string) bool {
	if c.admins {
		return true
	}
	for _, g := range slices.Concat(slices.Sorted(maps.Keys(c.was.groups)), slices.Sorted(maps.Keys(c.now.groups))) {
		if c.groupMoved(g, g) {
			return true
		}
	}
	for old, now := range renamed {
		if c.groupMoved(old, now) {
			return true
		}
	}
	return false
}

// peopleMoved: whom the change c brings into a space's list, read as was
// before it and as now after it (cameIn), and whom it takes out of it
// (left), A–Z, where an entry of it that names no one user is touched: a
// group whose people change (one named, or one a group named is made of,
// as GroupsOf counts both), or admins where who is an admin changes.
// Nothing for a list whose such entries take in the same people, nor for
// one that names users alone.
func peopleMoved(c *peopleChange, was, now Space) (cameIn, left []string) {
	touched := false
	for i, e := range now.Entries {
		g, isGroup := strings.CutPrefix(e.Who, "@")
		old, _ := strings.CutPrefix(was.Entries[i].Who, "@")
		touched = touched || isGroup && c.groupMoved(old, g) || !isGroup && e.Who == place.AdminsEntry && c.admins
	}
	if !touched {
		return nil, nil
	}
	then, list := listOf(was), listOf(now)
	for _, u := range c.users {
		in := c.before.Users[u] != nil && membershipAs(then.roleIn(c.before, u)).in()
		switch is := c.after.Users[u] != nil && membershipAs(list.roleIn(c.after, u)).in(); {
		case is && !in:
			cameIn = append(cameIn, u)
		case in && !is:
			left = append(left, u)
		}
	}
	return cameIn, left
}

// member: how user is in the place p, the one question about who is in a
// place, answered from the place's member list (members): the highest role
// of the entries that take them in (roleIn, takesIn), so in the main space
// and in a made space whoever its file takes in, as it says, and no one
// where there is no file or it can't be read (without users everyone is in
// the main space); a user in their own, as its owner; no one in no one's,
// whose list is empty. A task's files
// have no list: who sees the task is in them as in the task's place
// (listedAs), so an ended space's members read them alone. Everything
// that asks who sees a place, whose it is, which places are an asker's and
// who a place's people are is built on this (sees, own, theirs, inSpace,
// SpacePlaces, SpacesFor, hasPrivate, LacksPrivate, taskSpaces,
// taskPrivateSpaces; PlaceSeers, losers, ListMembers), so the rule is said
// once.
//
// What a connection was given less than its user sees is applied here and
// nowhere else, to the place before its list is read: not their private
// place (HasPrivate), only some of their spaces, by name, the main space's
// "main" (HasSpace, LimitName). The wiki's guide, which every user reads, a
// connection without the main space still reads, and only reads: it is
// kept in the main space's folder. SpacePlaces asks the lists which spaces
// could be the user's only to know which to put to this question.
// Elsewhere the settings are asked who is in a group with the name of who
// asks only on the Groups page (groups.go), which a session reaches and no
// connection's token does: anywhere a connection comes, that would give a
// narrowed asker its user's groups back.
func (wk *Wiki) member(p Place, user Asker) membership {
	s := wk.settingsOf(user)
	list, ok := s.membersIn(p)
	limit := p.LimitName()
	given := limit == "" || user.HasSpace(limit)
	switch {
	case !ok:
		if q := wk.listedAs(p, user); q != p {
			return wk.member(q, user)
		}
		return notIn
	case p.Kind == place.OfUser && !user.HasPrivate(), !given && p.Kind != place.OfGuide:
		return notIn
	case p.Kind == place.OfGuide && s.Users[user.Name] == nil:
		// Who is no user (a visitor, Zonewiki itself) reads the wiki's
		// guide where they read the main space, and no more.
		if wk.member(place.Everyone(), user).in() {
			return asReader
		}
		return notIn
	}
	return list.membershipIn(s, user.Name, !given && p.Kind == place.OfGuide)
}

// listedAs: the place whose list says how user is in p: for a task's
// files, to who sees the task (seesTaskFiles), the task's place
// (taskFilesOwner: an unsaved task's, its uploader's own); else p.
func (wk *Wiki) listedAs(p Place, user Asker) Place {
	if p.Kind == place.OfTask && wk.seesTaskFiles(user, p.Name) {
		return wk.OwnerPlace(wk.taskFilesOwner(p.Name))
	}
	return p
}

// membershipIn: how the list l takes in the user of that name under the
// settings s (roleIn): what member answers once the asker's limits are
// read, and for a user asked as themselves all it answers (userIn).
// readsOnly: to read alone at most (a connection without the main space,
// at the wiki's guide). A closed list (an ended space's) takes in whom
// its roles do, to read alone, its owners as who may restore it; an
// archived space's to read alone too, its owners as who manage it.
func (l memberList) membershipIn(s *Settings, name string, readsOnly bool) membership {
	role := l.roleIn(s, name)
	if readsOnly {
		role = min(role, SpaceReads)
	}
	switch m := membershipAs(role); {
	case l.closed && m.owns():
		return asEndedOwner
	case l.closed && m.in():
		return asReader
	case l.archived && m.owns():
		return asArchivedOwner
	case l.archived && m.in():
		return asReader
	default:
		return m
	}
}

// userIn: the list l, a place's (members), takes in the user of that name
// under the settings s, asked as themselves: member's answer for
// AsUser(name), who has every limit open, for a user the settings know.
// What a place's people are (PlaceSeers) and whom a watch follows to it
// (signedIn, WatchesMoved), so the two can't come apart.
func (l memberList) userIn(s *Settings, name string) bool {
	return s.Users[name] != nil && l.membershipIn(s, name, false).in()
}

// Finds: user finds what is kept at p in a list, a search or the history
// (VisiblePages, HiddenPage, CanSeePath, a search's places): who sees it
// (Sees), and for the wiki's guide, which every user reads whatever the
// main space's list says, who is in the main space too, as the guide is
// kept in its folder and its history is the main space's.
func (wk *Wiki) Finds(p Place, user Asker) bool {
	return wk.Sees(p, user) && (p.Kind != place.OfGuide || wk.Sees(place.Everyone(), user))
}

// writesGuide: user writes a guide kept at p (guideRefused): the wiki's
// guide an admin (in it as a member: its list's admins:writes; not a
// connection of theirs without the main space, which only reads it), a
// space's (the main space's, a made one's) its owners, a personal space's
// its user; no one else, and no one at a place that is no one's.
func (wk *Wiki) writesGuide(p Place, user Asker) bool {
	switch p.Kind {
	case place.OfGuide:
		return wk.member(p, user).writes()
	case place.OfUser, place.OfEveryone, place.OfSpace:
		return wk.member(p, user).owns()
	}
	return false
}

// OwnedBy: user is in the place p as an owner (member), who says who is
// in it: what managing a space asks of who isn't an admin. No one owns an
// ended space while it is ended.
func (wk *Wiki) OwnedBy(p Place, user Asker) bool { return wk.member(p, user).owns() }

// closed: p is an ended space, kept for its members to read and changed
// by no one (listOf): out of every list of an asker's spaces (SpacePlaces)
// but Ended on Spaces (EndedPlaces), until it is restored.
func (wk *Wiki) closed(p Place) bool { return wk.Settings().closedIn(p) }

// closedIn: closed under the settings s.
func (s *Settings) closedIn(p Place) bool {
	list, ok := s.membersIn(p)
	return ok && list.closed
}

// tasksClosed: under the settings s nobody sees or writes the tasks and
// lists kept at p, nor does a start file them, nor is any of its uploads
// served or written (UploadPath): p is an ended space (its
// lists close with it, and Restore brings them back), or a space whose
// file can't be read, so whether it is ended isn't known.
func (s *Settings) tasksClosed(p Place) bool {
	if p.Kind != place.OfSpace || s == nil {
		return false
	}
	k := s.spaces.space(p.Name)
	return k != nil && (k.Ended || k.Broken != "")
}

// archivedTo: user is in p, an archived space, where they read alone:
// what a write there is refused with says so (WriteRefused).
func (wk *Wiki) archivedTo(p Place, user Asker) bool {
	list, ok := wk.settingsOf(user).membersIn(p)
	return ok && list.Archived() && wk.member(p, user).in()
}

// closedTo: user is in p, an ended space, where they read alone: what a
// write there is refused with says so (WriteRefused), and Writes says no.
func (wk *Wiki) closedTo(p Place, user Asker) bool {
	list, ok := wk.settingsOf(user).membersIn(p)
	return ok && list.Closed() && wk.member(p, user).in()
}

// madePrivate: p is a made space Make private ended (Space.EndedPrivate),
// which is never restored: a refused write there offers no restore
// (WriteRefused).
func (wk *Wiki) madePrivate(p Place) bool {
	sp, there := wk.Space(p.Name)
	return p.Kind == place.OfSpace && there && sp.EndedPrivate
}

// RestoredBy: user may bring back p, an ended space, as its owners may:
// one its list as it stands takes in as an owner (asEndedOwner), whoever
// an owning group takes in now, a connection only where it reaches the
// space. An admin restores any (RestoresSpace); who changes nothing
// restores none (the caller asks ChangesNothing).
func (wk *Wiki) RestoredBy(p Place, user Asker) bool { return wk.member(p, user) == asEndedOwner }

// listPeople: the people the space name's list of these entries would
// take in (the main space's everyone as the main space's), asked as
// themselves, those of them it lets write and its owners (as placePeople
// gives a place's): for what a change to a list does before it is
// written (whom it takes the space from, whom it shows it to, whom it
// lowers to read or raises to write: roleChanges) and whom restoring an
// ended space shows it to.
func (wk *Wiki) listPeople(name string, entries []SpaceEntry) peopleOf {
	return wk.Settings().people().listed(listOf(Space{Name: name, Entries: entries}))
}

// roleChanges: of the people in a space both before (was) and after a
// change, who wrote in it and will only read it (lowered), and who only
// read it and will write in it (raised), A–Z; a viewer, who changes
// nothing whatever the list says, is neither.
func (wk *Wiki) roleChanges(was, after peopleOf) (lowered, raised []string) {
	s := wk.Settings()
	for _, name := range was.In() {
		_, stays := slices.BinarySearch(after.In(), name)
		_, wrote := slices.BinarySearch(was.Writers(), name)
		_, writes := slices.BinarySearch(after.Writers(), name)
		switch {
		case !stays || wrote == writes || wk.IsViewer(s, name):
		case writes:
			raised = append(raised, name)
		default:
			lowered = append(lowered, name)
		}
	}
	return lowered, raised
}

// readByNoOne: no one reads what is kept at p: its list takes in no one
// (members): no one's (spaces/~/name of a removed user, a folder that is no
// space's), a made space without a file. A move's links aren't written
// there (linksInto), though such a place is within a main space with
// everyone in it (Within).
func (s *Settings) readByNoOne(p Place) bool {
	list, ok := s.membersIn(p)
	return ok && !list.main && len(list.entries) == 0
}

// reachesLess: mover, a connection, sees fewer places than its user does
// (asked as themselves: userIn): it wasn't given their personal space,
// the main space or one of their made spaces (member). A move's links
// then follow only into the places it sees (linksInto).
func (wk *Wiki) reachesLess(mover Asker) bool {
	s := wk.Settings()
	if s.Users[mover.Name] == nil {
		return false
	}
	places := []Place{{Kind: place.OfUser, Name: mover.Name}, place.Everyone()}
	for _, name := range s.Spaces().spacesNaming(mover.Name, s.GroupsOf(mover.Name), true, s.IsAdmin(mover.Name)) {
		places = append(places, spacePlace(name))
	}
	return slices.ContainsFunc(places, func(p Place) bool {
		list, ok := wk.members(p)
		return ok && list.userIn(s, mover.Name) && !wk.member(p, mover).in()
	})
}

// Own: it is user's own, and theirs alone.
func (wk *Wiki) Own(p Place, user Asker) bool {
	return p.Kind == place.OfUser && wk.member(p, user).in()
}

// Sees: user sees what is kept there: who is in the place (member):
// whoever the main space's list takes in what is the main space's (a
// visitor while its everyone is in it), a user their own, whoever a made
// space's list takes in what is the space's (an admin it doesn't take in
// doesn't, as an admin sees no private page; nor a visitor, who is in no
// made space).
func (wk *Wiki) Sees(p Place, user Asker) bool { return wk.member(p, user).in() }

// inSpace: the made space of that name is user's: its list takes them in,
// and an asker that was given only some of its user's spaces was given
// this one (member).
func (wk *Wiki) inSpace(user Asker, group string) bool {
	return wk.member(spacePlace(group), user).in()
}

// SpacePlaces: the made spaces' places user is in (member), A–Z by the
// name: for what lists them or their folders. The lists' lookups name the
// spaces to ask about (spacesNaming: those naming the user, one of their
// groups, everyone or admins), and member says which of them are this
// asker's: no space is walked. An ended space is none of them (closed):
// it is listed under Ended on Spaces alone (EndedPlaces).
func (wk *Wiki) SpacePlaces(user Asker) []Place { return wk.spacePlaces(user, false) }

// EndedPlaces: the ended spaces' places user is in, to read alone, A–Z by
// the name: Ended on Spaces.
func (wk *Wiki) EndedPlaces(user Asker) []Place { return wk.spacePlaces(user, true) }

// spacePlaces: the made spaces' places user is in that are ended (closed)
// or not, A–Z by the name (SpacePlaces, EndedPlaces).
func (wk *Wiki) spacePlaces(user Asker, closed bool) []Place {
	return wk.spacePlacesIn(wk.Settings(), user, closed)
}

// spacePlacesIn: spacePlaces under the settings s, which the task store
// asks under the request's own (taskSpaces).
func (wk *Wiki) spacePlacesIn(s *Settings, user Asker, closed bool) []Place {
	var out []Place
	for _, name := range s.Spaces().spacesNaming(user.Name, s.GroupsOf(user.Name), s.Users[user.Name] != nil, s.IsAdmin(user.Name)) {
		if p := spacePlace(name); s.closedIn(p) == closed && wk.member(p, user).in() {
			out = append(out, p)
		}
	}
	return out
}

// SpacesFor: the made spaces whose places are user's (SpacePlaces), by
// their names, A–Z: for what offers or shows them by name (a form's
// choices, a menu, a connection's spaces), as outside the access code a
// place isn't asked whose it is.
func (wk *Wiki) SpacesFor(user Asker) []string {
	var out []string
	for _, p := range wk.SpacePlaces(user) {
		out = append(out, p.Name)
	}
	return out
}

// MemberNames: the names a member list's field completes (MemberChoices).
type MemberNames struct {
	Users  []string // the users a task can be assigned to (AssignableUsers), an admin's every user an entry may name
	Groups []string // the asker's groups, an admin's every group
	All    bool     // Users and Groups are all an entry may name (an admin's), so a name not among them is none
}

// MemberChoices: what Spaces offers rq's asker to complete in a member list
// (docs/spec/users.md, Making and managing a space): every user the task
// app's @ offers them (AssignableUsers), and the groups they are in; an
// admin every user and group an entry may name, as the admin page shows
// them. A user or group not offered is typed by hand. Nothing in sharing mode, to who may not make a space
// (MayMakeSpace: a viewer, a visitor, a wiki without users), or where the
// settings can't be had.
func (wk *Wiki) MemberChoices(rq *Req) MemberNames {
	s := wk.Settings()
	if rq.Sharing || s == nil || s.Users == nil || !wk.MayMakeSpace(rq.User) {
		return MemberNames{}
	}
	if s.IsAdmin(rq.User.Name) {
		return MemberNames{entryUsers(s), KnownGroups(s), true}
	}
	return MemberNames{s.AssignableUsers(), s.GroupsOf(rq.User.Name), false}
}

// MenuSpaces: SpacesFor but the archived spaces, which are under Archived
// on Spaces alone: what the Spaces menu offers. Their pages are still
// searched, listed and linked to for their members.
func (wk *Wiki) MenuSpaces(user Asker) []string {
	var out []string
	for _, p := range wk.SpacePlaces(user) {
		if list, _ := wk.members(p); !list.Archived() {
			out = append(out, p.Name)
		}
	}
	return out
}

// PrivatePlaces: the private spaces' places of user, the personal space
// first (it is the one every user has, where notes and private tasks are
// kept), the others after it: what the Private module holds, for what
// offers or shows them (Move folder…, Share…, the switcher). None where
// Private isn't there for user (no users, a visitor, a connection not
// given it: hasPrivate). The others are those the space book has a file
// of (PrivateSpaces, A–Z by title), each its folder's place as PlaceOf
// finds it (PlaceAt), so a book that can't be read leaves the personal
// space alone.
func (wk *Wiki) PrivatePlaces(user Asker) []Place {
	if !wk.hasPrivate(user) {
		return nil
	}
	out := []Place{{Kind: place.OfUser, Name: user.Name}}
	for _, sp := range wk.PrivateSpaces(user) {
		if p, ok := wk.PlaceAt(place.UserFolder(user.Name) + "/" + sp.Name); ok {
			out = append(out, p)
		}
	}
	return out
}

// SpacesWritten: where user writes, for what offers places to put or move
// something in (a form's For, a list's Who sees it…): whether the main
// space, and the made spaces of SpacesFor they write in (Writes),
// by their names; never one they read alone, whose writes are refused.
func (wk *Wiki) SpacesWritten(user Asker) (main bool, made []string) {
	for _, p := range wk.SpacePlaces(user) {
		if wk.Writes(p, user) {
			made = append(made, p.Name)
		}
	}
	m := place.Everyone()
	return wk.Sees(m, user) && wk.Writes(m, user), made
}

// FolderTarget: a space the folder view's Move folder… offers: its folder
// ("" the main space's) and its title, as Share… says it.
type FolderTarget struct{ Folder, Title string }

// FolderTargets: the spaces Move folder… offers user (docs/spec/navigation.md,
// The folder view): those they write in, as Share… offers them (the main
// space, the made spaces they are in, their private ones), the folder's
// own among them. Offering asks nothing more: the move (MoveFolderOp)
// judges each page where it is and where it lands.
func (wk *Wiki) FolderTargets(user Asker) []FolderTarget {
	var places []Place
	if main, _ := wk.SpacesWritten(user); main {
		places = append(places, place.Everyone())
	}
	places = append(places, wk.SpacePlaces(user)...)
	places = append(places, wk.PrivatePlaces(user)...)
	var out []FolderTarget
	for _, p := range places {
		if wk.MayMakePageIn(user, p.Folder()) {
			out = append(out, FolderTarget{p.Folder(), wk.offeredTitle(p)})
		}
	}
	return out
}

// taskSpaces: the made spaces whose lists and tasks user reads and writes
// (the task store's Groups): those whose places are theirs (SpacesFor),
// under the settings user is asked under (settingsOf: a space made earlier
// in the request is among them); for Zonewiki itself (taskfiles.Everyone)
// every space there is a file of and every group the settings name, whose
// folder may hold a list that no one sees (its words are still hidden from
// everyone: HideNames); none without users.
func (wk *Wiki) taskSpaces(user Asker) []string {
	s := wk.settingsOf(user)
	if s.Users == nil {
		return nil
	}
	if user.Name == taskfiles.Everyone.Name {
		all := append(s.Spaces().names(), KnownGroups(s)...)
		slices.Sort(all)
		return slices.Compact(all)
	}
	var out []string
	for _, p := range wk.spacePlacesIn(s, user, false) {
		out = append(out, p.Name)
	}
	return out
}

// taskPrivateSpaces: the private spaces whose lists and tasks user reads
// and writes (the task store's Spaces): those whose file is there
// and read under the settings user is asked under (settingsOf), while they
// have their Private (hasPrivate: none to a connection not given it, a
// visitor, Zonewiki itself).
func (wk *Wiki) taskPrivateSpaces(user Asker) []string {
	if !wk.hasPrivate(user) {
		return nil
	}
	return wk.settingsOf(user).Spaces().privateNames(user.Name)
}

// everyPrivateSpace: the private spaces of the user name whose file is
// there and read, for Zonewiki itself (the task store's EveryOwner).
func (wk *Wiki) everyPrivateSpace(name string) []string {
	return wk.Settings().Spaces().privateNames(name)
}

// Theirs: p is a user's or a group's place that user sees: their own
// folder, or one of a group they are in (not the shared wiki, which is
// everyone's, nor a place that is no one's). Where an upload of theirs is
// kept with its page, and which uploads they are served.
func (wk *Wiki) Theirs(p Place, user Asker) bool {
	return (p.Kind == place.OfUser || p.Kind == place.OfSpace) && wk.member(p, user).in()
}

// PlaceSeers: the people of the place p: the users who are in it (member,
// each asked as themselves) and can sign in, A–Z. What asks for all of a
// place's people asks here: losers, ListMembers, who sees a place in words
// (PlaceWho), who can be told of a page (MentionableOn), who a share
// reaches (ShareTargets). A copy of placePeople's, the caller's to change.
func (wk *Wiki) PlaceSeers(p Place) []string {
	return slices.Clone(wk.placePeople(wk.Settings(), p).In())
}

// placePeople: the people of the place p under the settings s (PlaceSeers),
// those of them who write there and its owners: worked out once for these
// settings (Settings.people), shared, never changed. A task's files, which
// have no list (who sees the task, whom the task store says), are worked
// out on every call.
func (wk *Wiki) placePeople(s *Settings, p Place) peopleOf {
	list, ok := s.membersIn(p)
	if !ok {
		return peopleWhere(s, func(user Asker) bool { return wk.Sees(p, user) }, func(user Asker) bool { return wk.Writes(p, user) })
	}
	return s.people().place(p, list)
}

// writesIn: the user of that name is among the people of p who write there
// (placePeople), as its tasks are given: what asks whether a task can be
// given to someone, or still is theirs (applyAssignee, AssigneeGone).
func (wk *Wiki) writesIn(s *Settings, p Place, name string) bool {
	_, in := slices.BinarySearch(wk.placePeople(s, p).Writers(), name)
	return in
}

// usersWhere: the users of the settings s who can sign in (not disabled)
// of whom in says yes, each asked as themselves, A–Z: of a place without a
// member list, who is in it and who writes there (placePeople: a task's
// files).
func usersWhere(s *Settings, in func(user Asker) bool) []string {
	return s.people().where(func(name string) bool { return in(AsUser(name)) })
}

// peopleWhere: the people of a place without a member list under the
// settings s (placePeople): the users who can sign in of whom sees says
// yes, and those of them of whom writes does, each asked as themselves,
// A–Z, worked out on every call.
func peopleWhere(s *Settings, sees, writes func(user Asker) bool) peopleOf {
	return peopleOf{in: usersWhere(s, sees), writers: usersWhere(s, writes)}
}

// settingsPeople: who is in what under one set of settings, worked out
// from them once and kept on them (Settings.people): the users who can
// sign in, A–Z; each group's people (MemberOf); and each place's people,
// writers and owners (placePeople), each the first time it is asked. Nothing here
// is read from anywhere but the settings it was made of, the spaces' files
// as they read them (Settings.spaces) included, and the settings are never
// changed once made: a reload, a change of a space's file, a user disabled
// are new settings, with nothing worked out yet. So none of it can say
// what the settings it is asked with don't (madeOf). Where a member list
// can't be read its place takes in no one (listOf), so its people are
// none here too.
type settingsPeople struct {
	of     *Settings           // the settings it was made of
	spaces *spaceBook          // their spaces' files, as they were then
	users  map[string]*User    // their users, as they were then
	partOf map[string][]string // their groups of groups (JoinGroups), as they were then
	count  int                 // how many users they had then
	live   []string            // the users who can sign in (not disabled), A–Z
	groups map[string][]string // each group's people (GroupsOf), A–Z

	mu     sync.Mutex
	places map[Place]peopleOf // each place the settings know asked about so far (placePeople, kept)
}

// peopleOf: a place's people (in), those of them whose role there writes
// (writers: members and owners, not who reads alone; an ended space's as
// its roles say, so its tasks stay whose they were) and those it takes in
// as owners (owners), A–Z, as placePeople gives them: shared, never changed.
type peopleOf struct {
	in, writers, owners []string
}

// In: the place's people, A–Z: shared, read, never changed.
func (o peopleOf) In() []string { return o.in }

// Writers: those of the place's people whose role there writes, A–Z:
// shared, read, never changed.
func (o peopleOf) Writers() []string { return o.writers }

// Owners: those of the place's people it takes in as owners, A–Z: shared,
// read, never changed.
func (o peopleOf) Owners() []string { return o.owners }

// peopleMemo: where the settings keep their settingsPeople, made with them
// (LoadSettings) and anew for a copy that changes them (WithSpaceBook,
// WithUsers); settings made without one work it out on every call.
type peopleMemo struct {
	mu    sync.Mutex
	facts *settingsPeople
}

// people: the settings' settingsPeople, made the first time it is asked
// for and kept (peopleMemo); made anew where what is kept wasn't made of
// these settings as they are now (madeOf: settings copied with the memo of
// another, or a test's that changed the users or groups in place).
func (s *Settings) people() *settingsPeople {
	if s.memo == nil {
		return newSettingsPeople(s)
	}
	s.memo.mu.Lock()
	defer s.memo.mu.Unlock()
	if f := s.memo.facts; f != nil && f.madeOf(s) {
		return f
	}
	s.memo.facts = newSettingsPeople(s)
	return s.memo.facts
}

// newSettingsPeople: what settingsPeople works out of s at once: the users
// who can sign in, and each group's people.
func newSettingsPeople(s *Settings) *settingsPeople {
	f := &settingsPeople{of: s, spaces: s.spaces, users: s.Users, partOf: s.partOf, count: len(s.Users),
		groups: map[string][]string{}, places: map[Place]peopleOf{}}
	for _, name := range slices.Sorted(maps.Keys(s.Users)) {
		if s.Users[name].Disabled {
			continue
		}
		f.live = append(f.live, name)
		for _, g := range s.GroupsOf(name) {
			f.groups[g] = append(f.groups[g], name)
		}
	}
	return f
}

// madeOf: f was made of s as s is: the same settings, with the same spaces'
// files, users and groups of groups.
func (f *settingsPeople) madeOf(s *Settings) bool {
	return f.of == s && f.spaces == s.spaces && f.count == len(s.Users) && sameMap(f.users, s.Users) && sameMap(f.partOf, s.partOf)
}

// sameMap: a and b are one map (or both nil).
func sameMap[V any](a, b map[string]V) bool {
	return reflect.ValueOf(a).UnsafePointer() == reflect.ValueOf(b).UnsafePointer()
}

// where: the users who can sign in of whom in says yes, A–Z.
func (f *settingsPeople) where(in func(name string) bool) []string {
	var out []string
	for _, name := range f.live {
		if in(name) {
			out = append(out, name)
		}
	}
	return out
}

// place: the people of p, whose member list is list (p.membersIn(f.of)):
// the users who can sign in whom the list takes in, asked as themselves
// (userIn), those of them its roles let write and those it takes in as
// owners; worked out the first time p is asked about. Kept only for a place the settings know (kept), so what
// is kept can't grow with the names asked about.
func (f *settingsPeople) place(p Place, list memberList) peopleOf {
	f.mu.Lock()
	got, ok := f.places[p]
	f.mu.Unlock()
	if ok {
		return got
	}
	got = f.listed(list)
	if !f.kept(p) {
		return got
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if kept, ok := f.places[p]; ok {
		return kept
	}
	f.places[p] = got
	return got
}

// listed: the people a member list takes in (the users who can sign in,
// asked as themselves: userIn), those of them its roles let write and
// those it takes in as owners, A–Z, worked out on every call: a place's
// (place, which keeps them) or a list not written yet (listPeople).
func (f *settingsPeople) listed(list memberList) (got peopleOf) {
	got.in = f.where(func(name string) bool { return list.userIn(f.of, name) })
	for _, name := range got.in {
		if membershipAs(list.roleIn(f.of, name)).writes() {
			got.writers = append(got.writers, name)
		}
		if list.membershipIn(f.of, name, false).owns() {
			got.owners = append(got.owners, name)
		}
	}
	return got
}

// kept: p is a place the settings know, whose people are kept: the main
// space, the wiki's guide, a user's own, a space there is a file of.
func (f *settingsPeople) kept(p Place) bool {
	switch p.Kind {
	case place.OfEveryone, place.OfGuide:
		return true
	case place.OfUser:
		return f.of.Users[p.Name] != nil && (p.Space == "" || f.spaces.privateSpace(p.Name, p.Space))
	case place.OfSpace:
		return f.spaces.space(p.Name) != nil
	}
	return false
}

// losers: who sees what is kept at from and wouldn't at to: the people of
// from (PlaceSeers) who are not in to, each asked as themselves, so not
// among the people of to; A–Z, none as nil.
func (wk *Wiki) losers(from, to Place) []string {
	s := wk.Settings()
	there := wk.placePeople(s, to).In()
	var out []string
	for _, name := range wk.placePeople(s, from).In() {
		if _, in := slices.BinarySearch(there, name); !in {
			out = append(out, name)
		}
	}
	return out
}

// seersAmong: those of names (A–Z) who are among the people of the place
// p (placePeople), A–Z: by the shorter of the two, each looked up in the
// other.
func (wk *Wiki) seersAmong(s *Settings, p Place, names []string) []string {
	seers := wk.placePeople(s, p).In()
	walk, in := names, seers
	if len(seers) < len(names) {
		walk, in = seers, names
	}
	var out []string
	for _, name := range walk {
		if _, ok := slices.BinarySearch(in, name); ok {
			out = append(out, name)
		}
	}
	return out
}

// readersAmong: those of names (any order, "" for none) who are among
// the people of the place p and don't write there (placePeople: who
// reads alone), A–Z, each once: whose tasks a move to p takes from them,
// as its tasks are given only to who writes there (writesIn).
func (wk *Wiki) readersAmong(s *Settings, p Place, names []string) []string {
	people := wk.placePeople(s, p)
	var out []string
	for _, name := range names {
		_, in := slices.BinarySearch(people.In(), name)
		_, writes := slices.BinarySearch(people.Writers(), name)
		if in && !writes && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// Within: everyone who sees what is kept at p sees what is kept at q too:
// q is the same place or a wider one. What a link's mark asks (does every
// reader of this page see its target), and a move (does it take the page
// from anyone). Between groups it goes by how they are made, not by who
// happens to be in them: a space of @dev is within one of @product while
// product includes dev, and the spaces of two groups of the same people
// are two. So it is not member's question, which is about one asker now:
// within is about every reader a place has or comes to have. Only a user's
// place has one reader for good, and it is within a made space while that
// space's list takes the user in by name, by a group they are in, as an
// admin or as a user at all (the settings' facts about the person, whatever
// a connection of theirs was given).
//
// It is asked of the member lists (members): every entry of p's is covered
// by an entry of q's (covers), whatever their roles. The main space's
// everyone takes in every asker, a visitor and Zonewiki itself too, so
// every place, no one's and a task's files too, is within a main space
// with everyone in it (and without users, everything is); a made space's
// everyone is every user, which is less, so such a main space is within
// no made space. Short of that, an empty list (no one's, a space without a
// file or with one that can't be read) is within no place, as a list that
// is no list (a task's files) is, and no place is within either: a move
// out of no one's is to more people only when it is to a list with
// everyone. But the main space and a made space are each within
// themselves, whatever their lists.
func (wk *Wiki) Within(p, q Place) bool { return wk.Settings().withinIn(p, q) }

// withinIn: Within under the settings s, which a move asks of its mover's
// (settingsOf: Share…'s, with the made space it moves into).
func (s *Settings) withinIn(p, q Place) bool {
	outer, _ := s.membersIn(q)
	if slices.ContainsFunc(outer.entries, func(o memberEntry) bool { return o.who == anyone }) {
		return true
	}
	if p == q && (p.Kind == place.OfSpace || p.Kind == place.OfEveryone) {
		return true // a move inside a space's folder takes the page from no one, whatever its list says
	}
	inner, ok := s.membersIn(p)
	if !ok || len(inner.entries) == 0 {
		return false
	}
	for _, e := range inner.entries {
		if !slices.ContainsFunc(outer.entries, func(o memberEntry) bool { return o.covers(s, e) }) {
			return false
		}
	}
	return true
}

// covers: whoever the entry inner takes in, now or whoever joins, e takes
// in too: everyone (the main space's) covers every entry; every user (a made
// space's everyone) every entry but everyone's, which takes in visitors
// and Zonewiki itself; the admins themselves and a user while that user is
// an admin (IsAdmin); a group itself, the groups it is made of (groupIn)
// and a user while that user is in it (MemberOf); a user only themselves;
// an entry of no kind (the zero value) nothing, and only everyone covers
// it.
func (e memberEntry) covers(s *Settings, inner memberEntry) bool {
	switch e.who {
	case anyone:
		return true
	case everyUser:
		return slices.Contains([]entryKind{aUser, aGroup, everyUser, theAdmins}, inner.who)
	case theAdmins:
		return inner.who == theAdmins || inner.who == aUser && s.IsAdmin(inner.name)
	case aUser:
		return inner.who == aUser && inner.name == e.name
	case aGroup:
		switch inner.who {
		case aGroup:
			return inner.name == e.name || s.groupIn(inner.name, e.name)
		case aUser:
			return s.MemberOf(inner.name, e.name)
		}
	}
	return false
}

// ListMembers: the users who see a group's list l, A–Z: the people of the
// list's place (PlaceSeers), the group's members; none for any other list
// (a shared one is everyone's, a private one its user's alone). Its tasks
// are given to those of them who write there (WritersSaid).
func (wk *Wiki) ListMembers(l ListInfo) []string {
	if l.Group() == "" {
		return nil
	}
	return wk.PlaceSeers(wk.OwnerPlace(l.Owner))
}

// WritersOf: who writes in a space, said by the smaller of two sets of its
// people: those who write there (Readers false), or those who read there
// alone (Readers true), so it doesn't grow with all who see it either way.
type WritersOf struct {
	Names   []string `json:"names"`
	Readers bool     `json:"readers,omitempty"`
}

// WritersSaid: for each space user is in (the main space by "main", a made
// one by its name, an ended one too: its tasks stay whose its roles say)
// where some of its people read alone, who writes there
// (WritersOf): who its tasks can be given to (writesIn), for the browser's
// menus and its rule of whose a task is (TasksCore.assigneeGone). A space
// where all who see it write is left out.
func (wk *Wiki) WritersSaid(user Asker) map[string]WritersOf {
	s := wk.Settings()
	places := append(wk.SpacePlaces(user), wk.EndedPlaces(user)...)
	if wk.Sees(place.Everyone(), user) {
		places = append(places, place.Everyone())
	}
	out := map[string]WritersOf{}
	for _, p := range places {
		people := wk.placePeople(s, p)
		if len(people.Writers()) == len(people.In()) {
			continue
		}
		var readers []string
		for _, name := range people.In() {
			if _, writes := slices.BinarySearch(people.Writers(), name); !writes {
				readers = append(readers, name)
			}
		}
		w := WritersOf{Names: append([]string{}, people.Writers()...)} // [], never null
		if len(readers) < len(people.Writers()) {
			w = WritersOf{Names: readers, Readers: true}
		}
		out[cmp.Or(p.Name, addressMain)] = w
	}
	return out
}

// PrivateFolder: user's private folder ("spaces/~/alice", UserFolder of
// their name), "" without users (or for Zonewiki itself, which has no
// user, and for a visitor).
func (wk *Wiki) PrivateFolder(user Asker) string {
	if wk.Settings().Users == nil || user.Name == "" || user.Name == Visitor {
		return ""
	}
	return place.UserFolder(user.Name)
}

// LacksPrivate: user is a user of this wiki whose private place isn't there
// for it (an assistant's connection that wasn't given it). Not the same as
// a wiki without users, where nothing is private and PrivateFolder is "":
// here the Inbox, the notes and the private lists are, and aren't its.
func (wk *Wiki) LacksPrivate(user Asker) bool {
	return wk.PrivateFolder(user) != "" && !wk.Own(Place{Kind: place.OfUser, Name: user.Name}, user)
}

// hasPrivate: user has a private place (PrivateFolder) and it is there for
// them (Own): whose private pages, notes, lists and tasks are read
// and made (the task store's Private, a user's own registry of lists).
func (wk *Wiki) hasPrivate(user Asker) bool {
	return wk.PrivateFolder(user) != "" && wk.Own(Place{Kind: place.OfUser, Name: user.Name}, user)
}

// StraySpaces: what lies in spaces/ outside the users' folders that no one
// sees, for a warning at start: the folder of a made space whose list
// takes in no one (no file of it, one that can't be read, a group nobody
// is in), a folder no space can be named as, a page put in spaces/ itself
// (a user's folder of no user is StrayPrivate's).
func (wk *Wiki) StraySpaces() []string {
	if wk.Settings().Users == nil {
		return nil
	}
	entries, _ := os.ReadDir(filepath.Join(wk.Cfg.Data, place.SpacesFolder()))
	var stray []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") || !place.InSpaceFolder(place.SpaceFolder(e.Name())) {
			continue
		}
		if !e.IsDir() || len(wk.PlaceSeers(wk.PlaceOf(place.SpaceFolder(e.Name())+"/x"))) == 0 {
			stray = append(stray, place.SpaceFolder(e.Name()))
		}
	}
	return stray
}

// seenAtUpgrade: user sees what is kept in p, as the upgrade to spaces
// judges it when it names the task lists by their addresses
// (upgrade_listnames.go): who reads it once the move is made. The spaces' files
// the move writes may not be there yet (its dry run): a space without
// one is judged by the list the move writes into it, the main space's
// first list (mainFirstList: no disabled user) and a group's space its
// group's people and its owners (groupEntries), so the dry run counts the
// readers the start counts.
func (wk *Wiki) seenAtUpgrade(p Place, user string) bool {
	s := wk.Settings()
	switch {
	case p.Kind == place.OfEveryone && !wk.mainSpaceFileThere():
		return listOf(Space{Name: place.MainSpaceFile, Entries: mainFirstList}).userIn(s, user)
	case p.Kind == place.OfSpace && !Exists(wk.StatePath(spaceFilesDir, p.Name)):
		return listOf(Space{Name: p.Name, Entries: groupEntries(s, p.Name, func(string, ...any) {})}).userIn(s, user)
	}
	return wk.Sees(p, AsUser(user))
}

// seenBeforeUpgrade: user saw what is kept in p before the upgrade to
// spaces, by the rule then, whatever the spaces' files the move writes
// take in (upgrade_listnames.go): the shared wiki every user who can sign in, a
// group's folder who is in the group (MemberOf), not its owner who isn't,
// and a private folder its user.
func (wk *Wiki) seenBeforeUpgrade(p Place, user string) bool {
	s := wk.Settings()
	switch p.Kind {
	case place.OfEveryone:
		u := s.Users[user]
		return u != nil && !u.Disabled
	case place.OfSpace:
		return s.MemberOf(user, p.Name)
	case place.OfUser:
		return p.Name == user
	}
	return false
}
