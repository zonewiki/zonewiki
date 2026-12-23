// Who may see and change what (docs/spec/users.md): a page, a file, a task
// or a list is seen by who is in its place (place.go: what a place is and
// where it is kept; membership.go: who is in one), and changed by who sees
// it and changes anything at all (ChangesNothing: not a viewer, not a
// connection that only reads), a guide by who writes it (GuideRefused). Every route and
// tool that shows or changes a page, a task or a list asks here (CanSee,
// CanWrite, CanSeePath, CanSeeTask, CanSeeList, CanWriteList,
// CanManageList; CanSeeInHistory for what reads the past alone), so the
// rule lives in one place.
// A write asks with what it writes (CanWrite the page, CanWriteList the
// list, Writes and MayWriteTasksAt the place), never of the user
// alone: ChangesNothing and MayWriteTasks are this file's, and each use
// outside it is on a list (access_guard_test.go).
//
// What follows from who sees what is here too: the pages and folders an
// asker sees (VisiblePages, SeenFolders, SeesIn), and a commit message with
// the paths and lists they don't see taken out (HideNames).
//
// This file, place.go and membership.go are the access files, and with
// placewords.go (how a place is said and shown) the access code. This file
// asks a place as any other code does: a place's kind and name are not read
// here, and no kept folder is put together here (access_guard_test.go).

package access

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/said"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// PublicMode: how the wiki is public now: PublicView, PublicEdit, or "" (it
// isn't: ZONE_PUBLIC unset, or the wiki not named yet, with no users to
// tell visitors from: nothing is public then).
func (ac *Access) PublicMode() string { return ac.PublicModeIn(ac.Settings()) }

// PublicModeIn: PublicMode under the settings s.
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
func (ac *Access) Writes(p place.Place, user Asker) bool {
	return ac.UnderBoth(user, func(u Asker) bool { return !ac.ChangesNothing(u) && ac.Member(p, u).Writes() })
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
func (ac *Access) CanSee(user Asker, slug string) bool { return ac.Sees(ac.PlaceOf(slug), user) }

// CanFind: user finds the page slug in a list, a search or the history
// (Finds): a page they may read (CanSee), the wiki's guide only
// where they are in the main space.
func (ac *Access) CanFind(user Asker, slug string) bool { return ac.Finds(ac.PlaceOf(slug), user) }

// CanWrite: user may change (create, edit, rename, delete) the page slug:
// the pages they may see, since everything shared is editable, but for a
// viewer (users.go: RoleViewer), who changes nothing.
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
func (ac *Access) MayMakePageIn(user Asker, folder string) bool {
	p := ac.PlaceIn(folder)
	return ac.Sees(p, user) && ac.Writes(p, user)
}

// ChangesNothing: user reads and changes nothing, whatever it is: a viewer
// (the user's role), or an asker that was let only read (an assistant's
// read-only connection). The one place that says so: Writes and
// MayWriteTasks ask it, so every write does.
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
// (they read it alone), not that the space is closed (refusedAs). The
// connection's words only to one that was let only read.
func (ac *Access) WriteRefused(user Asker, p place.Place) said.Said {
	user = ac.refusedAs(user, p)
	p = ac.listedAs(p, user)
	s := ac.SettingsUnder(user) // the title too: a new one of a space they were taken off isn't theirs to read
	user.Under = s              // what is asked below is of the same settings as the title
	switch {
	case ac.ClosedTo(p, user) && ac.closedForGood(p):
		return MsgSpaceEndedPrivate.With(spaceTitleIn(s, p))
	case ac.ClosedTo(p, user):
		return MsgSpaceEndedClosed.With(spaceTitleIn(s, p))
	case ac.archivedTo(p, user):
		return msgSpaceArchived.With(spaceTitleIn(s, p))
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
	return MsgSpaceReadsOnly.With(spaceTitleIn(s, p))
}

// refusedAs: user as WriteRefused says why they may not write at p, under
// the settings that refuse it (UnderBoth), where those take them in at p
// or close a space they may reopen (ClosedTo); else those their request
// was let in under (Since), so that who was just taken off p is told what
// they read there, by the title it had; those in effect where they weren't in
// p then either (just added to it). With no place, whose account is gone
// is put under the set it is gone from, which UnderBoth asks nothing of.
func (ac *Access) refusedAs(user Asker, p place.Place) Asker {
	as := user
	if s := since(user); s != nil && user.Under == nil {
		was := user
		was.Under = s
		if (p == place.Place{}) || ac.Member(p, was).In() {
			as = was
		}
	}
	ac.UnderBoth(user, func(u Asker) bool {
		writes := u.Name != store.Visitor && !ac.ChangesNothing(u) && !ac.ClosedTo(p, u) && (p == place.Place{} || ac.Writes(p, u))
		if !writes && (p == place.Place{} || ac.Member(p, u).In() || ac.ClosedTo(p, u)) {
			as = u
		}
		return writes
	})
	if s := ac.goneFrom(user); s != nil && p == (place.Place{}) {
		as.Under = s
	}
	return as
}

// goneFrom: the settings in effect, where user can't sign in under them
// (AccountGone); nil elsewhere, or where user is asked under a set.
func (ac *Access) goneFrom(user Asker) *people.Settings {
	if s := ac.Settings(); user.Under == nil && s != nil && s.Users != nil && AccountGone(s, user.Name) {
		return s
	}
	return nil
}

// GuideRefused: slug is a guide (guidePage) that user doesn't
// write (writesGuide): the wiki's guide is an admin's, a space's
// guide its owners', a personal space's its user's. A guide is what an
// assistant is told to follow (mcpguides.go: the wiki's guide in its
// instructions, a folder's before a write there), so whoever writes it
// steers every assistant that reads it: a member, or an assistant that
// read a prompt injection, could have them copy what they read into the
// open.
//
// Where a guide couldn't be read (a reading that failed), a page it may
// pull in is taken for one, so a write of it is refused to who doesn't
// write that guide (writesUnread), while who reads it stays as read
// (fewer pulls: fewer readers).
func (ac *Access) GuideRefused(user Asker, slug string) bool {
	return !ac.UnderBoth(user, func(u Asker) bool {
		p := ac.PlaceOf(slug)
		return (!ac.GuidePage(slug) || ac.writesGuide(p, u)) && ac.writesUnread(slug, p, u)
	})
}

// writesUnread: user may write slug (in its place p) as far as the guide
// readings that failed go: where the wiki's guide couldn't be read, a page
// of the main space's folder only who writes the wiki's guide; where the
// spaces' guides couldn't be listed, or a page one of p's guides pulls
// in couldn't be read, a page of p, where its guide steers someone
// (othersFollow), only who writes p's guides. One place's guide that
// can't be read leaves the others' pages as they are.
func (ac *Access) writesUnread(slug string, p place.Place, user Asker) bool {
	l, file := ac.Layout(), slug+".md"
	if l == place.OneStore {
		file = path.Clean(slug) + ".md" // cleaned before .md, as before the layouts; no rel is cleaned under SpaceStores
	}
	ac.GuidePulls.Lock()
	ac.keepGuidePulls()
	wikiFailed := ac.GuidePulls.reading.unreadAny()
	ac.GuidePulls.Unlock()
	ac.imports.Lock()
	ac.keepImports()
	spacesFailed := ac.imports.reading.unread(p)
	ac.imports.Unlock()
	switch {
	case wikiFailed && mayBeMains(l, file, p) && !ac.writesGuide(ac.PlaceOf(slashJoin(l.MainFolder(), GuideSlug)), user):
		return false
	case spacesFailed && othersFollow(p) && !ac.writesGuide(p, user):
		return false
	}
	return true
}

// GuidePage: slug is a guide: the wiki's (wiki-guide), a folder's
// (AGENTS.md, CLAUDE.md), or a page one of those pulls in with a line
// "@other.md" (guideText), there or not yet: what the wiki's guide pulls
// in by its place (PlaceOf: WikiGuidePulls, the one reading of it), what a
// space's guide pulls in by guideImports.
func (ac *Access) GuidePage(slug string) bool {
	clean := path.Clean(slug)
	// In any case: where file names don't tell case apart, Wiki-Guide is wiki-guide.
	if strings.EqualFold(clean, GuideSlug) || GuideFiles[strings.ToLower(path.Base(clean))+".md"] || ac.PlaceOf(slug).WikiGuide() {
		return true
	}
	// By the page's key, on a store that keeps no file as on git: the
	// pulls are read through the store, so they are there on both.
	p := ac.PagePathKey(slug)
	return p != "" && ac.guideImports()[p]
}

// othersFollow: a guide kept at p steers an assistant: the wiki's guide's,
// a space's (the main one, a made one, a personal one): what it pulls in
// is written by who writes the guide (GuideRefused). One no one sees
// steers no one.
func othersFollow(p place.Place) bool {
	return p.WikiGuide() || p.Shared() || p.ForMembers() || p.Personal()
}

// guideImports: the files the spaces' guides pull in (a folder's AGENTS.md
// or CLAUDE.md but those at the top, which are the wiki's guide's:
// WikiGuidePulls reads what that pulls in), pages of the guide's own
// place, looked up at most once a second.
func (ac *Access) guideImports() map[string]bool {
	ac.imports.Lock()
	defer ac.imports.Unlock()
	ac.keepImports()
	return ac.imports.files
}

// SpaceGuidesReading: how the spaces' guides are read (GuideReading), as
// guideImports was last read: what the check counts as theirs.
func (ac *Access) SpaceGuidesReading() GuideReading {
	ac.imports.Lock()
	defer ac.imports.Unlock()
	ac.keepImports()
	return ac.imports.reading
}

// keepImports: imports read anew where they are older than a second or
// forgotten (ForgetGuideReadings); under imports' lock. What the listing
// of the guides left out, and why, is said in the log when it changes or
// ends, not at each reading.
func (ac *Access) keepImports() {
	if ac.imports.files != nil && time.Since(ac.imports.at) < time.Second {
		return
	}
	r := ac.spaceGuidesReading()
	if was := ac.imports.reading.missed; r.missed != was {
		oplog.Logf("%s", cmp.Or(r.missed, "the guides can all be listed again"))
	}
	ac.imports.files, ac.imports.reading, ac.imports.at = r.pulled(), r, time.Now()
}

// readGuideImports: guideImports read now, not kept.
func (ac *Access) readGuideImports() map[string]bool { return ac.spaceGuidesReading().pulled() }

// spaceGuidesReading: SpaceGuidesReading read now. Read nearest first
// (PullsNearestFirst), from every space's guides at once: a guide pulls in
// only pages of its own place, so what one space's guides pull in is
// theirs alone. Where the wiki can't be listed as a whole, each part is by
// itself (EveryPart): one that fails leaves its own places unread, no
// other's. Every place is where the parts can't be told.
func (ac *Access) spaceGuidesReading() GuideReading {
	l, root, r := ac.Layout(), ac.WikiRoot(), guideReader{ac: ac, placeOf: ac.PlaceOf}
	textOf := func(file string) (string, bool) { return r.text(root, file) }
	// A space's guide: a folder's AGENTS.md or CLAUDE.md but those at the
	// top (not one straight in spaces/ itself either: no one's), where an
	// assistant follows one (othersFollow): one no one sees (a folder in
	// spaces/ of no user or space) steers no one.
	var starts []string
	guide := func(slug string) bool {
		return GuideFiles[strings.ToLower(path.Base(slug))+".md"] && strings.Contains(slug, "/") && !guideAtTop(l, slug) &&
			othersFollow(ac.PlaceOf(slug))
	}
	list := func(in storage.Scope) error {
		return ac.wikiPages().Names(context.Background(), in, func(slug string) bool {
			if guide(slug) {
				starts = append(starts, filepath.Join(root, filepath.FromSlash(slug)+".md")) // one met again by its part is the same start
			}
			return true
		})
	}
	r.keepListing(list, guide)
	// A guide pulls in only pages of its own place.
	pulls := func(from, target string) bool { return ac.samePlace(root, from, target) }
	start := map[string]bool{}
	for _, s := range starts {
		start[s] = true
	}
	return r.reading(start, PullsNearestFirst(root, starts, textOf, pulls), pulls)
}

// samePlace: the files a and b (absolute, resolved) are in the wiki
// (root, resolved) and in one place (PlaceOf of their paths from it):
// what a guide at a may pull in from b.
func (ac *Access) samePlace(root, a, b string) bool {
	ra, okA := pagefiles.RelInside(root, a)
	rb, okB := pagefiles.RelInside(root, b)
	return okA && okB && ac.PlaceOf(filepath.ToSlash(ra)) == ac.PlaceOf(filepath.ToSlash(rb))
}

// ReadOnlyWhy: why user, who sees slug, may not change it (readOnly):
// where they don't write in its place, what WriteRefused says (a visitor
// of a wiki that is public to read signs in first, a viewer changes
// nothing, nor does a connection that only reads, nobody anything of an
// ended space, who reads a space alone nothing there, and the wiki's
// guide but its admins); anyone else no guide of a space but its owners,
// nor a page that is none while a guide it may be part of can't be read,
// which keeps its owners from a guide too (writesUnread).
func (ac *Access) ReadOnlyWhy(user Asker, slug string) said.Said {
	p := ac.PlaceOf(slug)
	if !ac.Writes(p, user) {
		return ac.WriteRefused(user, p)
	}
	if !ac.GuidePage(slug) || ac.UnderBoth(user, func(u Asker) bool { return ac.writesGuide(p, u) }) {
		return msgGuideUnreadWhy.With()
	}
	if title := ac.SpaceTitleTo(p, user); title != "" {
		return MsgSpaceGuide.With(title)
	}
	return ac.WriteRefused(user, p) // taken off the space since the writes were asked
}

// ReadOnly: user sees the page slug but may not change it: a viewer, or
// anyone but who writes a guide on it (GuideRefused; ReadOnlyWhy says
// which).
// Refusals then say so (403, MsgReadOnly), as the page is there for them;
// one they can't see stays a 404.
func (ac *Access) ReadOnly(user Asker, slug string) bool {
	return ac.CanSee(user, slug) && !ac.CanWrite(user, slug)
}

// CanSeeTask: user may see the task t: who sees its place (OwnerPlace):
// everyone a shared one, a user their own, a group's members the group's
// (an admin who is none of them doesn't, as an admin sees no private page).
// The store reads only the places a user sees (Store.Owners); this is for
// what holds every user's tasks, the search index and a task found by its
// id. A visitor sees no task.
func (ac *Access) CanSeeTask(user Asker, t *Task) bool {
	return ac.SeesTasksAt(user, ac.OwnerPlace(t.Owner))
}

// SeesTasksAt: user sees the tasks and lists kept in the place p: who sees
// the place, and never a visitor, who sees no task; of a private space only
// while its file is there and read under the settings user is asked under
// (a removed space's tasks are no one's); nor anyone where they are closed
// (an ended space's: TasksClosed), its members neither. What CanSeeTask and
// CanSeeList ask, search of a place's tasks all at once, and the history
// of its task files. An Asker "" is Zonewiki itself and passes on purpose
// (its start and list renames read main's tasks); doors hand only
// accounts or the visitor.
func (ac *Access) SeesTasksAt(user Asker, p place.Place) bool {
	settings := ac.SettingsUnder(user)
	return user.Name != store.Visitor && !settings.SpaceGoneIn(p) && ac.Sees(p, user) && !settings.TasksClosed(p)
}

// CanSeeList: user may see the list l and the tasks in it: who sees its
// place, as for its tasks. To anyone else it is no list. A visitor sees no
// list. What lists, counts or names a list asks (TaskLists gives only these).
func (ac *Access) CanSeeList(user Asker, l tasksyntax.ListInfo) bool {
	return ac.SeesTasksAt(user, ac.OwnerPlace(l.Owner))
}

// CanWriteList: user may change the tasks in the list l (make, change, move
// in or out): whoever sees it and writes the tasks kept where it is
// (MayWriteTasksAt). The list itself
// (rename, delete, its settings) is CanManageList's. One place to ask, so
// that members or roles per list change this and CanSeeList, and nothing
// else.
func (ac *Access) CanWriteList(user Asker, l tasksyntax.ListInfo) bool {
	return ac.CanSeeList(user, l) && ac.MayWriteTasksAt(user, ac.OwnerPlace(l.Owner)) == nil
}

// OwnersWritten: the owners whose tasks and lists user sees and writes
// (SeesTasksAt, MayWriteTasksAt): the places a change that reaches every
// place holding a name (a tag's rename) writes text in for them. Nothing
// of a place they aren't in is written in their name.
func (ac *Access) OwnersWritten(user Asker) []Owner {
	var out []Owner
	for _, o := range ac.TaskFiles.EveryOwner() {
		if p := ac.OwnerPlace(o); ac.SeesTasksAt(user, p) && ac.MayWriteTasksAt(user, p) == nil {
			out = append(out, o)
		}
	}
	return out
}

// PinOwners: the users who see the list l (PlaceSeers of its place, as
// CanSeeList: no visitor is a user), as owners in the task store: whose
// registries may pin it, and follow it when it is renamed or let go of it
// when it is deleted, as their follows do. A disabled user's pins stay as
// they are: they see nothing until they are let in again.
func (ac *Access) PinOwners(l tasksyntax.ListInfo) []Owner {
	var out []Owner
	for _, name := range ac.PlaceSeers(ac.OwnerPlace(l.Owner)) {
		out = append(out, taskmodel.UserOwner(name))
	}
	return out
}

// CanManageList: user may change the list itself: rename it, delete it,
// set its settings. A private list is its user's; a shared one,
// its owners' (who made it: ListInfo.Owners) and its space's owners'
// (OwnsTasksAt). Whoever may write its tasks (CanWriteList) and is neither
// leaves the list as it is: among a hundred people a list isn't everyone's
// to rename or delete. An admin is no owner by being an admin: the main
// space's first list makes them its owners (admins:owns), and a space whose
// owning entries take in no one is an admin's to hand on, not everyone's to
// manage. A list called general has no owners of its own (tasksyntax.ListInfoOf reads
// none, whoever made it or renamed it so, and what an older Zonewiki wrote
// into its entry too): it is its space's owners' alone.
func (ac *Access) CanManageList(user Asker, l tasksyntax.ListInfo) bool {
	if !ac.CanWriteList(user, l) {
		return false
	}
	return l.Private() || slices.Contains(l.Owners, user.Name) || ac.OwnsTasksAt(user, ac.OwnerPlace(l.Owner))
}

// OwnsTasksAt: user owns the place p where its tasks and lists are kept,
// and writes there: one of its owners (OwnedBy, through a group or
// admins too, as a connection's limits let them), who manages every list
// kept there (CanManageList), deletes any of its tasks for good
// (mayDeleteTask) and removes anyone's comment on them (MayChangeComment);
// a user in their own place. Asked
// beside who sees the place, as Writes is, and under both sets of a
// request running across a change (UnderBoth): an owner lowered manages
// nothing from then on.
func (ac *Access) OwnsTasksAt(user Asker, p place.Place) bool {
	return ac.UnderBoth(user, func(u Asker) bool {
		return ac.MayWriteTasksAt(u, p) == nil && ac.OwnedBy(p, u)
	})
}

// NewListSpaces: the made spaces user may make a list in, by their names,
// as New list…'s For shows them: those they are in (SpacesFor) where they
// may put a list (MayPutAt: they see its tasks and write there), never by
// the account's role.
func (ac *Access) NewListSpaces(user Asker) []string {
	var out []string
	for _, g := range ac.SpacesFor(user) {
		if ac.MayPutAt(user, taskmodel.SpaceOwner(g)) == nil {
			out = append(out, g)
		}
	}
	return out
}

// MayWriteTasksAt: user may write the tasks and lists kept at p (OwnerPlace:
// a list's, a task's, a registry's), else why not: no visitor, who sees no
// task, and otherwise who writes there (Writes). Like Writes it
// is asked beside who sees the place (CanWriteList asks both), by every
// door that writes tasks there or offers to; its refusal is MayWriteTasks'.
// No one writes the tasks of a private space without its file (SpaceGoneIn),
// under the settings in effect or those the request was let in under
// (UnderBoth), so nothing goes in once Remove's settings are swapped in; a task written in
// the instant before, after its file went (TakeSpacesNow not yet run),
// still goes in, closes with the space and comes back with Only me, as at
// End. Its refusal then is goneSaid's.
func (ac *Access) MayWriteTasksAt(user Asker, p place.Place) error {
	if user.Name == store.Visitor || !ac.Writes(p, user) {
		return refusal.RefuseSaid(refusal.RefusedReadOnly, ac.WriteRefused(user, p))
	}
	if !ac.UnderBoth(user, func(u Asker) bool { return !ac.SettingsUnder(u).SpaceGoneIn(p) }) {
		return refusal.RefuseSaid(refusal.RefusedInvalid, goneSaid(p))
	}
	return nil
}

// MayWriteTasks: user may write the task files: anyone but a visitor, a
// viewer and an asker that only reads (ChangesNothing). Asked where there
// is no place to ask with: by the task store at every write
// (WriteOpenLocked, WriteBothLocked), which writes the files of several
// owners at once, so no route or tool changes a task for a viewer, whatever
// it does; and by a door before it knows which tasks or list it writes.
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
func (ac *Access) InQuicknote(user Asker, slug string) bool {
	return ac.IsQuicknote(slug) && ac.OwnPrivate(user, slug)
}

// SeesIn: user sees pages that can be in the folder or below it: the
// folder is in a place they see, or it is spaces/ itself or spaces/~
// (holdsFolders), which are no one's place but hold theirs (their private
// place where it is there for them, a group's they are in). The folder as it was
// typed: cleaned and without regard to case here, as PlaceOf takes a page.
// For a folder's watch, which covers every page below it: whether it is
// one the asker has anything of (WatchedItems).
func (ac *Access) SeesIn(user Asker, folder string) bool {
	switch top := strings.ToLower(path.Clean(folder)); {
	case ac.Sees(ac.PlaceIn(folder), user):
		return true
	case ac.holdsFolders(top):
		return ac.givenPrivate(user) || len(ac.SpacePlaces(user)) > 0
	}
	return false
}

// CanSeePath: user may see the file rel (relative to the wiki, slash-
// separated), as git names it in the history: a page by its slug, anything
// else in spaces/ (a user's uploads and tasks in spaces/~/<user>/_assets/
// and _tasks/ too) like a page there. What lies in a hidden folder no one
// sees in Zonewiki: its own files in .zone/ (the settings file, with its
// password hashes), and whatever else the history holds in one, in the
// users' folder too (spaces/~/.x/). Nor does
// anyone see what isn't a clean path (cleanPath): a slip in reading git's
// output hides a file rather than showing it.
//
// It is the rule for every door to what is on disk now; the doors that
// read the past alone (a page's versions, a version, a diff, Changes,
// Deleted Pages, a commit's message) ask CanSeeInHistory.
func (ac *Access) CanSeePath(user Asker, rel string) bool {
	// A folder with its "/" is in the place it is in without (PlaceOf
	// takes a clean rel alone under SpaceStores).
	return ac.seesPathIn(user, rel, ac.PlaceOf(strings.TrimSuffix(rel, "/")), false, "", nil)
}

// CanSeeInHistory: user may see the file rel as the history names it, for
// the doors that read the past alone (a page's versions, a version's text,
// a diff, Changes, Deleted Pages, the names in a commit's message, the news
// of a watched page): CanSeePath, but of the place the history's path is
// in (HistoryPlaceOf), which reads spaces/ in any ASCII case alone, a
// connection's limits applied as for that place now. Never asked by a
// door that shows or writes what lies on disk (CanSeePath).
func (ac *Access) CanSeeInHistory(user Asker, rel string) bool {
	return ac.seesPathIn(user, rel, ac.HistoryPlaceOf(rel), true, "", nil)
}

// CanSeeInHistoryAt: CanSeeInHistory of the version of rel the commit sha
// left (a commit that changed it, as a log lists it; or a later one): the
// same answer for every version.
func (ac *Access) CanSeeInHistoryAt(user Asker, rel, sha string) bool {
	return ac.seesPathIn(user, rel, ac.HistoryPlaceOf(rel), true, sha, nil)
}

// PastSeer: CanSeeInHistoryAt of one reader for the many files of the
// commits one door shows them (Changes, a page's History: an import's
// commit or the upgrade's holds tens of thousands, asked again on every
// page whose history holds it): each file asked as ever (seesPathIn), but
// who finds what is kept at a place (Finds), the same for every file
// kept there, asked of the place once under the settings in effect
// (under: those it was asked under; others put in effect
// while the request runs are asked anew).
type PastSeer struct {
	Ac    *Access
	Seer  Asker
	under *people.Settings
	finds map[place.Place]bool
}

// PastSeer: a PastSeer of user's.
func (ac *Access) PastSeer(user Asker) *PastSeer {
	return &PastSeer{Ac: ac, Seer: user, finds: map[place.Place]bool{}}
}

// At: CanSeeInHistoryAt(user, rel, sha).
func (ps *PastSeer) At(rel, sha string) bool {
	return ps.Ac.seesPathIn(ps.Seer, rel, ps.Ac.HistoryPlaceOf(rel), true, sha, ps.placeFinds)
}

// placeFinds: p.Finds of the reader, asked once for the settings in
// effect (without its map: every time, as CanSeeInHistoryAt asks it).
func (ps *PastSeer) placeFinds(p place.Place) bool {
	if s := ps.Ac.Settings(); ps.finds != nil && s != ps.under {
		ps.under, ps.finds = s, map[place.Place]bool{}
	}
	finds, asked := ps.finds[p]
	if !asked {
		finds = ps.Ac.Finds(p, ps.Seer)
		if ps.finds != nil {
			ps.finds[p] = finds
		}
	}
	return finds
}

// ReadsStore: the reader reads the store key whole, its pages and its
// tasks, so its history as a clone gives it: an account not disabled (no
// visitor, no name the settings don't have) that finds the store's place
// and sees its tasks (an ended space's are closed). The clone judge's
// questions of the reader (clonesStore), without its host's setting. False
// for a key no place's store has, for a wiki of one store, and for one kept
// in another store: whatever can't be told reads as not whole.
func (ps *PastSeer) ReadsStore(key storage.StoreKey) bool {
	if store.OpenerInUse() != nil || !ps.Ac.hasAccount(ps.Seer) {
		return false
	}
	p, ok := ps.Ac.storePlace(ps.Ac.SettingsUnder(ps.Seer), key)
	return ok && ps.placeFinds(p) && ps.Ac.SeesTasksAt(ps.Seer, p)
}

// seesPathIn: CanSeePath's rule, of the place p the path rel is in (as
// the history holds it: past, at the commit at, "" for every version);
// finds: p.Finds of user (nil: asked of p).
func (ac *Access) seesPathIn(user Asker, rel string, p place.Place, past bool, at string, finds func(place.Place) bool) bool {
	if !cleanPath(rel) || strings.HasPrefix(rel, ".") && strings.Contains(rel, "/") || strings.Contains(rel, "/.") {
		return false
	}
	// What a place keeps of tasks (its _tasks/), now and in the past, who
	// sees the tasks there: an ended space's members read its pages' past,
	// not its closed lists'.
	if ac.inPlaceTasks(rel, p) && !ac.SeesTasksAt(user, p) {
		return false
	}
	// A task's files: on disk who sees the task, in the space they are kept
	// in (seesTaskFilesAt); in the history who is in the space of the
	// folder by its path (seesTaskFilesPast).
	if id, ok := ac.taskFileIn(rel); ok && past {
		return ac.seesTaskFilesPast(user, rel, id, p, at)
	} else if ok {
		return ac.seesTaskFilesAt(user, id, p)
	}
	// Anything else, the main space's too, who is in its place (and the
	// wiki's guide who is in the main space as well: Finds); and what is
	// kept of tasks only who has an account (hasAccount): a visitor sees
	// no task, so no task file's history either.
	if finds == nil {
		return ac.Finds(p, user) && (!ac.inTasksFolder(rel) || ac.hasAccount(user))
	}
	return finds(p) && (!ac.inTasksFolder(rel) || ac.hasAccount(user))
}

// inPlaceTasks: rel is in the task folder of the place p (_tasks/ of its
// folder), in any case: what SeesTasksAt decides there.
func (ac *Access) inPlaceTasks(rel string, p place.Place) bool {
	owner, ok := p.TasksOwner()
	if !ok {
		return false
	}
	dir, ok := ac.WikiRel(ac.TaskFiles.Dir(owner))
	return ok && len(rel) > len(dir) && strings.EqualFold(rel[:len(dir)+1], dir+"/")
}

// seesTaskFilesAt: user may see the files of the task id kept in the
// folder of the place p (_tasks/files/<id>/ there), as they lie on disk:
// who sees the task (SeesTaskFiles), where its files are kept now
// (taskFilesOwner), and no one in any other folder (one it left, a copy
// made by hand, a carry cut off). The history is seesTaskFilesPast's.
func (ac *Access) seesTaskFilesAt(user Asker, id string, p place.Place) bool {
	owner, ok := ac.taskFilesOwner(id)
	return ok && ac.SeesTaskFiles(user, id) && p == ac.OwnerPlace(owner)
}

// CarriedWith: rel, a change of the commit whose changes are changes, is
// a task's file that went along with its task (Content.carryTaskFiles): the
// commit changed task files too, and user sees the task. An undo takes such
// a file along with the task, whose files go where it goes back to.
func (ac *Access) CarriedWith(user Asker, rel string, changes []history.FileChange) bool {
	id, ok := ac.taskFileIn(rel)
	return ok && ac.SeesTaskFiles(user, id) && slices.ContainsFunc(changes, func(c history.FileChange) bool {
		_, isTasks := ac.TaskFiles.FileOwner(c.Path)
		return isTasks
	})
}

// SeesFile: user may see the file at path (in the wiki, as the code holds
// it): CanSeePath. What a write tells its user it changed, where it changed
// files of others too (a rename's links on another user's private page, a
// tag in a list for some), is counted with it.
func (ac *Access) SeesFile(user Asker, path string) bool {
	rel, ok := pagefiles.RelInside(ac.Cfg.Data, path)
	return ok && ac.CanSeePath(user, filepath.ToSlash(rel))
}

// SeenFiles: of files (paths in the wiki), those user sees (SeesFile).
func (ac *Access) SeenFiles(user Asker, files []string) []string {
	var out []string
	for _, f := range files {
		if ac.SeesFile(user, f) {
			out = append(out, f)
		}
	}
	return out
}

// cleanPath: rel is a path as git names a file with -z (a folder: with a
// "/" after it): relative, no part between its slashes empty, "." or "..",
// no control character or backslash in it (mdtext.BadNameRune) and no
// double quote at its start. Without -z git quotes a name that holds a byte
// outside ASCII, a quote, a backslash or a control character: in double
// quotes, with backslashes ("spaces/~/alice/K\303\274ndigung.pdf"), and that
// text, read as a path, starts with no private folder: Changes showed
// other users' private files to everyone (2026-11).
func cleanPath(rel string) bool {
	if rel == "" || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `"`) {
		return false
	}
	for _, r := range rel {
		if mdtext.BadNameRune(r) {
			return false
		}
	}
	for _, part := range strings.Split(strings.TrimSuffix(rel, "/"), "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

// listChangeHidden: the commit sha of msg, which wrote the files hidden
// that user doesn't see, is about a list (mayNameList) kept where
// user doesn't see the tasks (HideNames): the place of one of those files, a space they
// aren't in, someone else's private place or the main space they aren't
// in, had a list msg names in its registry when the commit was made or
// just before (a list moved there or renamed there; one deleted from
// there). Told by the registries as the commit has them, as the names the
// lists have today may have changed since (a list renamed, deleted, its
// name given to another). Not when msg is the one Zonewiki writes for that
// list moved or made shared into a place user sees, whose registry the
// commit wrote with it (SaysListCameTo): a list moved out of a space into
// the main space is theirs to read about. Without a commit ("") any such
// file hides it. The commit v is read in its store, as the caller has it,
// never guessed from its files; a store that can't say hides it. A message about a list names it with "#"; one that names
// a space without (a group renamed) has the space's paths taken out
// instead (HideNames).
func (ac *Access) listChangeHidden(user Asker, v storage.VersionAt, msg string, hidden []string) bool {
	if !mayNameList(msg) {
		return false
	}
	unseen := ac.unseenTaskOwners(user, hidden)
	if len(unseen) == 0 {
		return false
	}
	if v.ID == "" {
		return true
	}
	ctx := context.Background()
	h, err := ac.HistoryIn(v.Store)
	var c storage.Change
	if err == nil {
		c, err = h.Change(ctx, v.ID)
	}
	if err != nil {
		return true // the history couldn't say which: hidden, as without a commit
	}
	named, ok := ac.listsNamedAt(ctx, h, c, msg, unseen) // the lists msg names that were kept where user doesn't see
	if !ok {
		return true
	}
	if len(named) == 0 {
		return false
	}
	return !ac.listCameToSeen(ctx, h, user, c, msg, named)
}

// unseenTaskOwners: the owners of the places of the files hidden whose
// tasks user doesn't see.
func (ac *Access) unseenTaskOwners(user Asker, hidden []string) []Owner {
	var unseen []Owner
	for _, f := range hidden {
		p := ac.HistoryPlaceOf(f)
		if owner, ok := p.TasksOwner(); ok && !slices.Contains(unseen, owner) && !ac.SeesTasksAt(user, p) {
			unseen = append(unseen, owner)
		}
	}
	return unseen
}

// listsNamedAt: the lists msg names that were in the registry of one of
// the owners unseen when the version c was made or just before, in its
// first parent (ok false when one of those registries couldn't be read).
func (ac *Access) listsNamedAt(ctx context.Context, h storage.History, c storage.Change, msg string, unseen []Owner) ([]string, bool) {
	// A first version has no before.
	ats := []storage.Version{c.ID}
	if len(c.Parents) > 0 {
		ats = append(ats, c.Parents[0])
	}
	var named []string
	for _, owner := range unseen {
		for _, at := range ats {
			names, ok := ac.registryAt(ctx, h, at, owner)
			if !ok {
				return nil, false
			}
			for _, l := range names {
				if NamesList(msg, l) && !slices.Contains(named, l) {
					named = append(named, l)
				}
			}
		}
	}
	return named, true
}

// listCameToSeen: msg is how Zonewiki says one of the lists named came to
// a place user sees, by its registry the version c wrote: any other
// message (a revert quoting a move into a space, an assistant's summary)
// may say more than the list's name. A merge wrote none (as git's log
// without -m listed none of its files): its message, a remote's, says
// nothing came. That check is a backstop: in a store per space no store
// holds a registry user sees beside one they don't, so the reading below
// finds nothing for a merge either; under OneStore it could. It only
// hides more, never less, and goes with OneStore.
func (ac *Access) listCameToSeen(ctx context.Context, h storage.History, user Asker, c storage.Change, msg string, named []string) bool {
	if len(c.Parents) > 1 {
		return false
	}
	for _, f := range store.FilesOf(c) {
		p := ac.HistoryPlaceOf(f.Path)
		if owner, ok := p.TasksOwner(); ok && ac.SeesTasksAt(user, p) {
			if rel, _ := ac.WikiRel(ac.TaskFiles.ListsPath(owner)); rel == f.Path {
				for _, l := range named {
					if !SaysListCameTo(msg, l, owner) {
						continue
					}
					// A registry that couldn't be read says nothing came to user.
					if names, _ := ac.registryAt(ctx, h, c.ID, owner); slices.Contains(names, l) {
						return true
					}
				}
			}
		}
	}
	return false
}

// SaysListCameTo: msg is, whole, the message Zonewiki writes for the list
// name moved to owner's place (SetListPlaceOp) or made shared there
// (ShareListOp), a message that names nothing but the list and that place.
func SaysListCameTo(msg, name string, owner Owner) bool {
	if msg == commitwords.ListMovedTo.Say(name, tasksyntax.PlaceWords(owner).String()) {
		return true
	}
	if g, ok := owner.Group(); ok {
		return msg == commitwords.ListSharedWith.Say(name, g)
	}
	return owner.Shared() && msg == commitwords.ListShared.Say(name)
}

// registryAt: the names of the lists in owner's registry as the version
// at has it (none where it has none: TextAt's ErrNotExist). ok false: the
// history couldn't say (any other error: a failed read, a damaged blob),
// or the registry doesn't parse; never read as "no lists there".
func (ac *Access) registryAt(ctx context.Context, h storage.History, at storage.Version, owner Owner) ([]string, bool) {
	rel, inWiki := ac.WikiRel(ac.TaskFiles.ListsPath(owner))
	if !inWiki {
		return nil, false
	}
	raw, err := h.TextAt(ctx, at, rel)
	if errors.Is(err, storage.ErrNotExist) {
		return nil, true
	}
	if err != nil {
		return nil, false
	}
	reg, ok := taskfiles.ParseRegistry([]byte(raw))
	if !ok || reg == nil {
		return nil, false
	}
	var names []string
	for _, l := range reg.Lists {
		names = append(names, l.Name)
	}
	return names, true
}

// VisiblePages: the pages user finds in a list (CanFind), as IterPages
// lists them, or PagesAround where a store can't be listed.
func (ac *Access) VisiblePages(user Asker) []pagefiles.PageFile {
	var out []pagefiles.PageFile
	for _, p := range ac.PagesAround(user) {
		if ac.CanFind(user, p.Slug) {
			out = append(out, p)
		}
	}
	return out
}

// VisibleSlugs: the slugs of VisiblePages, as a set.
func (ac *Access) VisibleSlugs(user Asker) map[string]bool {
	out := map[string]bool{}
	for _, p := range ac.VisiblePages(user) {
		out[p.Slug] = true
	}
	return out
}

// SeenFolders: the folders whose pages user sees, for what opens the files
// itself rather than through VisiblePages (grep_wiki's git grep, which is
// told these and no other): "" for the wiki's top and each folder at the
// top that is the main space's, where they are in it, and in spaces/ the
// folders of the places user sees (PlaceOf, which judges in lower case: a
// hand-made Spaces/~/Alice/ is alice's, and only alice's); under
// SpaceStores the folders of the stores, or of the spaces a store keeping
// the wiki whole holds, whose place they see (seenStores).
// Slash-separated, relative to the wiki, as they are on disk: the store's
// folders that hold something (Pages.Folders). Zonewiki's own folders
// (_…, .…) are none of them, and the caller leaves them out below these
// too. Listed from what is there: a folder made since isn't searched,
// rather than searched unasked. A folder that couldn't be listed (under
// SpaceStores one in a seen place's folder; of a place they don't see
// none is looked at) is the error, and none of them: what reads them
// refuses (the grep).
func (ac *Access) SeenFolders(user Asker) ([]string, error) {
	if ac.Layout() == place.SpaceStores {
		seen, err := ac.seenStores(user)
		if err != nil {
			return nil, err
		}
		for _, folder := range seen {
			if _, err := ac.wikiPages().Folders(context.Background(), folder); err != nil {
				return nil, err
			}
		}
		return seen, nil
	}
	var out []string
	main := ac.PlaceIn("") // the main space's, whose folder is the wiki's top
	if ac.Sees(main, user) {
		out = append(out, "")
	}
	top, err := ac.wikiPages().Folders(context.Background(), "")
	if err != nil {
		return nil, err
	}
	for _, name := range top {
		if p := ac.PlaceIn(name); p.Shared() {
			if ac.Sees(p, user) {
				out = append(out, name)
			}
			continue
		}
		// spaces/: its folders are places, each its own, and so are those
		// in spaces/~.
		in, err := ac.seenPlacesIn(user, name)
		if err != nil {
			return nil, err
		}
		out = append(out, in...)
	}
	return out, nil
}

// seenStores: SeenFolders under SpaceStores, the folder of each store the
// wiki is kept in (the store's table, Repositories) whose place user
// sees, by its key alone: no store is listed for it, so a store of a
// place they don't see, one that can't be listed too, is never looked at
// (a tag's rename isn't refused for it); a seen store that can't be
// listed is the error of what then lists it. The table's error where it
// refuses (before the start's scan, a scan that failed, a folder being
// taken), never no folders: the grep would answer no hits. A store that
// keeps the wiki whole (SQLite) has no such table: there they are the
// places the settings name (seenByName), so a damaged row of a place they
// don't see is never come to.
func (ac *Access) seenStores(user Asker) ([]string, error) {
	if store.OpenerInUse() != nil {
		return ac.seenByName(user)
	}
	parts, err := ac.EveryPart()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, folder := range parts {
		if ac.Sees(ac.PlaceIn(folder), user) {
			out = append(out, folder)
		}
	}
	return out, nil
}

// EveryPart: the folders of the parts of the wiki that are listed each by
// itself (storage.Under) where a listing of the whole fails, so that one
// that can't be read takes nothing from the others; A–Z, in both stores
// the same. Each is one place's folder, which PlaceIn(part)
// says: whoever is told of a part is judged by it (Sees), and nobody sees
// one that is no one's now (a private space closed, or whose file can't
// be read). On git they are the stores' folders (Repositories, those
// made); in a store that keeps the wiki whole (SQLite), whose folders
// can't be asked past a damaged row, the settings' (settingsParts). What
// lies in no part is no one's (a folder of no space's file, of no user).
// The error where they can't be told, never fewer parts: the table's
// where it refuses, the spaces' files or a user's private spaces' not
// listed, a layout without parts. The parts may change while they are
// listed: who goes by all of them asks again after (keepListing).
func (ac *Access) EveryPart() ([]string, error) {
	l := ac.Layout()
	if l != place.SpaceStores {
		return nil, errNoParts
	}
	if store.OpenerInUse() != nil {
		return settingsParts(l, ac.Settings())
	}
	repos, err := ac.Repositories()
	var out []string
	for _, r := range repos {
		out = append(out, r.Folder)
	}
	slices.Sort(out)
	return out, err
}

// settingsParts: EveryPart's folders under l as the settings s name them, a page
// there or not: the main space's, each made space's and each user's
// personal space's, and their private spaces' (PrivateFiles).
func settingsParts(l place.StoreLayout, s *people.Settings) ([]string, error) {
	unread, all := s.Spaces().MadeUnread()
	if all {
		return nil, errSpacesUnread
	}
	out := []string{l.MainFolder()}
	for _, name := range slices.Concat(s.Spaces().Names(), unread) {
		out = append(out, l.SpaceFolder(name))
	}
	for user := range s.Users {
		names, unread := s.Spaces().PrivateFiles(user)
		if unread {
			return nil, errSpacesUnread
		}
		for _, name := range append(names, "") { // "": the personal space
			if folder, ok := l.PrivateSpaceFolder(user, name); ok {
				out = append(out, folder)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// errNoParts: why EveryPart tells no parts in a layout but SpaceStores.
var errNoParts = errors.New("the wiki isn't kept in parts under this layout")

// errSpacesUnread: why no place of a user can be told.
var errSpacesUnread = errors.New("the spaces' files couldn't be listed")

// placesUnread: the error where which places are user's can't be told: the
// spaces' files couldn't be listed, or those of user's private spaces
// (PrivateUnread), which are asked of who was given Private alone: a
// connection without it sees none of them, so they stop nothing for it.
func (ac *Access) placesUnread(user Asker) error {
	owner := user.Name
	if !ac.givenPrivate(user) {
		owner = "" // of no user: the spaces' folder alone
	}
	if _, unread := ac.Settings().Spaces().PrivateUnread(owner, "home/page"); unread {
		return errSpacesUnread
	}
	return nil
}

// seenByName: the folders of the places user sees as the settings name
// them, whether a page is there or not: the main space, the made spaces
// and their own. The error where the places can't be told (placesUnread):
// never only those the rest of the settings tell of.
func (ac *Access) seenByName(user Asker) ([]string, error) {
	if err := ac.placesUnread(user); err != nil {
		return nil, err
	}
	var out []string
	for _, p := range slices.Concat([]place.Place{place.Everyone()}, ac.SpacePlaces(user), ac.PrivatePlaces(user)) {
		if folder, ok := ac.Layout().Folder(p); ok && ac.Sees(ac.PlaceIn(folder), user) { // as its pages are judged: no place of one who is no user
			out = append(out, folder)
		}
	}
	return out, nil
}

// seenPlacesIn: the folders in dir (spaces/ as on disk) whose place user sees, and those in the folders there that
// hold places' (holdsFolders: the users' folder), relative to the wiki (SeenFolders); the error of one that
// couldn't be listed.
func (ac *Access) seenPlacesIn(user Asker, dir string) ([]string, error) {
	var out []string
	inside, err := ac.wikiPages().Folders(context.Background(), dir)
	if err != nil {
		return nil, err
	}
	for _, folder := range inside {
		switch {
		case ac.holdsFolders(folder):
			in, err := ac.seenPlacesIn(user, folder)
			if err != nil {
				return nil, err
			}
			out = append(out, in...)
		case ac.Sees(ac.PlaceIn(folder), user):
			out = append(out, folder)
		}
	}
	return out, nil
}

// SeenScope: the part of the wiki user sees, for what has the store
// read it as a whole (grep_wiki, a tag's rename): the folders of
// SeenFolders, each with all below it, and where the wiki's top is one,
// the pages there but those user doesn't see (UnseenAtTop: a page named
// spaces is no one's), left out. Under SpaceStores each folder is a
// store's, whose every page is in the one place asked, so none is left
// out. No folder: the zero Scope, which reads nothing. A listing that
// failed is the error, never fewer folders or fewer pages left out: what
// reads it refuses.
func (ac *Access) SeenScope(user Asker) (storage.Scope, error) {
	folders, err := ac.SeenFolders(user)
	if err != nil {
		return storage.Scope{}, err
	}
	var in storage.Scope
	top := false
	for _, f := range folders {
		if f == "" {
			top = true
		} else {
			in = in.And(storage.Under(f))
		}
	}
	if !top {
		return in, nil
	}
	unseen, err := ac.UnseenAtTop(user)
	if err != nil {
		return storage.Scope{}, err
	}
	return in.And(storage.In("").But(unseen...)), nil
}

// UnseenAtTop: the slugs of the pages at the wiki's top user doesn't see
// ("spaces": a page named spaces is no one's), for what reads the top's
// pages itself and must leave these out (content's grep, as its scope's
// But): the store's pages there (Pages.Names of storage.In("")), none
// under SpaceStores. A listing that skipped an entry or failed is the
// error, never a shorter list: what reads the top refuses.
func (ac *Access) UnseenAtTop(user Asker) ([]string, error) {
	var out []string
	err := ac.wikiPages().Names(context.Background(), storage.In(""), func(slug string) bool {
		if !ac.CanFind(user, slug) {
			out = append(out, slug)
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// sameLength: s in small letters, each letter in its place: one whose
// small form takes another number of bytes stays as it is, so that a
// place in the result is the same place in s.
func sameLength(s string) string {
	return strings.Map(func(r rune) rune {
		if l := unicode.ToLower(r); utf8.RuneLen(l) == utf8.RuneLen(r) {
			return l
		}
		return r
	}, s)
}

// HideNames: a commit message for user, the paths in it user may not see
// as "a private page" ("a group's page", "a task's file"): a commit that
// moved a page out of a private folder, or rewrote links in one, is in the
// shared page's history too. hidden: the names of the commit's files user
// may not see (CanSeeInHistory: a message is the history's),
// as git gives them, which are taken out whole
// whatever they hold (a space, a comma, a parenthesis), and with them the
// folders such a file is in, inside its place, as a message writes a
// folder, with its "/" ("Move spaces/~/alice/how to quit/ to notes/x/" reads
// "Move a private page to notes/x/": a folder reads as a page does, and
// tells no more) or, in a commit made by hand, without it, each in
// whatever case the message has it (ReplaceName); then any other path in a private or a group's folder, or
// of a task's files (privateNameRE), with the rest of its line, as a name
// may hold anything (place.NameLineEnd).
//
// To who isn't in the main space, the main space's paths among hidden
// are taken out as well, with the folders they are in.
//
// Nor does it name a list, or a space, to who doesn't see where the
// commit wrote (listChangeHidden): a commit about a list of a space, or a
// private one, that writes something others see too (a list moved to the
// space, renamed in the pages that show it, deleted into a shared list)
// is in their history; to them it says only that a list changed. That is
// told by the commit's files and the registries as the commit has them
// (HideCommitNames; HideNames has no commit, and any such file hides it),
// as the names the lists have today may have changed since (a list
// renamed, deleted, its name given to another); and by those names too
// (spaceListNames: the main space's and those of every made space with a
// folder; one with no file is no one's), for a message read without the
// commit's files. A private space's list is hidden by the files alone.
func (ac *Access) HideNames(user Asker, msg string, hidden []string) string {
	return ac.HideCommitNames(user, storage.VersionAt{}, msg, hidden)
}

// HideCommitNames: HideNames of the message of the commit v (its store's,
// as the caller has it), whose registries as they were then tell which
// list it named (listChangeHidden). seen: the commit's files user sees,
// whose names and folders are read whole under SpaceStores (ownFiles); without
// them more is hidden, never less. Not asked for a commit made by hand
// that its reader reads as written (pages.AsWritten).
func (ac *Access) HideCommitNames(user Asker, v storage.VersionAt, msg string, hidden []string, seen ...string) string {
	if ac.listChangeHidden(user, v, msg, hidden) {
		return MsgListChangedHidden.With().String()
	}
	if ac.NamesListUnseen(user, msg) {
		return MsgListChangedHidden.With().String()
	}
	main := place.Everyone()
	inMain := ac.Sees(main, user)
	if !ac.Layout().NamesKeptDir(msg) && inMain {
		return msg
	}
	msg = replaceNames(msg, ac.hiddenNames(user, hidden, inMain))
	return ac.hidePrivateNames(user, v, msg, seen)
}

// NamesListUnseen: msg names a list of a space user sees none of, or
// may, when the spaces' lists can't be told (spaceListNames).
func (ac *Access) NamesListUnseen(user Asker, msg string) bool {
	return ac.namesListUnseen(user, msg, false)
}

// namesListUnseen: NamesListUnseen of msg; cut: it may have been cut off
// at its end, in a list's name (namedIn).
func (ac *Access) namesListUnseen(user Asker, msg string, cut bool) bool {
	if !mayNameList(msg) {
		return false
	}
	lists, ok := ac.spaceListNames()
	if !ok {
		return true // spaces/ or a registry couldn't be read: hidden, as when git can't say
	}
	// A name of lists in several places (each place's general) is
	// hidden only from who sees none of them: the commit may be about
	// the reader's.
	texts := listTexts(msg)
	for name, owners := range lists {
		if namedIn(texts, name, cut) && !slices.ContainsFunc(owners, func(o Owner) bool { return ac.SeesTasksAt(user, ac.OwnerPlace(o)) }) {
			return true
		}
	}
	return false
}

// hiddenNames: the names of the files hidden from user, and the folders
// that name them, each with what stands for it (inMain: user is in the
// main space).
func (ac *Access) hiddenNames(user Asker, hidden []string, inMain bool) map[string]string {
	l := ac.Layout()
	names := map[string]string{} // a name to hide, and what stands for it
	for _, f := range hidden {
		if p := ac.HistoryPlaceOf(f); p.Shared() && !ac.isTaskFile(f) {
			if inMain {
				continue
			}
			// A path of the main space to who isn't in it: whole, and
			// every folder it is in, with its "/" as Zonewiki writes one.
			as := l.HiddenAs(f)
			names[f], names[strings.TrimSuffix(f, ".md")] = as, as
			for i := strings.IndexByte(f, '/'); i >= 0; i = nextSlash(f, i) {
				names[f[:i+1]] = as
			}
			continue
		}
		as := l.HiddenAs(f)
		names[f], names[strings.TrimSuffix(f, ".md")] = as, as
		// The folders of a file kept in a user's or a group's folder, where
		// user doesn't see that place (hidden may hold more than that: what
		// a list of the watched pages doesn't list, and a file no one is
		// shown, a dot file, in a place of the reader's own).
		if !ac.isMainTaskFile(f) && !ac.Sees(ac.HistoryPlaceOf(f), user) {
			for _, folder := range l.FoldersWithin(f) {
				// With its "/", as Zonewiki writes a folder, and without,
				// as someone's own commit may ("moved spaces/~/alice/a b
				// into notes").
				names[folder], names[strings.TrimSuffix(folder, "/")] = as, as
			}
		}
	}
	return names
}

// replaceNames: msg with each of names replaced by what stands for it,
// and nothing after it: at the doors the names are files their reader
// sees, which only a list leaves out (CommitSaid tells a commit with a
// file its reader doesn't see in Zonewiki's words). A caller with names
// its reader may not know would leave the rest of a longer one that
// starts with one of them ("Plan (x)" after "Plan").
func replaceNames(msg string, names map[string]string) string {
	// Longest first, so that a name that starts another doesn't take part of it.
	for _, name := range slices.SortedFunc(maps.Keys(names), func(a, b string) int {
		return cmp.Or(len(b)-len(a), strings.Compare(a, b))
	}) {
		msg = ReplaceName(msg, name, names[name])
	}
	return msg
}

// hidePrivateNames: msg with each name user may not see in the commit v
// replaced, with the words it goes on in, as the wiki's layout reads a
// name: under OneStore a name in a user's or group's folder
// (hideOneStoreNames), under SpaceStores every store's word
// (hideStoreWords, the commit's files user sees, seen, and their folders
// read whole: ownFiles); under a layout that is neither, all of it.
func (ac *Access) hidePrivateNames(user Asker, v storage.VersionAt, msg string, seen []string) string {
	switch l := ac.Layout(); l {
	case place.OneStore:
		return ac.hideOneStoreNames(user, l, string(v.ID), msg)
	case place.SpaceStores:
		return ac.hideStoreWords(user, l, v, msg, l.OwnWords(msg, ac.ownFiles(user, seen))...)
	default:
		return l.HiddenAs(msg)
	}
}

// HideSourceNames: the Source trailer of the commit v (where an
// assistant said its text is from, history.CommitMark) as user may read
// it, at every door that shows it (CommitSaid): under SpaceStores each
// store's word in it hidden as in a message (hideStoreWords: a URL's own
// words of no store hide nothing, "https://host/dev/plan" still names
// dev), and all of it where it names a list of a space user doesn't see,
// as a message is hidden (NamesListUnseen), or ends in the start of such a
// name where a source's length cut it off (history.SourceMax); under
// OneStore as written, as before the stores (design-4 section 8); under a
// layout that is neither, all of it. seen: the commit's files user sees,
// read whole as in its message (HideCommitNames, ownFiles).
func (ac *Access) HideSourceNames(user Asker, v storage.VersionAt, source string, seen ...string) string {
	switch l := ac.Layout(); l {
	case place.OneStore:
		return source
	case place.SpaceStores:
		if ac.namesListUnseen(user, source, utf8.RuneCountInString(source) >= history.SourceMax) {
			return l.HiddenAs(source)
		}
		return ac.hideStoreWords(user, l, v, source, l.OwnWords(source, ac.ownFiles(user, seen))...)
	default:
		return l.HiddenAs(source)
	}
}

// hideOneStoreNames: hidePrivateNames under the layout l, OneStore: each name in a
// user's or group's folder, or of a task's files (privateNameRE), that
// user doesn't see in the commit sha, with the rest of its line
// (place.NameLineEnd).
func (ac *Access) hideOneStoreNames(user Asker, l place.StoreLayout, sha, msg string) string {
	var out strings.Builder
	last := 0
	for _, m := range privateNameRE.FindAllStringSubmatchIndex(msg, -1) {
		if m[4] < last {
			continue // in the words of a name before it
		}
		name, end := msg[m[4]:m[5]], m[5]
		out.WriteString(msg[last:m[4]])
		if ac.CanSeeInHistoryAt(user, strings.TrimSuffix(name, ".md"), sha) {
			out.WriteString(name)
		} else {
			end = place.NameLineEnd(msg, end)
			out.WriteString(l.HiddenAs(name))
		}
		last = end
	}
	return out.String() + msg[last:]
}

// hideStoreWords: hidePrivateNames under the layout l, SpaceStores. Each
// word of msg that is a store's rel (StoreWords, read by spelling alone)
// is shown only where seesStoreWord says so, and a user's folder named
// alone only to who sees it (userFolderWords); any other is replaced,
// with the rest of its line, as hiddenAs says of it, and so is a
// shown word that overlaps a hidden one ("main/dev/plan" holds
// "dev/plan"), the overlapping words replaced as one (hiddenSpans). But a
// hidden word of no store wholly inside a shown word, or starting in a URL
// whose addresses of the wiki the reader all sees (urlWords), hides
// nothing (withoutNoStoreInsideShown). Where the stores can't be told
// (HistoryKeys names none but "", as of a git wiki whose store couldn't
// be opened), no URL is told apart: every word of no store hides. On a
// store that keeps every space (store.OpenerInUse: SQLite, its one store
// "") the stores are told: each word of a URL is judged by the place it
// names (seesStoreWord), a URL of no place of the wiki read as written,
// and a word of a space or user the settings have is a store's. own: words
// of msg known to be user's to see, one of another store inside it hidden
// to its own end alone (place.StoreLayout.OwnWords).
func (ac *Access) hideStoreWords(user Asker, l place.StoreLayout, v storage.VersionAt, msg string, own ...place.JudgedWord) string {
	stores, known := map[storage.StoreKey]bool{}, false
	for _, k := range ac.HistoryKeys() {
		stores[k], known = true, known || k != "" || store.OpenerInUse() != nil
	}
	kept := ac.storeOrSpace(stores)
	var urls []place.URLSpan
	if known {
		urls = place.URLSpans(msg)
	}
	found, words := l.StoreWords(msg), append(ac.userFolderWords(user, msg), ac.urlWords(user, v, msg, urls, stores, kept)...)
	if len(found) == 0 && len(words) == 0 {
		return msg
	}
	for _, w := range found {
		words = append(words, place.JudgedWord{Word: w, Hidden: !ac.seesStoreWord(user, v, w, stores)})
	}
	words = append(words, own...)
	slices.SortStableFunc(words, func(a, b place.JudgedWord) int { return a.Word.At - b.Word.At })
	isStore := func(key string) bool { return stores[storage.StoreKey(key)] }
	if stores[""] { // one store keeps every space: a store per space there would be
		isStore = func(key string) bool {
			name, _, _ := strings.Cut(strings.TrimPrefix(key, place.UserMark+"/"), "/")
			_, known := ac.userFolderPlace(name)
			return kept(key) || known && key == l.UserFolder(name)
		}
	}
	return l.HideJudged(msg, words, isStore, urls)
}

// ownFiles: of the commit's files user sees (seen), those that lie in a
// place they see (asked here again): what its message may name as its own
// (place.StoreLayout.OwnWords). No task's file, each judged by its task.
func (ac *Access) ownFiles(user Asker, seen []string) []string {
	var out []string
	for _, f := range seen {
		if !ac.isTaskFile(f) && ac.Sees(ac.HistoryPlaceOf(f), user) {
			out = append(out, f)
		}
	}
	return out
}

// userFolderWords: the users' folders msg names alone (userFoldersIn),
// each shown only where the settings have the user and user sees their
// place, as OneStore shows spaces/~/bob; its store none.
func (ac *Access) userFolderWords(user Asker, msg string) []place.JudgedWord {
	var out []place.JudgedWord
	for _, f := range ac.userFoldersIn(msg) {
		out = append(out, place.JudgedWord{Word: f.word, Hidden: !f.known || !ac.Sees(f.of, user), Placed: true})
	}
	return out
}

// urlWords: a word over each URL of msg (urls) that holds an address of
// the wiki user doesn't see (place.URLAddressHidden), hidden, named as
// the first such address is: a store's key or a space the settings have
// ("dev", "ops" with no store: kept, storeOrSpace's) asked as its home (seesStoreWord), a
// user's folder shown only where the settings have the user and user
// sees their place. So "uploads/~alice/…", "uploads/dev/…", "spaces/…",
// "%7E/alice", "/~alice" and "(https://h/dev)" are judged as the store or
// user they name; the words of a page in it are judged as anywhere too.
// The main space with no store yet (its folder not written) is shown to
// who reads main, any other space without one to no one.
func (ac *Access) urlWords(user Asker, v storage.VersionAt, msg string, urls []place.URLSpan, stores map[storage.StoreKey]bool, kept func(key string) bool) []place.JudgedWord {
	seesKey := func(key string) bool {
		if key == place.MainSpaceName && !stores[storage.StoreKey(key)] {
			return ac.Sees(place.Everyone(), user) // main with no store yet: its readers, as its pages
		}
		return ac.seesStoreWord(user, v, place.StoreWord{Store: key, Rel: key}, stores)
	}
	j := place.AddressJudge{Kept: kept, Sees: seesKey,
		SeesUser: func(name string) bool { of, known := ac.userFolderPlace(name); return known && ac.Sees(of, user) }}
	var out []place.JudgedWord
	for _, u := range urls {
		if rel, hidden := place.URLAddressHidden(msg[u.From:u.To], j); hidden {
			out = append(out, place.JudgedWord{Word: place.StoreWord{Word: msg[u.From:u.To], At: u.From, Rel: rel}, Hidden: true, Placed: true})
		}
	}
	return out
}

// storeOrSpace: whether a key is a store's (stores), a place the settings
// name (people's Names: the main space, a made space's or a user's
// private one, "~/alice/journal", its store listed or not) or a made
// space's whose file is gone, its folder still there (UnlistedSpaces,
// asked once for the message; every key where they can't be told): a word
// seesStoreWord judges, as outside a URL ("ops/plan" with no store hidden
// from everyone).
func (ac *Access) storeOrSpace(stores map[storage.StoreKey]bool) func(key string) bool {
	unlisted := sync.OnceValues(ac.UnlistedSpaces)
	return func(key string) bool {
		if stores[storage.StoreKey(key)] || ac.Settings().Names(key) {
			return true
		}
		names, err := unlisted()
		return err != nil || slices.Contains(names, key)
	}
}

// seesStoreWord: user may be shown the word w of the message of the
// commit v: its store is one of the wiki's now (stores), user reads its
// place now (Sees, the main space's too: a visitor and a narrowed
// connection are asked), and sees the file it names in the history
// (CanSeeInHistoryAt, at v in v's own store, as now in another's, which
// has no version v). A store's key alone ("dev/") is asked as its home.
// Every failed step hides it: a store that isn't there, a rel of no
// one's place, one that isn't clean. On a wiki kept whole on a space's
// paths (SQLite's: stores holds "", which no store per space has) every
// word's store is "", its place judged as anywhere.
func (ac *Access) seesStoreWord(user Asker, v storage.VersionAt, w place.StoreWord, stores map[storage.StoreKey]bool) bool {
	key := storage.StoreKey(w.Store)
	if stores[""] {
		key = ""
	}
	if !stores[key] {
		return false
	}
	rel, at := w.Rel, ""
	if rel == w.Store {
		rel = place.IndexOf(w.Store)
	}
	if key == v.Store {
		at = string(v.ID)
	}
	return ac.Sees(ac.PlaceOf(rel), user) && ac.CanSeeInHistoryAt(user, strings.TrimSuffix(rel, ".md"), at)
}

// nextSlash: the place of the next "/" in s after the one at i, -1 for
// none.
func nextSlash(s string, i int) int {
	if j := strings.IndexByte(s[i+1:], '/'); j >= 0 {
		return i + 1 + j
	}
	return -1
}

// ReplaceName: msg with name, where it stands as a whole (no letter, digit,
// ".", "-", "_" or "/" just before or after it), as as. In whatever case
// the message writes it: PlaceOf takes Private/Alice/a for alice's as
// well, and someone's own commit may write it so. (But for the few letters
// whose small form takes another number of bytes, İ or ẞ: those are found
// as they are written, sameLength.)
func ReplaceName(msg, name, as string) string {
	if name == "" {
		return msg
	}
	// The same places in in as in msg: what is found in the one is cut
	// from the other.
	in, find := sameLength(msg), sameLength(name)
	if len(in) != len(msg) || len(find) != len(name) { // not UTF-8: as it is written
		in, find = msg, name
	}
	var out strings.Builder
	for {
		i := strings.Index(in, find)
		if i < 0 {
			break
		}
		before, _ := utf8.DecodeLastRuneInString(msg[:i])
		after, _ := utf8.DecodeRuneInString(msg[i+len(name):])
		if (i == 0 || !place.PathRune(before)) && (i+len(name) == len(msg) || !place.PathRune(after)) {
			out.WriteString(msg[:i] + as)
		} else {
			out.WriteString(msg[:i+len(name)])
		}
		msg, in = msg[i+len(name):], in[i+len(name):]
	}
	return out.String() + msg
}

// SpaceTop: folder is a space's own folder or one above it, which Move
// folder… doesn't move: by its names alone (SpaceTopByName), but for
// user's own private space's folder (OwnPrivateTop), whose pages are
// theirs alone to move.
func (ac *Access) SpaceTop(user Asker, folder string) bool {
	return ac.SpaceTopByName(folder) && !ac.OwnPrivateTop(user, folder)
}

// OwnPrivateTop: folder is a private space's own folder (privateTop) and
// the space is user's own: to anyone else that is a folder of a user's,
// not there for them, so what they are answered is a missing folder's, as
// for any other of it. False of a closed one, which is no one's, and to a
// connection without user's Private. By the name's shape and the asker alone, under
// either layout (SpaceTopByName is true of it too under SpaceStores).
func (ac *Access) OwnPrivateTop(user Asker, folder string) bool {
	return ac.privateTop(folder) && ac.Own(ac.PlaceOf(folder+"/x"), user)
}

// IsQuicknote: slug is a note (the layout's QuicknoteRE) at the top of a
// user's private folder, their personal space's (~/alice/home/… under
// SpaceStores).
func (ac *Access) IsQuicknote(slug string) bool {
	l := ac.Layout()
	return l.QuicknoteRE().MatchString(slug) && l.InUserFolder(slug) && ac.PlaceOf(slug).Personal()
}

// The task's types the access code names, package taskmodel's, under the
// wiki's names (the others are in taskalias.go).
type (
	// Task: a task as its file keeps it.
	Task = taskmodel.Task
	// Owner: whose a task or list is: everyone's, a user's or a group's; who
	// sees what it owns is OwnerPlace.
	Owner = taskmodel.Owner
)
