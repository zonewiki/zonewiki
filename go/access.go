// Who may see and change what (docs/spec/users.md): with users, a folder is
// one user's (private/<user>/, which only that user sees), a group's
// (groups/<group>/, which whoever is in the group sees) or everyone's
// (anything else); what else lies under private/ or groups/ (a page in
// private/ itself, a folder of no user, of no group's name) is seen by no
// one. Without users everyone sees everything, and private/ and groups/ are
// ordinary folders. Every route and tool that shows or changes a page asks
// here (place, canSee, canWrite, canSeePath), so the rule lives in one place.
// A write asks with what it writes (canWrite the page, canWriteList the list,
// place.writes and mayWriteTasksAt the place), never of the user alone.
// Where a place is kept is said here too: in the server's Go code no
// place's folder is put together outside this file, and a path into one
// starts from the folder this file gives (the templates' texts and the
// browser's code spell the names themselves). Elsewhere code asks for a
// place's folder (place.folder, privateFolder, userFolder, groupFolder,
// ownerFolder for the task store), whether a path is in the users' or the
// groups' folder (inUsersFolder, inGroupsFolder), and for the name of that
// folder of them all where it lists it or names it in a message
// (usersFolder, groupsFolder); the patterns that spell such a path in a
// text are here too. The routes are spelled where they are registered
// (/private, /groups/{group}, the uploads'), not built from these.
//
// This file and placewords.go are the access code: in the server's Go code
// a place's kind and name are read in them alone, and a place is made
// with its fields only here. Elsewhere code asks the place what it wants
// to know (shared, personal, forMembers, sees, own, theirs, within, folder,
// home, uploads, tasksEveryReaderSees …), gets a place from placeOf,
// placeAt, ownerPlace, taskPlace or everyone(), and says a place in words
// or marks with a function of placewords.go. What a write asks, where the
// kept folders are and who is in a place (place.member, where what a
// connection was given less is applied) are this file's alone: the guards
// hold placewords.go to them as any other file (access_guard_test.go).
package main

import (
	"cmp"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	askerpkg "zonewiki/internal/asker"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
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

// privateDir is the folder of the users' private folders.
const privateDir = "private"

// A public wiki (ZONE_PUBLIC in the deployment's settings, with users;
// docs/spec/security.md, Public wikis): whoever isn't signed in is a
// visitor, who reads the shared pages (publicView) or edits them too
// (publicEdit). A visitor reaches only the routes in visitorRoutes
// (server.go), sees no task and no private page, and makes no notes, tasks
// or uploads. The checks give such a request the user visitor, which is no
// user's name (a name has no '_'), so every rule here that asks who a user
// is answers for a visitor as for a stranger.
const (
	publicView = "view"
	publicEdit = "edit"
	visitor    = "_visitor"
	// visitorAuthor: who a visitor's commits are by.
	visitorAuthor = "anonymous"
)

// publicMode: how the wiki is public now: publicView, publicEdit, or "" (it
// isn't: ZONE_PUBLIC unset, or no users to tell visitors from).
func (wk *Wiki) publicMode() string {
	if wk.cfg.Public == "" || wk.settings().Users == nil {
		return ""
	}
	return wk.cfg.Public
}

// visitorMsg: what a visitor is told about what only users do.
const visitorMsg = "Sign in to do this: without an account you can only read this wiki."

// groupsDir is the folder of the groups' folders: groups/<group>/ holds
// the pages (and their uploads) of the group's members (docs/spec/users.md,
// Group pages).
const groupsDir = "groups"

// keptDirs: the folders whose first level names who sees what is kept in
// them (private/<user>/, groups/<group>/), as a pattern: what spells such a
// path in a text (an upload's link, a commit message) is made from it.
const keptDirs = privateDir + "|" + groupsDir

// usersFolder, groupsFolder: the folder that holds the users' private
// folders (private) and the one that holds the groups' (groups), each no
// place itself: what lies in it outside such a folder is no one's
// (placeOf). For what takes that folder as a whole: lists it (what is in
// it, what lies uncommitted there), compares with it, or names it in a
// message or a log line. A place's own folder is userFolder or
// groupFolder, never one of these with a name joined to it, and whether a
// path is in one is inUsersFolder or inGroupsFolder, never one of these
// compared with a part of it.
func usersFolder() string  { return privateDir }
func groupsFolder() string { return groupsDir }

// inUsersFolder, inGroupsFolder: the path p (slash-separated, relative to
// the wiki) is the users' folder or in it ("private", "private/alice/x"),
// or the groups' or in it: its first name is that folder's, as spelled.
// Not whose it is (placeOf, which cleans the path and folds its case):
// what asks this cleans or folds p first where it means to.
func inUsersFolder(p string) bool  { return firstName(p) == privateDir }
func inGroupsFolder(p string) bool { return firstName(p) == groupsDir }

// firstName: the first name of the slash-separated path p, all of it
// without a slash.
func firstName(p string) string {
	first, _, _ := strings.Cut(p, "/")
	return first
}

// place: whose a page or a file is, which its path alone says (where
// something is kept is who sees it): everyone's, one user's, a group's, or
// no one's. Every question about who sees what is asked of a place, so the
// answers are here and nowhere else.
//
// A place nobody named is no one's: place{}, a variable or a field left as
// it was, what a map gives for a key it doesn't have. So code that forgets
// to say whose something is shows it to nobody; what is everyone's says so
// (everyone).
type place struct {
	kind placeKind
	name string // the user (ofUser), the group (ofGroup) or the task (ofTask, its id) whose it is, else ""
}

type placeKind int

const (
	ofNoOne    placeKind = iota // the first, so a place's zero value: in private/ but in no user's folder, or in groups/ but in no group's: "private/carol/x", "private/alice" itself, "groups/x"
	ofEveryone                  // shared: outside private/ and groups/, or a wiki without users
	ofUser                      // in private/<user>/
	ofGroup                     // in groups/<group>/: its members', whoever they are now (nobody, too)
	ofTask                      // a task's files, in _tasks/files/<id>/: whoever sees the task (taskPlace; no page is there, so placeOf never says it)
)

// everyone: the shared place, everyone's: the wiki's pages outside private/
// and groups/ and its uploads in _assets/, a shared list's tasks, and all
// there is in a wiki without users.
func everyone() place { return place{kind: ofEveryone} }

// taskFilesDir: the folder of the tasks' files, a folder a task
// (_tasks/files/<id>/_assets/<file>): a file attached to a task is kept by
// the task, not by its list or its owner, so it is seen by who sees the
// task wherever the task goes (another list, a list narrowed or renamed, a
// private task shared) and nothing has to move with it.
const taskFilesDir = taskfiles.DirName + "/files"

// taskFolderRE: a task's id as a folder's name: a uuid as Zonewiki makes them, or
// what an import brought, as long as it is one plain word.
var taskFolderRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// taskPlace: the place of the files of the task id.
func taskPlace(id string) place { return place{ofTask, id} }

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

// keepsUnsaved: user may put the first file in the folder of a task no one
// has made yet (claimUnsaved): a user of the wiki who may write, whose
// private place is there for them, as such files are theirs alone until
// the task is made.
func (wk *Wiki) keepsUnsaved(user asker) bool {
	if !wk.hasPrivate(user) || wk.changesNothing(user) {
		return false
	}
	u := wk.settings().Users[user.Name]
	return u != nil && !u.Disabled
}

// placeOf: the place of the page slug, or of the file rel (slash-separated,
// relative to the wiki): private/<user>/… is that user's, groups/<group>/…
// that group's, anything else in private/ or groups/ no one's, the rest
// everyone's. A group's folder is its group's whether or not anyone is in
// the group: so what is shared never depends on who is in which group, and
// emptying a group publishes nothing. Without users nothing is private. It
// is judged as safePath opens it, cleaned ("private/bob/../alice/x" is
// alice's), and in any case: where file names don't tell case apart,
// "Private/alice" is private/alice, and so is "PRIVATE" or "groupſ" (ſ is
// an s to a case-insensitive volume, which folds case as EqualFold does).
func (wk *Wiki) placeOf(rel string) place {
	s := wk.settings()
	if s == nil || s.Users == nil { // no settings yet: a text function's test
		return everyone()
	}
	users := s.Users
	dir, rest, found := strings.Cut(path.Clean(rel), "/")
	switch {
	case !found:
		return everyone()
	case strings.EqualFold(dir, privateDir):
		dir = privateDir
	case strings.EqualFold(dir, groupsDir):
		dir = groupsDir
	default:
		return everyone()
	}
	name, _, inside := strings.Cut(strings.ToLower(rest), "/")
	switch {
	case !inside:
		return place{kind: ofNoOne}
	case dir == privateDir && users[name] != nil:
		return place{ofUser, name}
	case dir == groupsDir && groupNameRE.MatchString(name):
		return place{ofGroup, name}
	}
	return place{kind: ofNoOne}
}

// placeAt: the place whose folder (place.folder) is folder, exactly as it
// is spelled: a user's ("private/alice", of a user there is) or a group's
// ("groups/dev", a name a group can have), as a route or a link names it.
// ok false for any other folder (one that only folds to a place's,
// "private/Alice"; of no user; everyone's; no one's), and the place then
// no one's: what it gives is placeOf's answer, never a place placeOf
// wouldn't give.
func (wk *Wiki) placeAt(folder string) (place, bool) {
	if p := wk.placeOf(folder + "/x"); p.folder() != "" && p.folder() == folder {
		return p, true
	}
	return place{}, false
}

// shared: everyone's.
func (p place) shared() bool { return p.kind == ofEveryone }

// personal: one user's alone, their private place: what is kept there is
// seen by no one else and done in their name (no Discuss… on a page there,
// Make shared… from it, a note in it, a tag on it theirs alone).
func (p place) personal() bool { return p.kind == ofUser }

// forMembers: who sees it is who is in it now, whoever that is (nobody,
// too): a group's place, which has members and a name, a home page of its
// own, and the module Groups.
func (p place) forMembers() bool { return p.kind == ofGroup }

// author: who made a change found at p that Zonewiki didn't see made (a
// file written on disk, an edit from before a restart): the user of a
// personal place, the one person who writes there; "" anywhere else, where
// that is no one in particular (commitOthersDrafts commits it as
// Zonewiki's).
func (p place) author() string { return p.user() }

// listsOwner: whose lists a list's bare name means on a page kept at p, as
// the task store names an owner (ownerPlace): the user's on their private
// page, the shared ones on any other (listOnPage). So also whose rename of
// a list rewrites that page.
func (p place) listsOwner() Owner { return taskmodel.UserOwner(p.user()) }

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

// home: the slug of the place's home page, the hub of its pages: the
// wiki's own (index) for everyone's, the index of its folder for a user's
// (privateHomeSlug) and a group's (groupHomeSlug); "" for a task's files
// and no one's, which have none.
func (p place) home() string {
	switch p.kind {
	case ofEveryone:
		return "index"
	case ofUser, ofGroup:
		return p.folder() + "/index"
	}
	return ""
}

// uploads: the folder the place keeps its uploads in, relative to the
// wiki (uploadFolderGlobs): the shared _assets/ for everyone's, the
// _assets/ in its folder for a user's, a group's and a task's; ok false for
// no one's, which keeps none.
func (p place) uploads() (string, bool) {
	if p.shared() {
		return "_assets", true
	}
	if folder := p.folder(); folder != "" {
		return folder + "/_assets", true
	}
	return "", false
}

// indexName: the name a place's own search index is kept under on disk
// (retrieval.go placePath, in the folder of the groups' index files): a
// group's, read by its members' searches alone; "" for a place whose index
// stays in memory (a user's own) or that has none of its own.
func (p place) indexName() string {
	if p.kind == ofGroup && groupNameRE.MatchString(p.name) {
		return p.name
	}
	return ""
}

// user: the one user whose place it is, "" for any other place.
func (p place) user() string {
	if p.kind == ofUser {
		return p.name
	}
	return ""
}

// group: the group whose place it is, "" for any other place.
func (p place) group() string {
	if p.kind == ofGroup {
		return p.name
	}
	return ""
}

// folder: the place's folder ("private/alice", "groups/dev"), "" for the
// shared pages (the wiki itself) and for no one's.
func (p place) folder() string {
	switch p.kind {
	case ofUser:
		return userFolder(p.name)
	case ofGroup:
		return groupFolder(p.name)
	case ofTask:
		return taskFilesDir + "/" + p.name
	}
	return ""
}

// userFolder, groupFolder: the folder the user name's private pages are
// kept in ("private/alice"), and the one the group's are ("groups/dev"), by
// the name alone: for where such a folder is (a user who was removed, a
// group that is being renamed or ended, a page to be filed there), with
// users or without, the name unchecked. A folder, not a place: whose what
// is kept there is, and who sees it, is placeOf's to judge (no one's for a
// folder no group can be named as, or of no user; everyone's without
// users). privateFolder(user) is the asker's own, where they have one.
func userFolder(name string) string   { return privateDir + "/" + name }
func groupFolder(group string) string { return groupsDir + "/" + group }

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

// writes: user changes what is kept there, asked beside sees (canWrite asks
// both) and never instead of it: whoever changes anything at all
// (changesNothing: not a viewer, not a connection that only reads), in
// whichever place. Asked of the place a write goes to, by every door that
// writes there or offers to, so that who may write where is said here and
// nowhere else. A page's or a file's write asks this; a task's or a list's
// mayWriteTasksAt, which a visitor never passes.
func (p place) writes(wk *Wiki, user asker) bool { return !wk.changesNothing(user) }

// inGroup: the group's place is user's: they are in the group, and an asker
// that was given only some of its user's groups was given this one (member).
func (wk *Wiki) inGroup(user asker, group string) bool {
	return place{ofGroup, group}.member(wk, user).in()
}

// uploadedBy: a waiting upload (a markdown import's, go/imports.go) by the
// user named by is user's: only its uploader sees it, applies it or
// cancels it, not an admin, never a visitor.
func uploadedBy(user asker, by string) bool {
	return user.Name != visitor && user.Name == by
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

// canSee: user may see the page slug: a shared page, one of their own, or
// one of a group they are in.
func (wk *Wiki) canSee(user asker, slug string) bool { return wk.placeOf(slug).sees(wk, user) }

// canWrite: user may change (create, edit, rename, delete) the page slug:
// the pages they may see, since everything shared is editable, but for a
// viewer (users.go: roleViewer), who changes nothing.
func (wk *Wiki) canWrite(user asker, slug string) bool {
	p := wk.placeOf(slug)
	return p.sees(wk, user) && p.writes(wk, user) && !wk.adminsOnly(user, slug)
}

// changesNothing: user reads and changes nothing, whatever it is: a viewer
// (the user's role), or an asker that was let only read (an assistant's
// read-only connection). The one place that says so: place.writes and
// mayWriteTasks ask it, so every write does.
func (wk *Wiki) changesNothing(user asker) bool {
	return user.ReadOnly || wk.settings().isViewer(wk, user.Name)
}

// noChangeMsg: what user, who changes nothing, is told when they try: a
// visitor signs in first, a viewer is one by their role, and otherwise it
// is a connection that was let only read.
func (wk *Wiki) noChangeMsg(user asker) string {
	switch {
	case user.Name == visitor:
		return visitorMsg
	case wk.settings().isViewer(wk, user.Name):
		return readOnlyMsg
	}
	return readOnlyConnectionMsg
}

// adminsOnly: slug is a shared guide (guidePage), which with users only an
// admin changes, and user isn't one. A guide is what every user's assistant
// is told to follow (mcptools.go: the wiki's guide in its instructions, a
// folder's before a write there), so whoever writes it steers them all: an
// editor, or an assistant that read a prompt injection, could have every
// assistant copy private pages into the open. A guide in a user's own
// private folder is theirs: only their assistant reads it. Without users
// there are no admins, and the wiki's one user writes its guides.
func (wk *Wiki) adminsOnly(user asker, slug string) bool {
	s := wk.settings()
	if s.Users == nil || s.isAdmin(user.Name) {
		return false
	}
	// A group's guide steers the assistant of every member, as a shared one
	// does everyone's: an admin's too, and of those only one who is in the
	// group sees it at all (canSee).
	if p := wk.placeOf(slug); !p.shared() && !p.forMembers() {
		return false
	}
	return wk.guidePage(slug)
}

// guidePage: slug is a guide: the wiki's (wiki-guide), a folder's
// (AGENTS.md, CLAUDE.md), or a page one of those pulls in with a line
// "@other.md" (guideText), there or not yet.
func (wk *Wiki) guidePage(slug string) bool {
	clean := path.Clean(slug)
	// In any case: where file names don't tell case apart, Wiki-Guide is wiki-guide.
	if strings.EqualFold(clean, guideSlug) || guideFiles[strings.ToLower(path.Base(clean))+".md"] {
		return true
	}
	p := wk.safePath(slug)
	return p != "" && wk.guideImports()[p]
}

func (wk *Wiki) guideImports() map[string]bool {
	wk.imports.Lock()
	defer wk.imports.Unlock()
	if wk.imports.files != nil && time.Since(wk.imports.at) < time.Second {
		return wk.imports.files
	}
	root := resolvePath(wk.cfg.Data)
	files := map[string]bool{}
	var follow func(guide string, depth int)
	follow = func(guide string, depth int) {
		text, err := readText(guide)
		if err != nil || depth >= importDepth {
			return
		}
		for _, line := range mdtext.SplitLines(text) {
			m := importRE.FindStringSubmatch(strings.TrimSpace(mdtext.LineBody(line)))
			if m == nil {
				continue
			}
			target := resolvePath(filepath.Join(filepath.Dir(guide), m[1]))
			if _, ok := relInside(root, target); ok && !files[target] {
				files[target] = true
				follow(target, depth+1)
			}
		}
	}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			// Not private/: a guide there is its user's. groups/ is walked: a
			// group's guides, and what they pull in, are admins' too.
			if p != root && (strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") ||
				filepath.Dir(p) == root && strings.EqualFold(name, usersFolder())) {
				return filepath.SkipDir
			}
			return nil
		}
		if guideFiles[strings.ToLower(d.Name())] || filepath.Dir(p) == root && d.Name() == guideSlug+".md" {
			follow(p, 0)
		}
		return nil
	})
	wk.imports.files, wk.imports.at = files, time.Now()
	return files
}

// guideMsg: what an editor is told when they try to change a guide.
const guideMsg = "Only an admin of this wiki can change this page: it is a guide, which every user's assistant " +
	"follows (or a page a guide pulls in). Ask an admin of this wiki."

// groupGuideMsg: the same of a group's guide, which only an admin who is in
// the group changes.
const groupGuideMsg = "Only an admin of this wiki who is in the group can change this page: it is a guide, which the " +
	"assistant of everyone in the group follows (or a page a guide pulls in). Ask an admin to join the group."

// readOnlyWhy: why user, who sees slug, may not change it (readOnly): a
// visitor of a wiki that is public to read signs in first, a viewer changes
// nothing, nor does a connection that only reads, anyone else no guide.
func (wk *Wiki) readOnlyWhy(user asker, slug string) string {
	p := wk.placeOf(slug)
	if !p.writes(wk, user) {
		return wk.noChangeMsg(user)
	}
	if p.forMembers() {
		return groupGuideMsg
	}
	return guideMsg
}

// readOnly: user sees the page slug but may not change it: a viewer, or
// anyone but an admin on a guide (adminsOnly; readOnlyWhy says which).
// Refusals then say so (403, readOnlyMsg), as the page is there for them;
// one they can't see stays a 404.
func (wk *Wiki) readOnly(user asker, slug string) bool {
	return wk.canSee(user, slug) && !wk.canWrite(user, slug)
}

// readOnlyMsg: what a viewer is told when they try to change something
// shared.
const readOnlyMsg = "You can read this wiki but not change it: you are a viewer. Ask an admin of this wiki."

// errReadOnly: a viewer's change to something shared, refused.
var errReadOnly = refuseAs(refusedReadOnly, readOnlyMsg)

// ownerPlace: the place of the tasks and lists of owner, as the task store
// files them (Store.Dir): the shared owner's everyone's, a user's
// (Owner.User) their private place, a group's (Owner.Group) the group's:
// where a task is kept is who sees it, as for a page (placeOf). Without
// users nothing is anyone's.
func (wk *Wiki) ownerPlace(owner Owner) place {
	if wk.settings().Users == nil || owner.Shared() {
		return everyone()
	}
	if g, ok := owner.Group(); ok {
		if groupNameRE.MatchString(g) {
			return place{ofGroup, g}
		}
		return place{kind: ofNoOne}
	}
	u, _ := owner.User()
	return place{ofUser, u}
}

// ownerFolder: the folder the task store keeps owner's files in, relative
// to the wiki (Store.Folder; its _tasks/ is Store.Dir): "" for the shared
// ones (the wiki itself), a user's private folder for theirs, a group's
// for a group's. For any owner, with users or without, its name checked
// or not: who sees what is kept there is ownerPlace's question.
func ownerFolder(owner Owner) string {
	if g, ok := owner.Group(); ok {
		return groupFolder(g)
	}
	if u, ok := owner.User(); ok {
		return userFolder(u)
	}
	return ""
}

// folderOwner: whose task files a folder (relative to the wiki, two names:
// "private/alice") holds, as ownerFolder files them (Store.FolderOwner):
// a user's private folder that user's (of a name that reads as a user's,
// Owner.Private: one starting with "@" no user's), a group's that group's;
// false for any other folder. As spelled, not in any case: the store reads
// back what it wrote.
func folderOwner(folder string) (Owner, bool) {
	dir, name, _ := strings.Cut(folder, "/")
	switch {
	case name == "" || strings.Contains(name, "/"):
		return taskmodel.SharedOwner, false
	case dir == privateDir && taskmodel.UserOwner(name).Private():
		return taskmodel.UserOwner(name), true
	case dir == groupsDir:
		return taskmodel.GroupOwner(name), true
	}
	return taskmodel.SharedOwner, false
}

// canSeeTask: user may see the task t: who sees its place (ownerPlace):
// everyone a shared one, a user their own, a group's members the group's
// (an admin who is none of them doesn't, as an admin sees no private page).
// The store reads only the places a user sees (Store.Owners); this is for
// what holds every user's tasks, the search index and a task found by its
// id. A visitor sees no task.
func (wk *Wiki) canSeeTask(user asker, t *Task) bool {
	return wk.seesTasksAt(user, wk.ownerPlace(t.Owner))
}

// seesTasksAt: user sees the tasks and lists kept in the place p: who sees
// the place, and never a visitor, who sees no task. What canSeeTask and
// canSeeList ask, and search of a place's tasks all at once.
func (wk *Wiki) seesTasksAt(user asker, p place) bool {
	return user.Name != visitor && p.sees(wk, user)
}

// canSeeList: user may see the list l and the tasks in it: who sees its
// place, as for its tasks. To anyone else it is no list. A visitor sees no
// list. What lists, counts or names a list asks (taskLists gives only these).
func (wk *Wiki) canSeeList(user asker, l ListInfo) bool {
	return wk.seesTasksAt(user, wk.ownerPlace(l.Owner))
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

// canWriteList: user may change the tasks in the list l (make, change, move
// in or out): whoever sees it and writes the tasks kept where it is
// (mayWriteTasksAt). The list itself
// (rename, delete, its settings) is canManageList's. One place to ask, so
// that members or roles per list change this and canSeeList, and nothing
// else.
func (wk *Wiki) canWriteList(user asker, l ListInfo) bool {
	return wk.canSeeList(user, l) && wk.mayWriteTasksAt(user, wk.ownerPlace(l.Owner)) == nil
}

// canManageList: user may change the list itself: rename it, delete it,
// set its settings. A private list is its user's; a shared one, with users,
// its owners' (who made it: ListInfo.Owners) and every admin's. Whoever may
// write its tasks (canWriteList) and is neither leaves the list as it is:
// among a hundred people a list isn't everyone's to rename or delete.
// Without users, and in a wiki that has no admin (from before roles),
// whoever may write may manage, as before.
func (wk *Wiki) canManageList(user asker, l ListInfo) bool {
	if !wk.canWriteList(user, l) {
		return false
	}
	s := wk.settings()
	if l.Private() || s.Users == nil || !s.hasAdmin() {
		return true
	}
	return slices.Contains(l.Owners, user.Name) || s.isAdmin(user.Name)
}

// mayWriteTasksAt: user may write the tasks and lists kept at p (ownerPlace:
// a list's, a task's, a registry's), else why not: no visitor, who sees no
// task, and otherwise who writes there (place.writes). Like place.writes it
// is asked beside who sees the place (canWriteList asks both), by every
// door that writes tasks there or offers to; its refusal is mayWriteTasks'.
func (wk *Wiki) mayWriteTasksAt(user asker, p place) error {
	switch {
	case user.Name == visitor:
		return refuseAs(refusedReadOnly, visitorMsg)
	case !p.writes(wk, user):
		return refuseAs(refusedReadOnly, wk.noChangeMsg(user))
	}
	return nil
}

// mayWriteTasks: user may write the task files: anyone but a visitor, a
// viewer and an asker that only reads (changesNothing). Asked where there
// is no place to ask with: by the task store at every write
// (writeOpenLocked, writeBothLocked), which writes the files of several
// owners at once, so no route or tool changes a task for a viewer, whatever
// it does; and by a door before it knows which tasks or list it writes.
func (wk *Wiki) mayWriteTasks(user asker) error {
	if user.Name == visitor {
		return refuseAs(refusedReadOnly, visitorMsg)
	}
	if wk.changesNothing(user) {
		return refuseAs(refusedReadOnly, wk.noChangeMsg(user))
	}
	return nil
}

// ownPrivate: slug is a page in user's own private folder (where a new
// task defaults to private).
func (wk *Wiki) ownPrivate(user asker, slug string) bool { return wk.placeOf(slug).own(wk, user) }

// inQuicknote: slug is a note in user's Notes: any note without
// users or for Zonewiki itself (user ""), with users only one in their own folder
// (a note from before users, at the top level, is a page like any other).
func (wk *Wiki) inQuicknote(user asker, slug string) bool {
	if !wk.isQuicknote(slug) {
		return false
	}
	return wk.privateFolder(user) == "" || wk.ownPrivate(user, slug)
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

// seesIn: user sees pages that can be in the folder or below it: the
// folder is in a place they see, or it is the users' or the groups' folder
// itself, which is no one's place but holds theirs (their private place
// where it is there for them, a group's they are in). The folder as it was
// typed: cleaned and without regard to case here, as placeOf takes a page.
// For a folder's watch, which covers every page below it: whether it is
// one the asker has anything of (watchedItems).
func (wk *Wiki) seesIn(user asker, folder string) bool {
	switch top := strings.ToLower(path.Clean(folder)); {
	case wk.canSee(user, folder+"/page"):
		return true
	case top == usersFolder():
		return wk.hasPrivate(user)
	case top == groupsFolder():
		return len(wk.groupPlaces(user)) > 0
	}
	return false
}

// noPrivateMsg: what such an asker is told when it would make or change
// something private.
const noPrivateMsg = "This connection wasn't given your private pages, notes and tasks, so it can make none: " +
	"what it made there it couldn't see again. Use a shared page or a shared list (a task without a list goes to the private Inbox)."

// canSeePath: user may see the file rel (relative to the wiki, slash-
// separated), as git names it in the history: a page by its slug, anything
// else in private/ (a user's uploads and tasks in private/<user>/_assets/
// and _tasks/ too) like a page there. What lies in a hidden folder no one
// sees in Zonewiki: its own files in .zone/ (the settings file, with its
// password hashes), and whatever else the history holds in one. Nor does
// anyone see what isn't a clean path (cleanPath): a slip in reading git's
// output hides a file rather than showing it.
func (wk *Wiki) canSeePath(user asker, rel string) bool {
	if !cleanPath(rel) || strings.HasPrefix(rel, ".") && strings.Contains(rel, "/") || strings.Contains(rel, "/.") {
		return false
	}
	if p := wk.placeOf(rel); !p.shared() {
		return p.sees(wk, user)
	}
	// A task's files: who sees the task.
	if rest, ok := strings.CutPrefix(rel, taskFilesDir+"/"); ok {
		if id, _, inFolder := strings.Cut(rest, "/"); inFolder && !wk.seesTaskFiles(user, id) {
			return false
		}
	}
	// A visitor sees no task, so no task file's history either.
	return user.Name != visitor || !strings.HasPrefix(rel, taskfiles.DirName+"/")
}

// seesFile: user may see the file at path (in the wiki, as the code holds
// it): canSeePath. What a write tells its user it changed, where it changed
// files of others too (a rename's links on another user's private page, a
// tag in a list for some), is counted with it.
func (wk *Wiki) seesFile(user asker, path string) bool {
	rel, ok := relInside(wk.cfg.Data, path)
	return ok && wk.canSeePath(user, filepath.ToSlash(rel))
}

// seenFiles: of files (paths in the wiki), those user sees (seesFile).
func (wk *Wiki) seenFiles(user asker, files []string) []string {
	var out []string
	for _, f := range files {
		if wk.seesFile(user, f) {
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
// quotes, with backslashes ("private/alice/K\303\274ndigung.pdf"), and that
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

// namesList: msg names the list name as commit messages do ("#hiring"), as
// a whole word ("#hiring-2" is another list).
func namesList(msg, name string) bool {
	for rest := msg; ; {
		i := strings.Index(rest, "#"+name)
		if i < 0 {
			return false
		}
		rest = rest[i+1+len(name):]
		if r, _ := utf8.DecodeRuneInString(rest); rest == "" || !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_') {
			return true
		}
	}
}

// strayPrivate: what lies in private/ outside every user's folder (seen by
// no one), for a warning at start: a user's folder whose user was removed,
// or a page put in private/ itself.
func (wk *Wiki) strayPrivate() []string {
	if wk.settings().Users == nil {
		return nil
	}
	entries, _ := os.ReadDir(filepath.Join(wk.cfg.Data, privateDir))
	var stray []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if !e.IsDir() || wk.settings().Users[strings.ToLower(e.Name())] == nil {
			stray = append(stray, privateDir+"/"+e.Name())
		}
	}
	return stray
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

// visiblePages: the pages user may see, as iterPages lists them.
func (wk *Wiki) visiblePages(user asker) []PageFile {
	var out []PageFile
	for _, p := range wk.iterPages() {
		if wk.canSee(user, p.Slug) {
			out = append(out, p)
		}
	}
	return out
}

// visibleSlugs: the slugs of visiblePages, as a set.
func (wk *Wiki) visibleSlugs(user asker) map[string]bool {
	out := map[string]bool{}
	for _, p := range wk.visiblePages(user) {
		out[p.Slug] = true
	}
	return out
}

// seenFolders: the folders whose pages user sees, for what opens the files
// itself rather than through visiblePages (grep_wiki's git grep, which is
// told these and no other): "" for the wiki's top (a page there is
// everyone's), each folder at the top that is everyone's, and in private/
// and groups/ the folders of the places user sees (placeOf, which judges
// in lower case: a hand-made Private/Alice/ is alice's, and only alice's).
// Slash-separated, relative to the wiki, as they are on disk. Zonewiki's own
// folders (_…, .…) are none of them, and the caller leaves them out below
// these too. Listed from what is there: a folder made since isn't searched,
// rather than searched unasked.
func (wk *Wiki) seenFolders(user asker) []string {
	out := []string{""}
	top, _ := os.ReadDir(wk.cfg.Data)
	for _, e := range top {
		name := e.Name()
		if !e.IsDir() || strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") {
			continue
		}
		if wk.placeOf(name + "/page").shared() {
			out = append(out, name)
			continue
		}
		// private/ or groups/: its folders are places, each its own.
		inside, _ := os.ReadDir(filepath.Join(wk.cfg.Data, name))
		for _, f := range inside {
			if folder := name + "/" + f.Name(); f.IsDir() && wk.placeOf(folder+"/page").sees(wk, user) {
				out = append(out, folder)
			}
		}
	}
	return out
}

// privateNameRE: a page's or file's path in private/ as a commit message
// names it ("Move private/alice/2026-…_idea into the wiki as ideas/x"), at
// the start of a path, not inside one ("notprivate/x", "notes/private/x"):
// group 2, after group 1. Its letters are any script's ("Gehälter"). A
// group's and a task's files likewise ("Upload
// _tasks/files/<id>/_assets/scan.png": the task's id and the file's name).
// In any case: placeOf judges a path in lower case, so "Private/alice/x" (a
// folder made by hand) is alice's too, and is named to no one else either.
var privateNameRE = regexp.MustCompile(`(?i)(^|[^` + nameClass + `./-])((?:` + keptDirs + `|` + taskFilesDir + `)/[` + nameClass + `./-]*[` + nameClass + `/])`)

// nameClass: the letters, digits and marks of a path's name in a commit
// message (inside a regex's brackets), with "_".
const nameClass = `\p{L}\p{N}\p{M}_`

// nameGoesOn: after a path privateNameRE found in a commit message, at a
// space, the name goes on: an upload's name may hold spaces ("Upload
// private/alice/_assets/Arztbrief März.pdf"), so the words after it are
// its until one that goes on with Zonewiki's message (" to ", " (MCP)" …).
func nameGoesOn(rest string) bool {
	if !strings.HasPrefix(rest, " ") || len(rest) < 2 {
		return false
	}
	for _, w := range []string{"to ", "into ", "as ", "and ", "in ", "from ", "("} {
		if strings.HasPrefix(rest[1:], w) {
			return false
		}
	}
	return true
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

// pathRune: r may be part of a path's name, as privateNameRE reads one.
func pathRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || strings.ContainsRune("_./-", r)
}

// namesKeptDir: msg may name a path in a private or a group's folder, or a
// task's file.
func namesKeptDir(msg string) bool {
	low := strings.ToLower(msg)
	return strings.Contains(low, privateDir+"/") || strings.Contains(low, groupsDir+"/") || strings.Contains(low, taskFilesDir+"/")
}

// The other ways a user's or a group's folder is spelled in a text, as
// patterns, each beside what reads it.
var (
	// privateUploadRE: a link's target that is an upload kept in a user's or
	// a group's folder (uploadFile): the folder of folders, the user or
	// group, the file.
	privateUploadRE = regexp.MustCompile(`^/(` + keptDirs + `)/([^/\\]+)/_assets/([^/\\]+)$`)
	// ownUploadRE: a link to an upload kept in a user's or a group's folder
	// (uploadURL), in a page's text: group 1 the folder of folders (private,
	// groups), group 2 the user or group, group 3 the file (shareUploads).
	ownUploadRE = regexp.MustCompile(`/(` + keptDirs + `)/([a-z0-9-]+)/_assets/([^\s)"'<>/]+)`)
	// spacedUploadRE: a link to an upload written with the file's name as it
	// is, spaces and all: `[Deck](/_assets/My Deck.pdf)`, which markdown
	// reads as text, not a link (encodeUploadLinks). The editor wrote such
	// links for every attached file with a space in its name, until
	// uploadURL encoded them. Group 2 is the target, up to the file's
	// extension before the closing bracket.
	spacedUploadRE = regexp.MustCompile(`(\]\()(/(?:(?:` + keptDirs + `)/[a-z0-9-]+/)?_assets/[^\n<>"]*?\.[A-Za-z0-9]{1,8})(\))`)
	// quicknoteRE: a note's slug, at the wiki's top level or at the top of
	// a user's private folder (isQuicknote checks the user); the first group
	// is its timestamp.
	quicknoteRE = regexp.MustCompile(`^(?:` + privateDir + `/[a-z0-9-]+/)?(\d{4}-\d{2}-\d{2}_` +
		`\d{2}-\d{2}-\d{2})_(.+)$`)
)

// uploadFolderGlobs: where the uploads are kept, as globs of folders in the
// wiki (what git is told to store whole, noDeltaForUploads): the shared
// ones, every user's and every group's in their folders, every task's.
func uploadFolderGlobs() []string {
	return []string{"_assets", privateDir + "/*/_assets", groupsDir + "/*/_assets", taskFilesDir + "/*/_assets"}
}

// taskFile: rel is a task's file (_tasks/files/<id>/…), whose place is the
// task's (seesTaskFiles), not the folder's.
func taskFile(rel string) bool { return strings.HasPrefix(strings.ToLower(rel), taskFilesDir+"/") }

// hiddenAs: what a commit message says for a path user may not see.
func hiddenAs(name string) string {
	switch {
	case strings.HasPrefix(strings.ToLower(name), groupsDir+"/"):
		return "a group's page"
	case taskFile(name):
		return "a task's file"
	}
	return "a private page"
}

// hideNames: a commit message for user, the paths in it user may not see
// as "a private page" ("a group's page", "a task's file"): a commit that
// moved a page out of a private folder, or rewrote links in one, is in the
// shared page's history too. hidden: the names of the commit's files user
// may not see (canSeePath), as git gives them, which are taken out whole
// whatever they hold (a space, a comma, a parenthesis), and with them the
// folders such a file is in, inside its place, as a message writes a
// folder, with its "/" ("Move private/alice/how to quit/ to notes/x/" reads
// "Move a private page to notes/x/": a folder reads as a page does, and
// tells no more) or, in a commit made by hand, without it, each in
// whatever case the message has it (replaceName); then any other path in a private or a group's folder, or
// of a task's files (privateNameRE, its name going on past a space as
// nameGoesOn says).
//
// Nor does it name a group's list to who is none of the group: a commit
// about one that writes something everyone sees too (a list moved to the
// group, renamed in the pages that show it) is in everyone's history; to
// anyone else it says only that a group's list changed.
func (wk *Wiki) hideNames(user asker, msg string, hidden []string) string {
	if wk.settings().Users == nil {
		return msg
	}
	if strings.Contains(msg, "#") {
		for name, group := range wk.groupListNames() {
			if namesList(msg, name) && !wk.inGroup(user, group) {
				return "A group's list changed"
			}
		}
	}
	if !namesKeptDir(msg) {
		return msg
	}
	names := map[string]string{} // a name to hide, and what stands for it
	for _, f := range hidden {
		if wk.placeOf(f).shared() && !taskFile(f) {
			continue
		}
		as := hiddenAs(f)
		names[f], names[strings.TrimSuffix(f, ".md")] = as, as
		// The folders of a file kept in a user's or a group's folder, where
		// user doesn't see that place (hidden may hold more than that: what
		// a list of the watched pages doesn't list, and a file no one is
		// shown, a dot file, in a place of the reader's own).
		if !taskFile(f) && !wk.placeOf(f).sees(wk, user) {
			for _, folder := range foldersWithin(f) {
				// With its "/", as Zonewiki writes a folder, and without,
				// as someone's own commit may ("moved private/alice/a b
				// into notes").
				names[folder], names[strings.TrimSuffix(folder, "/")] = as, as
			}
		}
	}
	// Longest first, so that a name that starts another doesn't take part of it.
	for _, name := range slices.SortedFunc(maps.Keys(names), func(a, b string) int {
		return cmp.Or(len(b)-len(a), strings.Compare(a, b))
	}) {
		msg = replaceName(msg, name, names[name])
	}
	var out strings.Builder
	last := 0
	for _, m := range privateNameRE.FindAllStringSubmatchIndex(msg, -1) {
		if m[4] < last {
			continue // in the words of a name before it
		}
		name, end := msg[m[4]:m[5]], m[5]
		out.WriteString(msg[last:m[4]])
		if wk.canSeePath(user, strings.TrimSuffix(name, ".md")) {
			out.WriteString(name)
		} else {
			for nameGoesOn(msg[end:]) {
				next := strings.IndexByte(msg[end+1:], ' ')
				if next < 0 {
					next = len(msg) - end - 1
				}
				end += 1 + next
			}
			out.WriteString(hiddenAs(name))
		}
		last = end
	}
	return out.String() + msg[last:]
}

// foldersWithin: the folders a file kept in a user's or a group's folder
// is in, below that folder (the place's own is its user's or group's name,
// which privateNameRE takes whole), each with its "/" as a commit message
// writes a folder: of private/alice/a b/c/d.md, private/alice/a b/ and
// private/alice/a b/c/.
func foldersWithin(file string) []string {
	var folders []string
	depth := 0
	for i := 0; i < len(file); i++ {
		if file[i] == '/' {
			if depth++; depth > 2 {
				folders = append(folders, file[:i+1])
			}
		}
	}
	return folders
}

// replaceName: msg with name, where it stands as a whole (no letter, digit,
// ".", "-", "_" or "/" just before or after it), as as. In whatever case
// the message writes it: placeOf takes Private/Alice/a for alice's as
// well, and someone's own commit may write it so. (But for the few letters
// whose small form takes another number of bytes, İ or ẞ: those are found
// as they are written, sameLength.)
func replaceName(msg, name, as string) string {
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
		if (i == 0 || !pathRune(before)) && (i+len(name) == len(msg) || !pathRune(after)) {
			out.WriteString(msg[:i] + as)
		} else {
			out.WriteString(msg[:i+len(name)])
		}
		msg, in = msg[i+len(name):], in[i+len(name):]
	}
	return out.String() + msg
}
