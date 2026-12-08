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
	"os"
	"path/filepath"
	"slices"
	"strings"
	askerpkg "zonewiki/internal/asker"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasksyntax"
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
	if user.Name == store.Visitor || !place.TaskFolderRE.MatchString(id) {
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

// members: the place's member list: the main space's what its file says
// (none without a file, or with one that can't be read; without users
// [everyone], every asker, worked out from the place), a user's [that
// user, who owns], the wiki's guide's [every user reads, admins write]
// (fixed, as a personal space's is), a made space's what its file says (none without a
// file, or with one that can't be read), no one's (and a place of a kind
// it doesn't know) the empty list. ok false for a task's files, which have
// no list of their own: who sees the task is in them (seesTaskFiles).
func (wk *Wiki) members(p Place) (list memberList, ok bool) { return wk.Settings().MembersIn(p) }

// member: how user is in the place p, the one question about who is in a
// place, answered from the place's member list (members): the highest role
// of the entries that take them in (RoleIn, takesIn), so in the main space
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
	list, ok := s.MembersIn(p)
	limit := p.LimitName()
	given := limit == "" || user.HasSpace(limit)
	switch {
	case !ok:
		if q := wk.listedAs(p, user); q != p {
			return wk.member(q, user)
		}
		return people.NotIn
	case p.Kind == place.OfUser && !user.HasPrivate(), !given && p.Kind != place.OfGuide:
		return people.NotIn
	case p.Kind == place.OfGuide && s.Users[user.Name] == nil:
		// Who is no user (a visitor, Zonewiki itself) reads the wiki's
		// guide where they read the main space, and no more.
		if wk.member(place.Everyone(), user).In() {
			return people.AsReader
		}
		return people.NotIn
	}
	return list.MembershipIn(s, user.Name, !given && p.Kind == place.OfGuide)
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
		return wk.member(p, user).Writes()
	case place.OfUser, place.OfEveryone, place.OfSpace:
		return wk.member(p, user).Owns()
	}
	return false
}

// OwnedBy: user is in the place p as an owner (member), who says who is
// in it: what managing a space asks of who isn't an admin. No one owns an
// ended space while it is ended.
func (wk *Wiki) OwnedBy(p Place, user Asker) bool { return wk.member(p, user).Owns() }

// closed: p is an ended space, kept for its members to read and changed
// by no one (ListOf): out of every list of an asker's spaces (SpacePlaces)
// but Ended on Spaces (EndedPlaces), until it is restored.
func (wk *Wiki) closed(p Place) bool { return wk.Settings().ClosedIn(p) }

// archivedTo: user is in p, an archived space, where they read alone:
// what a write there is refused with says so (WriteRefused).
func (wk *Wiki) archivedTo(p Place, user Asker) bool {
	list, ok := wk.settingsOf(user).MembersIn(p)
	return ok && list.Archived() && wk.member(p, user).In()
}

// closedTo: user is in p, an ended space, where they read alone: what a
// write there is refused with says so (WriteRefused), and Writes says no.
func (wk *Wiki) closedTo(p Place, user Asker) bool {
	list, ok := wk.settingsOf(user).MembersIn(p)
	return ok && list.Closed() && wk.member(p, user).In()
}

// madePrivate: p is a made space Make private ended (Space.EndedPrivate),
// which is never restored: a refused write there offers no restore
// (WriteRefused).
func (wk *Wiki) madePrivate(p Place) bool {
	sp, there := wk.Space(p.Name)
	return p.Kind == place.OfSpace && there && sp.EndedPrivate
}

// RestoredBy: user may bring back p, an ended space, as its owners may:
// one its list as it stands takes in as an owner (AsEndedOwner), whoever
// an owning group takes in now, a connection only where it reaches the
// space. An admin restores any (RestoresSpace); who changes nothing
// restores none (the caller asks ChangesNothing).
func (wk *Wiki) RestoredBy(p Place, user Asker) bool {
	return wk.member(p, user) == people.AsEndedOwner
}

// listPeople: the people the space name's list of these entries would
// take in (the main space's everyone as the main space's), asked as
// themselves, those of them it lets write and its owners (as placePeople
// gives a place's): for what a change to a list does before it is
// written (whom it takes the space from, whom it shows it to, whom it
// lowers to read or raises to write: roleChanges) and whom restoring an
// ended space shows it to.
func (wk *Wiki) listPeople(name string, entries []SpaceEntry) peopleOf {
	return wk.Settings().People().Listed(people.ListOf(Space{Name: name, Entries: entries}))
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

// reachesLess: mover, a connection, sees fewer places than its user does
// (asked as themselves: UserIn): it wasn't given their personal space,
// the main space or one of their made spaces (member). A move's links
// then follow only into the places it sees (linksInto).
func (wk *Wiki) reachesLess(mover Asker) bool {
	s := wk.Settings()
	if s.Users[mover.Name] == nil {
		return false
	}
	places := []Place{{Kind: place.OfUser, Name: mover.Name}, place.Everyone()}
	for _, name := range s.Spaces().SpacesNaming(mover.Name, s.GroupsOf(mover.Name), true, s.IsAdmin(mover.Name)) {
		places = append(places, spacePlace(name))
	}
	return slices.ContainsFunc(places, func(p Place) bool {
		list, ok := wk.members(p)
		return ok && list.UserIn(s, mover.Name) && !wk.member(p, mover).In()
	})
}

// Own: it is user's own, and theirs alone.
func (wk *Wiki) Own(p Place, user Asker) bool {
	return p.Kind == place.OfUser && wk.member(p, user).In()
}

// Sees: user sees what is kept there: who is in the place (member):
// whoever the main space's list takes in what is the main space's (a
// visitor while its everyone is in it), a user their own, whoever a made
// space's list takes in what is the space's (an admin it doesn't take in
// doesn't, as an admin sees no private page; nor a visitor, who is in no
// made space).
func (wk *Wiki) Sees(p Place, user Asker) bool { return wk.member(p, user).In() }

// inSpace: the made space of that name is user's: its list takes them in,
// and an asker that was given only some of its user's spaces was given
// this one (member).
func (wk *Wiki) inSpace(user Asker, group string) bool {
	return wk.member(spacePlace(group), user).In()
}

// SpacePlaces: the made spaces' places user is in (member), A–Z by the
// name: for what lists them or their folders. The lists' lookups name the
// spaces to ask about (SpacesNaming: those naming the user, one of their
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
	for _, name := range s.Spaces().SpacesNaming(user.Name, s.GroupsOf(user.Name), s.Users[user.Name] != nil, s.IsAdmin(user.Name)) {
		if p := spacePlace(name); s.ClosedIn(p) == closed && wk.member(p, user).In() {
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
		all := append(s.Spaces().Names(), KnownGroups(s)...)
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
	return wk.settingsOf(user).Spaces().PrivateNames(user.Name)
}

// everyPrivateSpace: the private spaces of the user name whose file is
// there and read, for Zonewiki itself (the task store's EveryOwner).
func (wk *Wiki) everyPrivateSpace(name string) []string {
	return wk.Settings().Spaces().PrivateNames(name)
}

// Theirs: p is a user's or a group's place that user sees: their own
// folder, or one of a group they are in (not the shared wiki, which is
// everyone's, nor a place that is no one's). Where an upload of theirs is
// kept with its page, and which uploads they are served.
func (wk *Wiki) Theirs(p Place, user Asker) bool {
	return (p.Kind == place.OfUser || p.Kind == place.OfSpace) && wk.member(p, user).In()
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
	list, ok := s.MembersIn(p)
	if !ok {
		return people.PeopleWhere(s, func(user Asker) bool { return wk.Sees(p, user) }, func(user Asker) bool { return wk.Writes(p, user) })
	}
	return s.People().Place(p, list)
}

// writesIn: the user of that name is among the people of p who write there
// (placePeople), as its tasks are given: what asks whether a task can be
// given to someone, or still is theirs (applyAssignee, AssigneeGone).
func (wk *Wiki) writesIn(s *Settings, p Place, name string) bool {
	_, in := slices.BinarySearch(wk.placePeople(s, p).Writers(), name)
	return in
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
	them := wk.placePeople(s, p)
	var out []string
	for _, name := range names {
		_, in := slices.BinarySearch(them.In(), name)
		_, writes := slices.BinarySearch(them.Writers(), name)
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
func (wk *Wiki) Within(p, q Place) bool { return wk.Settings().WithinIn(p, q) }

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
		them := wk.placePeople(s, p)
		if len(them.Writers()) == len(them.In()) {
			continue
		}
		var readers []string
		for _, name := range them.In() {
			if _, writes := slices.BinarySearch(them.Writers(), name); !writes {
				readers = append(readers, name)
			}
		}
		w := WritersOf{Names: append([]string{}, them.Writers()...)} // [], never null
		if len(readers) < len(them.Writers()) {
			w = WritersOf{Names: readers, Readers: true}
		}
		out[cmp.Or(p.Name, tasksyntax.AddressMain)] = w
	}
	return out
}

// PrivateFolder: user's private folder ("spaces/~/alice", UserFolder of
// their name), "" without users (or for Zonewiki itself, which has no
// user, and for a visitor).
func (wk *Wiki) PrivateFolder(user Asker) string {
	if wk.Settings().Users == nil || user.Name == "" || user.Name == store.Visitor {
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
// first list (MainFirstList: no disabled user) and a group's space its
// group's people and its owners (groupEntries), so the dry run counts the
// readers the start counts.
func (wk *Wiki) seenAtUpgrade(p Place, user string) bool {
	s := wk.Settings()
	switch {
	case p.Kind == place.OfEveryone && !wk.mainSpaceFileThere():
		return people.ListOf(Space{Name: place.MainSpaceFile, Entries: people.MainFirstList()}).UserIn(s, user)
	case p.Kind == place.OfSpace && !pagefiles.Exists(wk.StatePath(people.SpaceFilesDir, p.Name)):
		return people.ListOf(Space{Name: p.Name, Entries: groupEntries(s, p.Name, func(string, ...any) {})}).UserIn(s, user)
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
