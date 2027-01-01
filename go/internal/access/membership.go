// Who is in a place (docs/spec/users.md; place.go says what a place is):
// whoever the main space's file takes in (spacefile.go) in the main space,
// a user in their own, whoever a made space's
// file takes in in that space, who sees a task in the place of its files,
// no one in no one's. A place answers it from its member list
// (Members), but a task's files, which ask the task; the answer says
// as what (a member, an owner).
// It is one question, member, asked for an asker (who is asking: a
// user, or an assistant's connection that was given less than its user
// has), and what a connection was given less is applied in it and nowhere
// else. Everything that asks who sees a place, whose it is, which places
// are an asker's and who a place's people are is built on it: Sees, Own,
// Theirs, HasPrivate, LacksPrivate, SpacePlaces, SpacesFor, SpacesWritten,
// taskPlaces, PlaceSeers, Losers, ListMembers. Within
// is the other question, about every reader a place has or comes to have.
//
// Who is in a group is the settings' fact about people (MemberOf, GroupsOf,
// groupIn, GroupMembers), which knows no connection: among the access code
// it is asked in this file alone, and outside it only where the question is
// about people, each use on a list (TestMembershipIsAskedInOnePlace,
// TestWhatIsTheirsIsAskedInOnePlace). Who may see and change what is kept
// in a place is access.go's, which asks here.

package access

import (
	"cmp"
	"path"
	"slices"
	"strings"
	askerpkg "zonewiki/internal/asker"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// Asker: who is asking (package asker): a user, or an assistant's
// connection that was given less than its user has. Every function that
// answers who may see or change something takes one, so a limit a
// connection has holds wherever the question is asked; a function that
// only needs to know who someone is (a commit's author, whose Inbox) takes
// the name, Asker.Name. The packages above the wiki name the type as
// asker.Asker; the wiki's exported functions take it under this name.
// Open to the doors: the type every question of access takes its asker in.
//
//zone:door
type Asker = askerpkg.Asker

// AsUser: the user name themselves, with all they may: what Zonewiki asks
// about a user it knows by name (whom a task is given to, who gets a mail),
// never about a request, whose asker is userOf(r).
// Open to the doors: an asker for a user a door has signed in, or knows by
// name; it proves nothing itself.
//
//zone:door
func AsUser(name string) Asker { return askerpkg.User(name) }

// Nobody: an asker who is in no place and changes nothing: who a request is
// asked as that comes with a share link's address alone, so that whatever it
// asks beside the link (OpenShare, in pages) answers nothing. Not a visitor,
// whom the main space may take in, though named as one: never "", which is
// Zonewiki itself.
// Open to the doors for the share links' (web's byShare).
//
//zone:door
func Nobody() Asker {
	return Asker{Name: store.Visitor, ReadOnly: true, NoPrivate: true}.WithSpaces(nil)
}

// SeesTaskFiles: user sees files of the task id: who sees a task of it
// (TaskCopies), in whichever space, or whose files wait for one
// (waitsForTask). Which files those are is each place's own question
// (SeesTaskCopy).
func (ac *Access) SeesTaskFiles(user Asker, id string) bool {
	seen, _ := ac.TaskCopies(user, id)
	return len(seen) > 0 || ac.SeesTaskCopy(user, id, taskmodel.UserOwner(user.Name))
}

// SeesTaskCopy: user sees the files of owner's task of the id: who sees the
// tasks kept there (SeesTasksAt), asked before any is read, where there is
// one now; the files that wait in user's own space for a task not made yet
// are theirs too (waitsForTask). Once there is none any more (deleted for
// good: the files stay, for the undo) no one's, whatever other space has
// one; nor anyone's while owner's task files can't be read. An id in another
// case is no task's (its folder is another, or on a file system that ignores
// case the task's: no way in either way).
func (ac *Access) SeesTaskCopy(user Asker, id string, owner Owner) bool {
	if !ac.mayHaveTaskFiles(user, id) || !ac.SeesTasksAt(user, ac.OwnerPlace(owner)) {
		return false
	}
	found, unread := ac.TaskFiles.FindInEach([]Owner{owner}, id)
	return len(found) > 0 || !unread && owner == taskmodel.UserOwner(user.Name) && ac.waitsForTask(user, id)
}

// TaskCopies: whose tasks of the id user sees, in EveryOwner's order.
// unread: some of the tasks they see can't be read, so there may be another.
// A space they don't see is neither read nor told of.
func (ac *Access) TaskCopies(user Asker, id string) (owners []Owner, unread bool) {
	if !ac.mayHaveTaskFiles(user, id) {
		return nil, false
	}
	seen := slices.DeleteFunc(ac.TaskFiles.EveryOwner(), func(o Owner) bool { return !ac.SeesTasksAt(user, ac.OwnerPlace(o)) })
	return ac.TaskFiles.FindInEach(seen, id)
}

// mayHaveTaskFiles: user has an account and id is a task folder's name,
// where the task store's folders are the layout's (taskStoreOnLayout):
// elsewhere a task's files would be looked for beside another task.
func (ac *Access) mayHaveTaskFiles(user Asker, id string) bool {
	u := ac.SettingsUnder(user).Users[user.Name]
	return user.Name != store.Visitor && u != nil && !u.Disabled && place.TaskFolderRE.MatchString(id) && ac.taskStoreOnLayout()
}

// waitsForTask: the files under the id in user's own space are those their
// new task's dialog sent before there is a task (ClaimUnsaved): no task has
// the id, in any space, and none can be in a file that can't be read
// (FindStrict's error).
func (ac *Access) waitsForTask(user Asker, id string) bool {
	if t, err := ac.TaskFiles.FindStrict(id); t != nil || err != nil {
		return false
	}
	by, err := ac.UnsavedBy(id)
	return err == nil && by != "" && by == user.Name
}

// OwnUnsaved: user claimed the id for a new task (ClaimUnsaved), and no
// task has had it since, which holds without a look at the tasks: the claim
// ends as a landing files a task of it (DropUnsaved), and one of an earlier
// run counts only once the start found no task of it (KeepUnsaved). Asked
// as their private place is, so a connection not given that owns none.
func (ac *Access) OwnUnsaved(user Asker, id string) bool {
	by, err := ac.UnsavedBy(id)
	ac.UnsavedFiles.Lock()
	free := ac.UnsavedFiles.free[id]
	ac.UnsavedFiles.Unlock()
	return err == nil && free && ac.Own(place.Place{Kind: place.OfUser, Name: by}, user)
}

// EveryReaderAsk: who to ask as for what every reader of what is kept at
// p sees, for what is made once for all of them (the tasks a page's text
// names, in the search index; TasksEveryReaderSees): in a personal place
// as its user given no space but that one (a connection of theirs may lack
// every other, the main space too); in the main space, and in the wiki's
// guide (found only by who is in the main space: Finds), main, where every
// reader of p is in it (Within): what the main space shares; anywhere else
// neither (as without a name, main false), as a connection given that space
// alone may lack the main space and every other. The asker stays here.
func (ac *Access) EveryReaderAsk(p place.Place) (as Asker, main bool) {
	if p.Kind == place.OfUser {
		return AsUser(p.User()).WithSpaces(nil), false
	}
	everyone := place.Everyone()
	return Asker{}, (p == everyone || p.Kind == place.OfGuide) && ac.Within(p, everyone)
}

// Members: the place's member list: the main space's what its file says
// (none without a file, or with one that can't be read, or with no
// settings loaded), a user's [that
// user, who owns], the wiki's guide's [every user reads, admins write]
// (fixed, as a personal space's is), a made space's what its file says (none without a
// file, or with one that can't be read), no one's (and a place of a kind
// it doesn't know) the empty list. ok false for a task's files, which have
// no list of their own: who sees the task is in them (SeesTaskCopy).
func (ac *Access) Members(p place.Place) (list people.MemberList, ok bool) {
	return ac.Settings().MembersIn(p)
}

// Member: how user is in the place p, the one question about who is in a
// place, answered from the place's Member list (Members): the highest role
// of the entries that take them in (RoleIn, takesIn), so in the main space
// and in a made space whoever its file takes in, as it says, and no one
// where there is no file or it can't be read; a user in their own, as its owner; no one in no one's,
// whose list is empty. A task's files
// have no list: who sees the task is in them as in the task's place
// (listedAs), so nobody sees a closed space's. Everything
// that asks who sees a place, whose it is, which places are an asker's and
// who a place's people are is built on this (sees, own, theirs, inSpace,
// SpacePlaces, SpacesFor, HasPrivate, LacksPrivate, taskPlaces;
// PlaceSeers, Losers, ListMembers), so the rule is said
// once.
//
// Who had an account as their request was let in and can't sign in any more
// (accountLost) is in no place, their own neither: what they still read
// would be let out by no settings in effect.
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
func (ac *Access) Member(p place.Place, user Asker) people.Membership {
	s := ac.SettingsUnder(user)
	list, ok := s.MembersIn(p)
	given := limitReaches(p, user)
	switch {
	case accountLost(s, user):
		return people.NotIn
	case !ok:
		if q := ac.listedAs(p, user); q != p {
			return ac.Member(q, user)
		}
		return people.NotIn
	case !given && p.Kind != place.OfGuide:
		return people.NotIn
	case p.Kind == place.OfGuide && s.Users[user.Name] == nil:
		// Who is no user (a visitor, Zonewiki itself) reads the wiki's
		// guide where they read the main space, and no more.
		if ac.Member(place.Everyone(), user).In() {
			return people.AsReader
		}
		return people.NotIn
	}
	return list.MembershipIn(s, user.Name, !given && p.Kind == place.OfGuide)
}

// limitReaches: the connection user reaches p by what it was given: a
// user's own place where it was given Private (HasPrivate), a space where
// it was given its limit name (HasSpace of LimitName: the main space's and
// the wiki's guide's "main"); a place of no other kind has no limit. Member
// asks it, and AdminAt, and nothing else reads a limit.
func limitReaches(p place.Place, user Asker) bool {
	if p.Kind == place.OfUser {
		return user.HasPrivate()
	}
	limit := p.LimitName()
	return limit == "" || user.HasSpace(limit)
}

// ToldNobodyInMain: nobody is in the main space (NobodyInMain), and user
// may be told so: a connection that wasn't given the main space
// (limitReaches) isn't, as somebody added to it opens nothing to that one.
// Open to the doors: a yes or no, which opens nothing.
//
//zone:door
func (ac *Access) ToldNobodyInMain(user Asker) bool {
	return limitReaches(place.Everyone(), user) && ac.SettingsUnder(user).NobodyInMain()
}

// AdminAt: user is an admin whose connection reaches the space p (the main
// one or a made one; limitReaches): what an admin may do at a space they
// aren't in (manage it, restore it, be told it has ended), a connection
// given other spaces may not, and as an ended space's name is in no
// limit, a narrowed one reaches no ended space. At any other place, one
// of no kind among them, no one is: a reach that can't be told admits no
// one. Asked under both settings (AdminWrites, UnderBoth) where it is
// asked alone, and inside another UnderBoth's question under that one's.
func (ac *Access) AdminAt(user Asker, p place.Place) bool {
	return (p.Kind == place.OfSpace || p.Kind == place.OfEveryone) && limitReaches(p, user) && ac.AdminWrites(user)
}

// listedAs: the place whose list says how user is in p: for a task's
// files, to who sees that task (SeesTaskCopy), the place of its tasks (an
// unsaved task's, its uploader's own); else p.
func (ac *Access) listedAs(p place.Place, user Asker) place.Place {
	if p.Kind == place.OfTask && ac.SeesTaskCopy(user, p.Name, p.Copy) {
		return ac.OwnerPlace(p.Copy)
	}
	return p
}

// Finds: user finds what is kept at p in a list or a search (VisiblePages,
// HiddenPage, a search's places; its history asks FindsPast): who sees it
// (Sees), and for the wiki's guide, which every user reads whatever the
// main space's list says, who is in the main space too, as the guide is
// kept in its folder and its history is the main space's.
func (ac *Access) Finds(p place.Place, user Asker) bool {
	return ac.Sees(p, user) && (p.Kind != place.OfGuide || ac.Sees(place.Everyone(), user))
}

// FindsPast: user reads the past of what is kept at p, and sees it at a
// door to a file by its path (seesPathIn): who finds it (Finds), and the
// past of the wiki's guide whose it is to write (keepsGuide) as well, an
// admin outside the main space, who reads and undoes its versions alone,
// and their assistant, which reads them.
func (ac *Access) FindsPast(p place.Place, user Asker) bool {
	return ac.Finds(p, user) || p.WikiGuide() && ac.keepsGuide(p, user)
}

// writesGuide: user writes a guide kept at p (GuideRefused): whose it is
// (keepsGuide), but a shared guide (SharedGuide), which steers the
// assistants of others, only in the browser: an assistant that read a prompt
// injection is asked with a token (ByToken), its writer's own too. Only a
// guide in its user's own place, which only they read, a token writes.
func (ac *Access) writesGuide(p place.Place, user Asker) bool {
	return ac.keepsGuide(p, user) && (p.Personal() || !user.ByToken)
}

// MayProposeGuide: user proposes a change of the page slug, a shared guide
// (SharedGuide), which who writes it confirms in the browser (ProposeGuideOp,
// in pages): the assistant of one whose guide it is (keepsGuide), who writes
// at its place (Writes: not in an archived space, nor through a connection
// that only reads or wasn't given the space) but not the guide, as it asks
// with a token (writesGuide). Never who writes it themselves, who saves it.
// Open to the doors: it decides whether a tool saves or proposes, and the
// operation asks it again.
//
//zone:door
func (ac *Access) MayProposeGuide(user Asker, slug string) bool {
	p := ac.PlaceOf(slug)
	return user.ByToken && ac.SharedGuide(slug) && ac.Writes(p, user) &&
		ac.UnderBoth(user, func(u Asker) bool { return ac.keepsGuide(p, u) })
}

// CarriesGuide: user's assistant takes the shared guide from along to the
// name to as it moves the whole folder the guide is in: the one thing a
// token does to a guide of others, asked by the folder's move alone
// (folderMoveTarget, in pages), which sees to the rest: that nothing is in
// the folder it goes to, and that the guide's text stays. Of a guide whose
// change it may propose (MayProposeGuide), under the name it has, within one
// space (the main one, or one made space): never the wiki's guide, never to
// another place or out of one, where it would steer others than before.
func (ac *Access) CarriesGuide(user Asker, from, to string) bool {
	p := ac.PlaceOf(from)
	return !p.WikiGuide() && p == ac.PlaceOf(to) && path.Base(from) == path.Base(to) && ac.MayProposeGuide(user, from)
}

// ConfirmsGuides: user writes a guide that changes are proposed to
// (MayProposeGuide): the wiki's as an admin, or those of the main space or of
// a made one as its owner. So they confirm or dismiss them, whether one waits
// or not: who is told that none does.
// Open to the doors: the web asks it where no proposal is there to ask of.
//
//zone:door
func (ac *Access) ConfirmsGuides(user Asker) bool {
	places := append(ac.SpacePlaces(user), place.Everyone(), ac.PlaceOf(WikiGuideSlug()))
	return slices.ContainsFunc(places, func(p place.Place) bool {
		return ac.Writes(p, user) && ac.UnderBoth(user, func(u Asker) bool { return ac.writesGuide(p, u) })
	})
}

// ProposerKeepsGuide: the user who, whose assistant proposed a change of the
// guide slug (MayProposeGuide), still is one who writes it: asked by the
// name alone, as no request of theirs is there, of whose the guide is
// (keepsGuide) and whether they write there (Writes: no viewer, nobody in an
// archived space) under the settings in effect, and who has an account still:
// a list that names a user who is gone admits no one. No one of any page
// but a shared guide.
func (ac *Access) ProposerKeepsGuide(who, slug string) bool {
	p := ac.PlaceOf(slug)
	return ac.SharedGuide(slug) && ac.hasAccount(AsUser(who)) && ac.Writes(p, AsUser(who)) && ac.keepsGuide(p, AsUser(who))
}

// keepsGuide: a guide kept at p is user's to write, whatever they ask with
// (writesGuide): the wiki's guide an admin's (in it as a member: its
// list's admins:writes; not a connection's of theirs without the main
// space, which only reads it), a space's (the main space's, a made one's)
// its owners', a personal space's its user's; no one else's, and no one's
// at a place that is no one's.
func (ac *Access) keepsGuide(p place.Place, user Asker) bool {
	switch p.Kind {
	case place.OfGuide:
		return ac.Member(p, user).Writes()
	case place.OfUser, place.OfEveryone, place.OfSpace:
		return ac.Member(p, user).Owns()
	}
	return false
}

// OwnedBy: user is in the place p as an owner (member), who says who is
// in it: what managing a space asks of who isn't an admin. No one owns an
// ended space while it is ended.
// Open to the doors: the question itself of who owns a space.
//
//zone:door
func (ac *Access) OwnedBy(p place.Place, user Asker) bool { return ac.Member(p, user).Owns() }

// Closed: p is an ended space, which no one is in (MembershipIn) and no
// one changes: out of every list of an asker's spaces (SpacePlaces) but
// Closed on Spaces (EndedPlaces), until it is reopened.
func (ac *Access) Closed(p place.Place) bool { return ac.Settings().ClosedIn(p) }

// Archived: p is an archived space: its members see it, and nothing in it
// changes.
func (ac *Access) Archived(p place.Place) bool {
	list, _ := ac.Members(p)
	return list.Archived()
}

// archivedTo: user is in p, an archived space, where they read alone:
// what a write there is refused with says so (WriteRefused).
func (ac *Access) archivedTo(p place.Place, user Asker) bool {
	list, ok := ac.SettingsUnder(user).MembersIn(p)
	return ok && list.Archived() && ac.Member(p, user).In()
}

// ClosedTo: p is an ended space user is told of as closed: its owner and an
// admin (mayReopen); never one deleted for good (Space, which knows none). What
// a write there is refused with says so (WriteRefused); to anyone else, a
// member of it too, it isn't there.
func (ac *Access) ClosedTo(p place.Place, user Asker) bool {
	list, ok := ac.SettingsUnder(user).MembersIn(p)
	_, there := ac.Space(p.Name)
	return ok && list.Closed() && there && ac.mayReopen(p, user)
}

// reopenable: p is a made space that can be reopened once closed: not one
// deleted for good (Space, which knows none).
func (ac *Access) reopenable(p place.Place) bool {
	_, there := ac.Space(p.Name)
	return p.Kind == place.OfSpace && there
}

// mayReopen: user is one who reopens the closed space p (MayRestore): who
// changes anything at all (ChangesNothing: no viewer, no connection that
// only reads), as an owner of it as its list stands (RestoredBy) or an
// admin, who manages every space without being in it (AdminAt).
func (ac *Access) mayReopen(p place.Place, user Asker) bool {
	return !ac.ChangesNothing(user) && (ac.AdminAt(user, p) || ac.RestoredBy(p, user))
}

// RestoredBy: user may reopen p, a closed space, as its owners may:
// one its list as it stands takes in as an owner (AsEndedOwner), whoever
// an owning group takes in now, a connection only where it reaches the
// space. An admin reopens any (RestoresSpace); who changes nothing
// reopens none (the caller asks ChangesNothing).
func (ac *Access) RestoredBy(p place.Place, user Asker) bool {
	return ac.Member(p, user) == people.AsEndedOwner
}

// ListPeople: the people the space name's list of these entries would
// take in (the main space's everyone as the main space's), asked as
// themselves, those of them it lets write and its owners (as PlacePeople
// gives a place's): for what a change to a list does before it is
// written (whom it takes the space from, whom it shows it to, whom it
// lowers to read or raises to write: RoleChanges) and whom reopening a
// closed space shows it to.
func (ac *Access) ListPeople(name string, entries []people.SpaceEntry) people.PeopleOf {
	return ac.Settings().People().Listed(people.ListOf(people.Space{Name: name, Entries: entries}))
}

// RoleChanges: of the people in a space both before (was) and after a
// change, who wrote in it and will only read it (lowered), and who only
// read it and will write in it (raised), A–Z; a viewer, who changes
// nothing whatever the list says, is neither.
func (ac *Access) RoleChanges(was, after people.PeopleOf) (lowered, raised []string) {
	s := ac.Settings()
	for _, name := range was.In() {
		_, stays := slices.BinarySearch(after.In(), name)
		_, wrote := slices.BinarySearch(was.Writers(), name)
		_, writes := slices.BinarySearch(after.Writers(), name)
		switch {
		case !stays || wrote == writes || ac.IsViewer(s, name):
		case writes:
			raised = append(raised, name)
		default:
			lowered = append(lowered, name)
		}
	}
	return lowered, raised
}

// ReachesLess: mover, a connection, sees fewer places than its user does
// (asked as themselves: UserIn): it wasn't given their personal space,
// the main space or one of their made spaces (member). A move's links
// then follow only into the places it sees (LinksInto).
func (ac *Access) ReachesLess(mover Asker) bool {
	s := ac.Settings()
	if s.Users[mover.Name] == nil {
		return false
	}
	places := []place.Place{{Kind: place.OfUser, Name: mover.Name}, place.Everyone()}
	for _, name := range s.Spaces().SpacesNaming(mover.Name, s.GroupsOf(mover.Name), true, s.IsAdmin(mover.Name)) {
		places = append(places, SpacePlace(name))
	}
	return slices.ContainsFunc(places, func(p place.Place) bool {
		list, ok := ac.Members(p)
		return ok && list.UserIn(s, mover.Name) && !ac.Member(p, mover).In()
	})
}

// Own: it is user's own, and theirs alone.
func (ac *Access) Own(p place.Place, user Asker) bool {
	return p.Kind == place.OfUser && ac.Member(p, user).In()
}

// Sees: user sees what is kept there: who is in the place (member):
// whoever the main space's list takes in what is the main space's (a
// visitor while its everyone is in it), a user their own, whoever a made
// space's list takes in what is the space's (an admin it doesn't take in
// doesn't, as an admin sees no private page; nor a visitor, who is in no
// made space).
// Open to the doors: the question itself of who sees a place, for a door
// that has the place and no page.
//
//zone:door
func (ac *Access) Sees(p place.Place, user Asker) bool { return ac.Member(p, user).In() }

// inSpace: the made space of that name is user's: its list takes them in,
// and an asker that was given only some of its user's spaces was given
// this one (member).
func (ac *Access) inSpace(user Asker, group string) bool {
	return ac.Member(SpacePlace(group), user).In()
}

// SpacePlaces: the made spaces' places user is in (member), A–Z by the
// name: for what lists them or their folders. The lists' lookups name the
// spaces to ask about (SpacesNaming: those naming the user, one of their
// groups, everyone or admins), and member says which of them are this
// asker's: no space is walked. A closed space is none of them: it is
// listed under Closed on Spaces alone (EndedPlaces).
// Open to the doors: only the spaces the asker is in.
//
//zone:door
func (ac *Access) SpacePlaces(user Asker) []place.Place { return ac.spacePlaces(user, false) }

// EndedPlaces: the ended spaces' places user is told of (ClosedTo) of those
// whose list could name them, A–Z by the name: Closed on Spaces. None is a
// place they see (Sees).
func (ac *Access) EndedPlaces(user Asker) []place.Place { return ac.spacePlaces(user, true) }

// spacePlaces: the made spaces' places user is in, or the ended ones they
// are told of (closed), A–Z by the name (SpacePlaces, EndedPlaces).
func (ac *Access) spacePlaces(user Asker, closed bool) []place.Place {
	return ac.spacePlacesIn(ac.Settings(), user, closed)
}

// spacePlacesIn: spacePlaces under the settings s, which the task store
// asks under the request's own (taskPlaces).
func (ac *Access) spacePlacesIn(s *people.Settings, user Asker, closed bool) []place.Place {
	var out []place.Place
	for _, name := range s.Spaces().SpacesNaming(user.Name, s.GroupsOf(user.Name), s.Users[user.Name] != nil, s.IsAdmin(user.Name)) {
		p := SpacePlace(name)
		if in := s.ClosedIn(p); in == closed && (in && ac.ClosedTo(p, user) || !in && ac.Member(p, user).In()) {
			out = append(out, p)
		}
	}
	return out
}

// SpacesFor: the made spaces whose places are user's (SpacePlaces), by
// their names, A–Z: for what offers or shows them by name (a form's
// choices, a menu, a connection's spaces), as outside the access code a
// place isn't asked whose it is.
// Open to the doors: only the spaces the asker is in, by name, for a form or
// a menu.
//
//zone:door
func (ac *Access) SpacesFor(user Asker) []string {
	var out []string
	for _, p := range ac.SpacePlaces(user) {
		out = append(out, p.Name)
	}
	return out
}

// MemberChoicesOf: the asker's part of MemberChoices (spaces' spaceentries.go),
// asked of the settings s: for an admin no users (MemberChoices offers
// every user an entry may name), every group, and all; for another user
// the users a task can be assigned to (AssignableUsers) and the groups
// they are in. Who may make a space is MemberChoices' to ask first.
func MemberChoicesOf(user Asker, s *people.Settings) (users, groups []string, all bool) {
	if s.IsAdmin(user.Name) {
		return nil, KnownGroups(s), true
	}
	return s.AssignableUsers(), s.GroupsOf(user.Name), false
}

// MenuSpaces: SpacesFor but the archived spaces, which are under Archived
// on Spaces alone: what the Spaces menu offers. Their pages are still
// searched, listed and linked to for their members.
// Open to the doors: only the spaces the asker is in, for the Spaces menu.
//
//zone:door
func (ac *Access) MenuSpaces(user Asker) []string {
	var out []string
	for _, p := range ac.SpacePlaces(user) {
		if list, _ := ac.Members(p); !list.Archived() {
			out = append(out, p.Name)
		}
	}
	return out
}

// PrivatePlaces: the private spaces' places of user, the personal space
// first (it is the one every user has, where notes and private tasks are
// kept), the others after it: what the Private module holds, for what
// offers or shows them (Move folder…, Move to space…, the switcher). None
// where Private isn't there for user (no user of that name, a visitor, a
// connection not given it: HasPrivate). The others are those the space
// book has a file of (PrivateSpaces, A–Z by title), each its folder's
// place as PlaceOf finds it (PlaceAt of place.PrivateSpaceFolder:
// ~/alice/journal), so a book that can't be read leaves the personal space
// alone; the personal space not while its deletion for good is certain,
// which the others outlive.
// Open to the doors: only the asker's own private spaces, for a menu or a
// tool's answer.
//
//zone:door
func (ac *Access) PrivatePlaces(user Asker) []place.Place {
	if !ac.givenPrivate(user) {
		return nil
	}
	var out []place.Place
	if ac.HasPrivate(user) {
		out = append(out, place.Place{Kind: place.OfUser, Name: user.Name})
	}
	for _, sp := range ac.PrivateSpaces(user) {
		folder, named := place.PrivateSpaceFolder(user.Name, sp.Name)
		if p, ok := ac.PlaceAt(folder); named && ok {
			out = append(out, p)
		}
	}
	return out
}

// SpacesWritten: where user writes, for what offers places to put or move
// something in (a form's For, a list's Who sees it…): whether the main
// space, and the made spaces of SpacesFor they write in (Writes),
// by their names; never one they read alone, whose writes are refused.
// Open to the doors: only the spaces the asker writes in, for a form's
// choices.
//
//zone:door
func (ac *Access) SpacesWritten(user Asker) (main bool, made []string) {
	for _, p := range ac.SpacePlaces(user) {
		if ac.Writes(p, user) {
			made = append(made, p.Name)
		}
	}
	m := place.Everyone()
	return ac.Sees(m, user) && ac.Writes(m, user), made
}

// FolderTarget: a space the folder view's Move folder… offers: its folder
// ("" the main space's) and its title, as Move to space… says it, a
// private one's lock as text and who sees it in words (an <option>).
// Open to the doors: the type of a choice in Move folder….
//
//zone:door
type FolderTarget struct {
	// Folder: the space's folder, "" the main space's. Open to the doors: the
	// option sends it.
	//
	//zone:door
	Folder string
	// Title: the space's title, and who sees it. Open to the doors: the
	// option says it.
	//
	//zone:door
	Title string
}

// FolderTargets: the spaces Move folder… offers user (docs/spec/navigation.md,
// The folder view): those they write in, as Move to space… offers them (the main
// space, the made spaces they are in, their private ones), the folder's
// own among them. Offering asks nothing more: the move (MoveFolderOp)
// judges each page where it is and where it lands. The spaces and their
// titles are of one set of settings (UnderOneSet).
// Open to the doors: only the spaces the asker writes in, for Move folder….
//
//zone:door
func (ac *Access) FolderTargets(user Asker) (targets []FolderTarget) {
	ac.UnderOneSet(user, func(*people.Settings) { targets = ac.folderTargets(user) })
	return targets
}

// folderTargets: FolderTargets, once.
func (ac *Access) folderTargets(user Asker) []FolderTarget {
	var places []place.Place
	if main, _ := ac.SpacesWritten(user); main {
		places = append(places, place.Everyone())
	}
	places = append(places, ac.SpacePlaces(user)...)
	places = append(places, ac.PrivatePlaces(user)...)
	var out []FolderTarget
	for _, p := range places {
		if folder, ok := p.Folder(); ok && ac.MayMakePageIn(user, folder) {
			title, sign := ac.OfferedTitle(p, user)
			if sign != "" {
				title = SignedText(p, title)
			}
			out = append(out, FolderTarget{folder, WhoSeesText(title, p.Kind == place.OfUser)})
		}
	}
	return out
}

// taskPlaces: whose lists and tasks user reads and writes (the task store's
// Places): the shared ones where they see the main space's (SeesTasksAt),
// their own (HasPrivate), their private spaces' A–Z and their made spaces'
// A–Z, all under one set of settings (SettingsUnder), so a change of them
// between two of the questions mixes none. None for a visitor, who sees no
// task; an Asker "" is Zonewiki itself and passes on purpose: doors hand
// only accounts or the visitor.
// untold: a place of theirs may be missing, as a file that would say so
// can't be read (leavesOut), of the places their connection was given; of
// the made spaces' only for who has an account, as those take in no one
// else. Never for who lost theirs (accountLost), who has none.
func (ac *Access) taskPlaces(user Asker) (owners []Owner, untold bool) {
	if user.Name == store.Visitor {
		return nil, false
	}
	s := ac.SettingsUnder(user)
	user.Under = s
	if ac.SeesTasksAt(user, ac.OwnerPlace(taskmodel.SharedOwner())) {
		owners = append(owners, taskmodel.SharedOwner())
	}
	if ac.HasPrivate(user) {
		owners = append(owners, taskmodel.UserOwner(user.Name))
	}
	for _, name := range ac.taskPrivateSpaces(user) {
		owners = append(owners, taskmodel.PrivateSpaceOwner(user.Name, name))
	}
	for _, p := range ac.spacePlacesIn(s, user, false) {
		owners = append(owners, taskmodel.SpaceOwner(p.Name))
	}
	return owners, ac.leavesOut(user, anyPlace)
}

// anyPlace: leavesOut's of, for a place of any kind.
func anyPlace(place.Place) bool { return true }

// notMade: leavesOut's of, for every place but a made space's (SpacesUntold).
func notMade(p place.Place) bool { return p.Kind != place.OfSpace }

// leavesOut: a place of user's, of those of says yes to, may be missing
// from what the settings they are asked under say is theirs, as a file that
// would say so can't be read (LeavesOut): taskPlaces' untold, and PlacesTold's and SpacesUntold's.
func (ac *Access) leavesOut(user Asker, of func(place.Place) bool) bool {
	s := ac.SettingsUnder(user)
	user.Under = s
	return !accountLost(s, user) && s.Spaces().LeavesOut(user.Name, func(p place.Place) bool {
		switch {
		case !of(p):
			return false
		case p.Kind == place.OfUser:
			return ac.givenPrivate(user)
		case p.Kind == place.OfSpace:
			return limitReaches(p, user) && ac.hasAccount(user)
		}
		return limitReaches(p, user)
	})
}

// taskPrivateSpaces: the private spaces whose lists and tasks user reads
// and writes (taskPlaces): those whose file is there
// and read under the settings user is asked under (SettingsUnder), while they
// have their Private (givenPrivate: none to a connection not given it, a
// visitor, Zonewiki itself).
func (ac *Access) taskPrivateSpaces(user Asker) []string {
	if !ac.givenPrivate(user) {
		return nil
	}
	return ac.SettingsUnder(user).Spaces().PrivateNames(user.Name)
}

// everyTaskSpace: every space there is a file of and every group the
// settings name, A–Z, for Zonewiki itself (the task store's EveryGroup):
// a group's folder may hold a list that no one sees.
func (ac *Access) everyTaskSpace() []string {
	s := ac.Settings()
	all := append(s.Spaces().Names(), KnownGroups(s)...)
	slices.Sort(all)
	return slices.Compact(all)
}

// EveryPrivateSpace: the private spaces of the user name whose file is
// there and read, for Zonewiki itself (the task store's EveryOwner).
func (ac *Access) EveryPrivateSpace(name string) []string {
	return ac.Settings().Spaces().PrivateNames(name)
}

// Theirs: p is a user's or a group's place that user sees: their own
// folder, or one of a group they are in (not the shared wiki, which is
// everyone's, nor a place that is no one's). Where an upload of theirs is
// kept with its page, and which uploads they are served.
func (ac *Access) Theirs(p place.Place, user Asker) bool {
	return (p.Kind == place.OfUser || p.Kind == place.OfSpace) && ac.Member(p, user).In()
}

// PlaceSeers: the people of the place p: the users who are in it (member,
// each asked as themselves) and can sign in, A–Z. What asks for all of a
// place's people asks here: Losers, ListMembers, who sees a place in words
// (PlaceWho), who can be told of a page (MentionableOn), who a share
// reaches (ShareTargets). A copy of PlacePeople's, the caller's to change.
func (ac *Access) PlaceSeers(p place.Place) []string {
	return slices.Clone(ac.PlacePeople(ac.Settings(), p).In())
}

// PlacePeople: the people of the place p under the settings s (PlaceSeers),
// those of them who write there and its owners: worked out once for these
// settings (Settings.people), shared, never changed. A task's files, which
// have no list (who sees the task, whom the task store says), are worked
// out on every call.
func (ac *Access) PlacePeople(s *people.Settings, p place.Place) people.PeopleOf {
	list, ok := s.MembersIn(p)
	if !ok {
		return people.PeopleWhere(s, func(user Asker) bool { return ac.Sees(p, user) }, func(user Asker) bool { return ac.Writes(p, user) })
	}
	return s.People().Place(p, list)
}

// WritesIn: the user of that name is among the people of p who write there
// (PlacePeople), as its tasks are given: what asks whether a task can be
// given to someone, or still is theirs (applyAssignee, AssigneeGone).
func (ac *Access) WritesIn(s *people.Settings, p place.Place, name string) bool {
	_, in := slices.BinarySearch(ac.PlacePeople(s, p).Writers(), name)
	return in
}

// Losers: who sees what is kept at from and wouldn't at to: the people of
// from (PlaceSeers) who are not in to, each asked as themselves, so not
// among the people of to; A–Z, none as nil.
func (ac *Access) Losers(from, to place.Place) []string {
	s := ac.Settings()
	there := ac.PlacePeople(s, to).In()
	var out []string
	for _, name := range ac.PlacePeople(s, from).In() {
		if _, in := slices.BinarySearch(there, name); !in {
			out = append(out, name)
		}
	}
	return out
}

// SeersAmong: those of names (A–Z) who are among the people of the place
// p (PlacePeople), A–Z: by the shorter of the two, each looked up in the
// other.
func (ac *Access) SeersAmong(s *people.Settings, p place.Place, names []string) []string {
	seers := ac.PlacePeople(s, p).In()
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

// ReadersAmong: those of names (any order, "" for none) who are among
// the people of the place p and don't write there (PlacePeople: who
// reads alone), A–Z, each once: whose tasks a move to p takes from them,
// as its tasks are given only to who writes there (WritesIn).
func (ac *Access) ReadersAmong(s *people.Settings, p place.Place, names []string) []string {
	them := ac.PlacePeople(s, p)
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
// It is asked of the member lists (Members): every entry of p's is covered
// by an entry of q's (covers), whatever their roles. The main space's
// everyone takes in every asker, a visitor and Zonewiki itself too, so
// every place, no one's and a task's files too, is within a main space
// with everyone in it; a made space's
// everyone is every user, which is less, so such a main space is within
// no made space. Short of that, an empty list (no one's, a space without a
// file or with one that can't be read) is within no place, as a list that
// is no list (a task's files) is, and no place is within either: a move
// out of no one's is to more people only when it is to a list with
// everyone. But the main space and a made space are each within
// themselves, whatever their lists.
// Open to the doors: it decides whether a link is marked as one not every
// reader can follow.
//
//zone:door
func (ac *Access) Within(p, q place.Place) bool { return ac.Settings().WithinIn(p, q) }

// ListMembers: the users who see a group's list l, A–Z: the people of the
// list's place (PlaceSeers), the group's members; none for any other list
// (a shared one is everyone's, a private one its user's alone). Its tasks
// are given to those of them who write there (WritersSaid). It asks no one:
// a door asks what its user is told of them (ListMembersTo).
func (ac *Access) ListMembers(l tasksyntax.ListInfo) []string {
	if l.Group() == "" {
		return nil
	}
	return ac.PlaceSeers(ac.OwnerPlace(l.Owner))
}

// WritersOf: who writes in a space, said by the smaller of two sets of its
// people: those who write there (Readers false), or those who read there
// alone (Readers true), so it doesn't grow with all who see it either way.
type WritersOf struct {
	Names   []string `json:"names"`
	Readers bool     `json:"readers,omitempty"`
}

// WritersSaid: for each space user is in (the main space by "main", a made
// one by its name; not a closed one, whose tasks nobody sees)
// where some of its people read alone, who writes there
// (WritersOf): who its tasks can be given to (WritesIn), for the browser's
// menus and its rule of whose a task is (TasksCore.assigneeGone). Of its
// people only those who can be given tasks at all count: the page is told
// no other user's name. A space where all of them write is left out. The
// main space's lists name no members, so while someone who can be given
// tasks is outside it, its writers are said, never its readers: the page
// couldn't tell who is outside. The spaces and their people are of one set
// of settings, that user is asked under (SettingsUnder).
// Open to the doors: the browser's menus offer a task to these alone; it
// names only people of the asker's spaces.
//
//zone:door
func (ac *Access) WritersSaid(user Asker) map[string]WritersOf {
	s := ac.SettingsUnder(user)
	user.Under = s
	places := ac.spacePlacesIn(s, user, false)
	if ac.Sees(place.Everyone(), user) {
		places = append(places, place.Everyone())
	}
	out, assignable := map[string]WritersOf{}, s.AssignableUsers()
	for _, p := range places {
		them := ac.PlacePeople(s, p)
		seers := ac.SeersAmong(s, p, assignable)
		outside := p == place.Everyone() && len(seers) < len(assignable)
		readers, writers := []string{}, []string{} // never null
		for _, name := range seers {
			if _, writes := slices.BinarySearch(them.Writers(), name); writes {
				writers = append(writers, name)
			} else {
				readers = append(readers, name)
			}
		}
		if !outside && len(readers) == 0 {
			continue
		}
		w := WritersOf{Names: writers}
		if !outside && len(readers) < len(writers) {
			w = WritersOf{Names: readers, Readers: true}
		}
		out[cmp.Or(p.Name, tasksyntax.AddressMain)] = w
	}
	return out
}

// PrivateFolder: user's private folder, their personal space's (the
// place.UserFolder of their name: "~/alice/home"),
// "" for Zonewiki itself, which has no user, and for a visitor. A private
// space's folder is never this one's joined with its name:
// place.PrivateSpaceFolder is.
// Open to the doors: the asker's own folder, by its name alone.
//
//zone:door
func (ac *Access) PrivateFolder(user Asker) string {
	if user.Name == "" || user.Name == store.Visitor {
		return ""
	}
	return place.UserFolder(user.Name)
}

// LacksPrivate: user is a user of this wiki whose private place isn't there
// for it (an assistant's connection that wasn't given it). Not the same as
// Zonewiki itself or a visitor, who have no PrivateFolder: here the Inbox, the notes and the private lists are, and aren't its.
// Open to the doors: a connection without the private space is told so,
// rather than shown an empty one.
//
//zone:door
func (ac *Access) LacksPrivate(user Asker) bool {
	return ac.PrivateFolder(user) != "" && !ac.Own(place.Place{Kind: place.OfUser, Name: user.Name}, user)
}

// givenPrivate: user has a private folder (PrivateFolder), and their
// connection was given it: whose private spaces are there for them, also
// while their home is not (HasPrivate), its deletion for good certain. Not
// in a request running across the end of their account (accountLost).
func (ac *Access) givenPrivate(user Asker) bool {
	return ac.PrivateFolder(user) != "" && !accountLost(ac.SettingsUnder(user), user) && limitReaches(place.Place{Kind: place.OfUser, Name: user.Name}, user)
}

// HomeGoing: the deletion for good of user's own home, begun while they
// were no user of the wiki, is certain and not finished: why it isn't there
// for them (LacksPrivate), though their connection was given it.
// Open to the doors: it says why the asker's own private space isn't there.
//
//zone:door
func (ac *Access) HomeGoing(user Asker) bool {
	return ac.givenPrivate(user) && ac.SettingsUnder(user).SpaceGoneIn(place.Place{Kind: place.OfUser, Name: user.Name})
}

// ownSpaceGone: p is a private space user would have, but its file is gone,
// it is closed or its deletion for good is certain (SpaceGoneIn).
func (ac *Access) ownSpaceGone(p place.Place, user Asker) bool {
	return p.Space != "" && p.Name == user.Name && ac.givenPrivate(user) && ac.SettingsUnder(user).SpaceGoneIn(p)
}

// HasPrivate: user has a private place (PrivateFolder) and it is there for
// them (Own): whose private pages, notes, lists and tasks are read
// and made (taskPlaces, a user's own registry of lists).
func (ac *Access) HasPrivate(user Asker) bool {
	return ac.PrivateFolder(user) != "" && ac.Own(place.Place{Kind: place.OfUser, Name: user.Name}, user)
}

// StraySpaces: what lies at the wiki's top that no one sees, for a warning
// at start: the folder of a made space whose list takes in no one (no file
// of it, one that can't be read, a group nobody is in), listed or not
// (strayEntries; main and ~ are no made space's, and a user's folder of no
// user is StrayPrivate's). A top that can't be listed is the error, and so
// are the spaces' files that can't be: then none, as no folder's file can be
// told.
// Open to the doors: folders no one sees, for an admin to be warned of.
//
//zone:door
func (ac *Access) StraySpaces() ([]string, error) {
	if b := ac.Settings().Spaces(); b != nil {
		if _, all := b.MadeUnread(); all {
			return nil, errSpacesUnread
		}
	}
	entries, err := ac.strayEntries("")
	var stray []string
	for _, e := range entries {
		folder := place.SpaceFolder(e.name)
		if strings.HasPrefix(e.name, ".") || !place.InSpaceFolder(folder) {
			continue
		}
		sp, there := ac.Space(e.name)
		if !e.folder || !(there && sp.Ended) && len(ac.PlaceSeers(ac.PlaceIn(folder))) == 0 {
			stray = append(stray, folder)
		}
	}
	return stray, err
}
