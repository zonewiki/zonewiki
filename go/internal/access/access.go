// Who may see and change what (docs/spec/users.md): a page, a file, a task
// or a list is seen by who is in its place (place.go: what a place is and
// where it is kept; membership.go: who is in one), and changed by who sees
// it and changes anything at all (ChangesNothing: not a viewer, not a
// connection that only reads), a guide by who writes it (GuideRefused).
// Every route and tool that shows or changes something asks this package,
// so the rule lives in one place: of a page or a place here (CanSee,
// CanWrite, Writes), of a task or a list in taskaccess.go (CanSeeTask,
// CanSeeList, CanWriteList, CanManageList), of a guide in guidepages.go,
// of a file by its path in seenpaths.go (CanSeePath; CanSeeInHistory for
// what reads the past alone).
// A write asks with what it writes (CanWrite the page, CanWriteList the
// list, Writes and MayWriteTasksAt the place), never of the user
// alone: ChangesNothing and MayWriteTasks are this file's, and each use
// outside it is on a list (access_guard_test.go).
//
// What follows from who sees what is beside it: the pages and folders an
// asker sees in seenpages.go (VisiblePages, SeenFolders, SeesIn), a commit
// message with the paths and lists they don't see taken out in hidenames.go.
//
// This file, place.go and membership.go are the access files, and with
// placewords.go (how a place is said and shown) the access code. This file
// asks a place as any other code does: a place's kind and name are not read
// here, and no kept folder is put together here (access_guard_test.go).

package access

import (
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/said"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// PublicMode: how the wiki is public now: PublicView, PublicEdit, or "" (it
// isn't: ZONE_PUBLIC unset, or the wiki not named yet, with no users to
// tell visitors from: nothing is public then).
// Open to the doors: how the login page and a visitor's pages know whether
// the wiki is public.
//
//zone:door
func (ac *Access) PublicMode() string { return ac.PublicModeIn(ac.Settings()) }

// PublicModeIn: PublicMode under the settings s.
// Open to the doors: who is let in is asked of one set of settings, the
// request's.
//
//zone:door
func (ac *Access) PublicModeIn(s *people.Settings) string {
	if ac.Cfg.Public == "" || s.Users == nil {
		return ""
	}
	return ac.Cfg.Public
}

// KeepsUnsaved: user may put the first file in the folder of a task no one
// has made yet (ClaimUnsaved): a user of the wiki who may write, whose
// private place is there for them, as such files are theirs alone until
// the task is made.
func (ac *Access) KeepsUnsaved(user Asker) bool {
	if !ac.HasPrivate(user) || ac.ChangesNothing(user) {
		return false
	}
	u := ac.Settings().Users[user.Name]
	return u != nil && !u.Disabled
}

// Writes: user changes what is kept there, asked beside sees (CanWrite asks
// both) and never instead of it: who is in it to write (member: as a
// member or an owner, not to read alone) and changes anything at all
// (ChangesNothing: not a viewer, not a connection that only reads), the
// account's role capping what the list says. Asked of the place a write
// goes to, by every door that writes there or offers to, so that who may
// write where is said here and nowhere else; why not is WriteRefused's. A
// page's or a file's write asks this; a task's or a list's
// MayWriteTasksAt, which a visitor never passes. The wiki's guide's place,
// which every user reads, is written by its list's admins and no one else,
// whatever a look at which pages it pulls in says at the moment; an ended
// space by no one (ClosedTo). A door that
// writes where the asker is in no place yet (a space being made, an admin
// managing one they aren't in, leaving one) asks the account's cap and the
// place apart instead.
// Open to the doors: the question itself of who may write at a place, which
// a door asks before it writes or offers to.
//
//zone:door
func (ac *Access) Writes(p place.Place, user Asker) bool {
	return ac.UnderBoth(user, func(u Asker) bool { return ac.writesUnder(p, u) })
}

// writesUnder: Writes under the one set of settings u is put under
// (UnderBoth), the only line that decides it. Why not is whyNotAt's.
func (ac *Access) writesUnder(p place.Place, u Asker) bool {
	return !ac.ChangesNothing(u) && ac.Member(p, u).Writes()
}

// UnderBoth: the write question asks holds for user under the settings
// their request was let in under (Asker.Since) and under those in effect:
// someone whose role was lowered, who left a space or whose account went
// writes nothing from the change on, in a request running across it
// neither; a role raised writes in the requests let in after the change,
// not in one running across it; who had an account when let in and can't
// sign in now (AccountGone) writes nowhere. Both, so it fails closed.
// Asked once where they are one set, the usual case; asked as it is for an asker
// already under a set (SettingsUnder).
func (ac *Access) UnderBoth(user Asker, asks func(Asker) bool) bool {
	now := ac.Settings()
	if user.Under != nil || now == nil { // no settings yet: a text function's test, where no one is in a place
		return asks(user)
	}
	sets := [...]*people.Settings{since(user), now}
	if sets[0] == nil {
		sets[0] = now
	}
	for i, s := range sets {
		if i > 0 && s == sets[i-1] {
			continue
		}
		if s == nil || accountLost(s, user) {
			return false
		}
		user.Under = s
		if !asks(user) {
			return false
		}
	}
	return true
}

// since: the settings user's request was let in under (Asker.Since), nil
// where it carries none.
func since(user Asker) *people.Settings {
	s, _ := user.Since.(*people.Settings)
	return s
}

// AccountGone: under s the user of that name can't sign in (removed,
// disabled, or never one): a session of theirs signed in under the
// settings before writes nothing under s, their own place neither, which
// no list but their account's says is theirs.
func AccountGone(s *people.Settings, name string) bool {
	u := s.Users[name]
	return u == nil || u.Disabled
}

// accountLost: user had an account as their request was let in (Asker.Since)
// and can't sign in under s (AccountGone): in a request running across
// their removal they are no visitor, whom an entry for everyone takes in,
// but no one (Member, UnderBoth). Never who had none then, nor an asker
// of no request.
func accountLost(s *people.Settings, user Asker) bool {
	was := since(user)
	return was != nil && was.Users[user.Name] != nil && AccountGone(s, user.Name)
}

// hasAccount: user names an account that isn't disabled (AccountGone),
// under the settings it is asked under; no settings, no account. Not a
// visitor, nor Zonewiki's own "": what is kept of tasks is read only by
// who has one (seesPathIn, seesTaskFilesPast).
func (ac *Access) hasAccount(user Asker) bool {
	s := ac.SettingsUnder(user)
	return s != nil && !AccountGone(s, user.Name)
}

// SettingsUnder: the settings user is asked under: those it was put under
// (UnderBoth), else those in effect. What the questions a write asks read
// the settings through, so that asked again under a change they read it.
func (ac *Access) SettingsUnder(user Asker) *people.Settings {
	if s, ok := user.Under.(*people.Settings); ok {
		return s
	}
	return ac.Settings()
}

// UnderOneSet: answer worked out of one set of settings: run with the set
// user is asked under (SettingsUnder), and run again, whole, where another
// was put in effect meanwhile. For an answer put together from several
// questions, each of the settings of its moment (who is in the page's
// space, noshare, each file of a commit): of two sets it could show what
// both hide. answer starts from nothing each time and only reads: what
// writes would write twice. A set is told from another by its pointer
// (PutInEffect in package store).
func (ac *Access) UnderOneSet(user Asker, answer func(s *people.Settings)) {
	for {
		s := ac.SettingsUnder(user)
		answer(s)
		if ac.SettingsUnder(user) == s {
			return
		}
	}
}

// AdminWrites: user changes what only an admin changes (the web's admin
// routes, an import keeping the file's names), an admin under the settings
// its request was let in under and those in effect (UnderBoth).
// Open to the doors: the question itself of who may do what only an admin
// does.
//
//zone:door
func (ac *Access) AdminWrites(user Asker) bool {
	return ac.UnderBoth(user, func(u Asker) bool { return ac.SettingsUnder(u).IsAdmin(u.Name) })
}

// UploadedBy: a waiting upload (a markdown import's, go/internal/wiki/imports.go) by the
// user named by is user's: only its uploader sees it, applies it or
// cancels it, not an admin, never a visitor.
func UploadedBy(user Asker, by string) bool {
	return user.Name != store.Visitor && user.Name == by
}

// CanSee: user may read the page slug: one of a space they are in (the
// main space, their own, a made one), or of the wiki's guide, which every
// user reads.
// Open to the doors: the question itself of who may read a page, for a door
// that is handed its name.
//
//zone:door
func (ac *Access) CanSee(user Asker, slug string) bool { return ac.Sees(ac.PlaceOf(slug), user) }

// CanFind: user finds the page slug in a list, a search or the history
// (Finds): a page they may read (CanSee), the wiki's guide only
// where they are in the main space.
// Open to the doors: the question itself of what a list or a search may
// show.
//
//zone:door
func (ac *Access) CanFind(user Asker, slug string) bool { return ac.Finds(ac.PlaceOf(slug), user) }

// CanWrite: user may change (create, edit, rename, delete) the page slug:
// the pages they may see, since everything shared is editable, but for a
// viewer (users.go: RoleViewer), who changes nothing.
// Open to the doors: the question itself of who may change a page, for what
// offers a change or makes one.
//
//zone:door
func (ac *Access) CanWrite(user Asker, slug string) bool {
	p := ac.PlaceOf(slug)
	return ac.Sees(p, user) && ac.Writes(p, user) && !ac.GuideRefused(user, slug)
}

// MayMakePageIn: user may make a page straight in folder ("" the wiki's
// top), as the folder view's New page here offers it: the folder's place
// sees and writes for them, as CanWrite asks of a page there. The place
// by the folder alone (PlaceIn): a guide a page there might be, which
// the wiki's guide pulls in or a folder's guide names, is asked of that
// page's own name at its write.
// Open to the doors: it decides whether New page here is offered, and gives
// nothing.
//
//zone:door
func (ac *Access) MayMakePageIn(user Asker, folder string) bool {
	p := ac.PlaceIn(folder)
	return ac.Sees(p, user) && ac.Writes(p, user)
}

// ChangesNothing: user reads and changes nothing, whatever it is: a viewer
// (the user's role), or an asker that was let only read (an assistant's
// read-only connection). The one place that says so: Writes and
// MayWriteTasks ask it, so every write does.
// Open to the doors: it only refuses: what changes nothing is offered no
// change.
//
//zone:door
func (ac *Access) ChangesNothing(user Asker) bool {
	return !ac.UnderBoth(user, func(u Asker) bool { return !u.ReadOnly && !ac.IsViewer(ac.SettingsUnder(u), u.Name) })
}

// MayRestore: user may reopen p, a closed space (RestoreSpaceOp): one of
// those who do (mayReopen: a narrowed connection only where it reaches the
// space), of a space that can be (reopenable).
// Reopening writes no page, so this, not Writes, which says no at a closed
// place, is what it asks with the place.
func (ac *Access) MayRestore(user Asker, p place.Place) bool {
	return ac.Closed(p) && ac.reopenable(p) && ac.UnderBoth(user, func(u Asker) bool { return ac.mayReopen(p, u) })
}

// WriteRefused: why user may not write at p (Writes), the one answer
// every refusal of a write gives, of one of three: the place's (a closed
// space is reopened first, said to who may, its owners or an admin, on
// Spaces, but one closed for good never is, closedForGood;
// an archived one is unarchived first, which its owners do on Spaces;
// the wiki's guide is its admins' to write; elsewhere they read there
// alone), the account's (a visitor signs in first, a viewer changes
// nothing, nor does who was disabled or removed) or the connection's (it
// was let only read). Asked of who sees
// p, or may reopen it (ClosedTo); with no place (Place{}) by a door that refuses before it knows one,
// which then says the account's or the connection's. A task's files, to
// who sees the task, say what the task's place says (listedAs). Said
// under the settings that refuse it (UnderBoth) and still take them in at
// p; a change that takes them off it says what the settings before it do
// (they read it alone), not that the space is closed (writeAsked); one that
// ends their account, just that, wherever they write. The
// connection's words only to one that was let only read. It always says
// something, also where Writes says yes by now: a door that was refused
// asks it for the words alone.
// Open to the doors: the words of a refusal, said only to who is refused.
//
//zone:door
func (ac *Access) WriteRefused(user Asker, p place.Place) said.Said {
	told, _ := ac.writeAsked(user, p)
	return ac.whyNotAt(p, told)
}

// whyNotAt: WriteRefused's words to user, asked and titled under the one set
// they are put under (writeAsked). That set need not be the one that
// refuses, so it may let them write: the last answers are for whoever has no
// other, and nothing here says that a write is allowed.
func (ac *Access) whyNotAt(p place.Place, user Asker) said.Said {
	p = ac.listedAs(p, user)
	s := ac.SettingsUnder(user) // the title too: a new one of a space they were taken off isn't theirs to read
	user.Under = s              // what is asked below is of the same settings as the title
	switch {
	case ac.ClosedTo(p, user) && ac.closedForGood(p):
		return MsgSpaceEndedPrivate.With(said.SpaceName(spaceTitleIn(s, p)))
	case ac.ClosedTo(p, user):
		return MsgSpaceEndedClosed.With(said.SpaceName(spaceTitleIn(s, p)))
	case ac.archivedTo(p, user):
		return msgSpaceArchived.With(said.SpaceName(spaceTitleIn(s, p)))
	case user.Name == store.Visitor:
		return MsgVisitor.With()
	case s.Users != nil && AccountGone(s, user.Name):
		return msgAccountGone.With()
	case ac.IsViewer(s, user.Name):
		return MsgReadOnly.With()
	case user.ReadOnly:
		return MsgReadOnlyConnection.With()
	case p.WikiGuide():
		return MsgGuide.With()
	case !ac.Member(p, user).In(): // asked with no place, or not in it: no title is said
		return MsgReadOnly.With()
	}
	return MsgSpaceReadsOnly.With(said.SpaceName(spaceTitleIn(s, p)))
}

// writeAsked: ok, whether user writes at p (Writes; with no place, whether
// they write at all), and told: user under the settings a refusal is worded
// from (whyNotAt), whatever ok is. Those that refuse it, where they take
// them in at p or close a space they may reopen (ClosedTo); else those their
// request was let in under (Since), where they were in p then, so that who
// was just taken off p is told what they read there, by the title it had;
// else those in effect (just added to it). Whose account went since
// (accountLost), and with no place whose is gone at all, is put under the set
// it is gone from, which UnderBoth asks nothing of.
func (ac *Access) writeAsked(user Asker, p place.Place) (told Asker, ok bool) {
	noPlace := p == place.Place{}
	inIt := func(u Asker) bool { return noPlace || ac.Member(p, u).In() }
	told = user
	if s := since(user); s != nil && user.Under == nil {
		was := user
		was.Under = s
		if inIt(was) {
			told = was
		}
	}
	ok = ac.UnderBoth(user, func(u Asker) bool {
		writes := ac.writesUnder(p, u)
		if noPlace {
			writes = u.Name != store.Visitor && !ac.ChangesNothing(u)
		}
		if !writes && (inIt(u) || ac.ClosedTo(p, u)) {
			told = u
		}
		return writes
	})
	if s := ac.goneFrom(user); s != nil && (noPlace || accountLost(s, user)) {
		told.Under = s
	}
	return told, ok
}

// goneFrom: the settings in effect, where user can't sign in under them
// (AccountGone); nil elsewhere, or where user is asked under a set.
func (ac *Access) goneFrom(user Asker) *people.Settings {
	if s := ac.Settings(); user.Under == nil && s != nil && s.Users != nil && AccountGone(s, user.Name) {
		return s
	}
	return nil
}

// ReadOnlyWhy: why user, who sees slug, may not change it (readOnly):
// where they don't write in its place, what WriteRefused says (a visitor
// of a wiki that is public to read signs in first, a viewer changes
// nothing, nor does a connection that only reads, nobody anything of an
// ended space, who reads a space alone nothing there, and the wiki's
// guide but its admins); anyone else no guide of a space but its owners,
// nor a page that is none while a guide it may be part of can't be read,
// which keeps its owners from a guide too (writesUnread).
// Open to the doors: the words of a refusal, said to who sees the page.
//
//zone:door
func (ac *Access) ReadOnlyWhy(user Asker, slug string) said.Said {
	p := ac.PlaceOf(slug)
	if !ac.Writes(p, user) {
		return ac.WriteRefused(user, p)
	}
	if !ac.GuidePage(slug) || ac.UnderBoth(user, func(u Asker) bool { return ac.writesGuide(p, u) }) {
		return msgGuideUnreadWhy.With()
	}
	if title := ac.SpaceTitleTo(p, user); title != "" {
		return MsgSpaceGuide.With(said.SpaceName(title))
	}
	return ac.WriteRefused(user, p) // taken off the space since the writes were asked
}

// ReadOnly: user sees the page slug but may not change it: a viewer, or
// anyone but who writes a guide on it (GuideRefused; ReadOnlyWhy says
// which).
// Refusals then say so (403, MsgReadOnly), as the page is there for them;
// one they can't see stays a 404.
// Open to the doors: it decides between a page to read and one to edit, for
// who sees it.
//
//zone:door
func (ac *Access) ReadOnly(user Asker, slug string) bool {
	return ac.CanSee(user, slug) && !ac.CanWrite(user, slug)
}

// NewListSpaces: the made spaces user may make a list in, by their names,
// as New list…'s For shows them: those they are in (SpacesFor) where they
// may put a list (MayPutAt: they see its tasks and write there), never by
// the account's role.
// Open to the doors: the choices of a form, only the asker's own spaces.
//
//zone:door
func (ac *Access) NewListSpaces(user Asker) []string {
	var out []string
	for _, g := range ac.SpacesFor(user) {
		if ac.MayPutAt(user, taskmodel.SpaceOwner(g)) == nil {
			out = append(out, g)
		}
	}
	return out
}

// MayWriteTasks: user may write the task files: anyone but a visitor, a
// viewer and an asker that only reads (ChangesNothing). Asked where there
// is no place to ask with: by the task store at every write
// (WriteOpenLocked, WriteBothLocked), which writes the files of several
// owners at once, so no route or tool changes a task for a viewer, whatever
// it does; and by a door before it knows which tasks or list it writes.
// Open to the doors: the question itself of who may write tasks at all,
// before a door knows which.
//
//zone:door
func (ac *Access) MayWriteTasks(user Asker) error {
	return ac.CapRefused(user, place.Place{})
}

// CapRefused: why user writes nothing at p whether or not they are in it
// to write, nil if that isn't so: a visitor, who the account's role or the
// connection caps (ChangesNothing), and who may reopen p, a closed space
// (ClosedTo). Asked
// with WriteRefused's words by the doors that write for the asker where
// they aren't in the place to write, each then asking the place its own
// way: an admin managing a space they aren't in (ManagesSpace), a member
// leaving one (who reads it alone may leave), an import's folder, said
// first whether or not they see it (CanWrite after), and their own
// registry (My tasks, their pins) through a connection not given their
// private place, which says so in its own words (LacksPrivate). Every
// other write asks Writes.
func (ac *Access) CapRefused(user Asker, p place.Place) error {
	if !ac.UnderBoth(user, func(u Asker) bool { return u.Name != store.Visitor && !ac.ChangesNothing(u) && !ac.ClosedTo(p, u) }) {
		return refusal.RefuseSaid(refusal.RefusedReadOnly, ac.WriteRefused(user, p))
	}
	return nil
}

// MayWriteTaskFiles: the task store's MayWrite: user may write task files
// at all (MayWriteTasks) and, of each of owners, those kept at its place
// (MayWriteTasksAt): a write that would change a task or a list of a space
// user only reads is refused whole, however a door came to it. The zero
// Owner (a field never set) is refused as itself (taskmodel.ErrNoOwner),
// before anything is asked of user.
func (ac *Access) MayWriteTaskFiles(user Asker, owners ...Owner) error {
	for _, o := range owners {
		if err := o.Check(); err != nil {
			return err
		}
	}
	if err := ac.MayWriteTasks(user); err != nil {
		return err
	}
	for _, o := range owners {
		if err := ac.MayWriteTasksAt(user, ac.OwnerPlace(o)); err != nil {
			return err
		}
	}
	return nil
}

// OwnPrivate: slug is a page in user's own private folder (where a new
// task defaults to private).
func (ac *Access) OwnPrivate(user Asker, slug string) bool { return ac.Own(ac.PlaceOf(slug), user) }

// InQuicknote: slug is a note in user's Notes: one in their own folder.
// Zonewiki itself and a visitor have no notes (a dated page at the top
// level, from before users, is a page like any other).
// Open to the doors: a door shows a note otherwise than a page; it is asked
// of the asker's own folder.
//
//zone:door
func (ac *Access) InQuicknote(user Asker, slug string) bool {
	return ac.IsQuicknote(slug) && ac.OwnPrivate(user, slug)
}

// SpaceTop: folder is a space's own folder or one above it, which Move
// folder… doesn't move: by its names alone (SpaceTopByName), but for
// user's own private space's folder (OwnPrivateTop), whose pages are
// theirs alone to move.
// Open to the doors: it decides whether a folder's view offers its move.
//
//zone:door
func (ac *Access) SpaceTop(user Asker, folder string) bool {
	return ac.SpaceTopByName(folder) && !ac.OwnPrivateTop(user, folder)
}

// OwnPrivateTop: folder is a private space's own folder (privateTop) and
// the space is user's own: to anyone else that is a folder of a user's,
// not there for them, so what they are answered is a missing folder's, as
// for any other of it. False of a closed one, which is no one's, and to a
// connection without user's Private. By the name's shape and the asker
// alone (SpaceTopByName is true of it too).
func (ac *Access) OwnPrivateTop(user Asker, folder string) bool {
	return ac.privateTop(folder) && ac.Own(ac.PlaceOf(folder+"/x"), user)
}

// IsQuicknote: slug is a note (place.QuicknoteRE) at the top of a
// user's private folder, their personal space's (~/alice/home/…).
// Open to the doors: it reads no page: a door shows a note otherwise than a
// page.
//
//zone:door
func (ac *Access) IsQuicknote(slug string) bool {
	return place.QuicknoteRE().MatchString(slug) && place.InUserFolder(slug) && ac.PlaceOf(slug).Personal()
}
