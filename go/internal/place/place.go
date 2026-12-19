// What a place is, its kinds, and where it is kept: the folders of places,
// the folders where they were kept before spaces/, and the patterns that
// spell a path into one in a text (docs/spec/users.md).

package place

import (
	"path"
	"regexp"
	"strings"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// SpacesDir is the folder of the places' folders: spaces/~/<user>/ holds a
// user's private pages, spaces/<group>/ a group's (docs/spec/users.md,
// Private pages, Group pages). A group's name never starts with "~"
// (GroupNameRE), so the users' folder is never a group's, whatever the
// two are called.
const SpacesDir = "spaces"

// UserMark: the name of the folder in spaces/ that holds the users'
// folders (spaces/~/alice/), the first letter of a personal space's name
// in an address ("~alice", AddressedFolder), and the one name a page's
// path may hold it as (UserMarkPlaced, mdtext.ToSlug).
const UserMark = "~"

// UsersDir: the folder of the users' folders, spaces/~: no place itself,
// what lies in it outside a user's folder is no one's (PlaceOf). Its own
// folder rather than beside the made spaces' in spaces/, so that a commit
// in one space rewrites a small tree, not one with an entry per user.
const UsersDir = SpacesDir + "/" + UserMark

// FormerUsersFolder, FormerGroupsFolder: the folders at the wiki's top
// where Zonewiki 0.7 kept a user's pages (private/<user>/) and a group's
// (groups/<group>/), by their names: for the start that refuses a wiki of
// format 0 or 1 that holds them (StartKind) and noshare's folders named
// there (FormerPathNow). No place's folder now: what lies there, and what
// the history holds there, is the main space's as any path at the top
// (PlaceOf).
func FormerUsersFolder() string { return "private" }

// FormerGroupsFolder: the groups' folder before spaces/, as
// FormerUsersFolder says the users'.
func FormerGroupsFolder() string { return "groups" }

// MainFolder: the main space's folder, relative to the wiki: "" today, the
// wiki's top. Code that means the main space's folder says this (or asks
// Place.Shared), never a literal "", which no one's place also had once.
func MainFolder() string { return "" }

// MainHolds: the path rel (slash-separated, relative to the wiki) is in
// the main space's folder, by its names alone: today every path whose
// first name isn't spaces (SpacesFolder) in any case EqualFold folds
// ("Spaces", "ſpaces"), the name spaces itself not either. The one rule
// of "this is the main space's" by path; what it doesn't hold, and no
// space holds, is no one's (PlaceOf). rel as the caller has it: a page's
// name at the top without ".md".
func MainHolds(rel string) bool {
	first, _, _ := strings.Cut(rel, "/")
	return !strings.EqualFold(first, SpacesDir)
}

// SpacesFolder: the folder that holds the users' and the groups' folders
// (spaces), no place itself: what lies in it outside such a folder is no
// one's (PlaceOf). For what takes that folder as a whole: lists it (what is
// in it, what lies uncommitted there), compares with it, or names it in a
// message or a log line. A place's own folder is UserFolder or
// SpaceFolder, never this with a name joined to it, and whether a path
// is in one is InUserFolder or InSpaceFolder, never this compared with a
// part of it.
func SpacesFolder() string { return SpacesDir }

// InUserFolder, InSpaceFolder: the path p (slash-separated, relative to the
// wiki) is in a user's folder ("spaces/~/alice/x", "spaces/~/alice"), or in
// a group's ("spaces/dev/x"): it starts with spaces/~/ and a name, as
// spelled, or its first name is spaces and its second is there and doesn't
// start with "~". Not whose it is (PlaceOf, which cleans the path, folds
// its case and knows the users): what asks this cleans or folds p first
// where it means to.
func InUserFolder(p string) bool {
	user, ok := strings.CutPrefix(p, UsersDir+"/")
	return ok && user != "" && !strings.HasPrefix(user, "/")
}

// InSpaceFolder: p is in a made space's folder, as InUserFolder says of a
// user's.
func InSpaceFolder(p string) bool {
	dir, rest, _ := strings.Cut(p, "/")
	return dir == SpacesDir && rest != "" && !strings.HasPrefix(rest, UserMark)
}

// UserMarkPlaced: every "~" in the path p (slash-separated, cleaned) is
// the users' folder, the whole of the second name under spaces/ (in any
// case of spaces, as PlaceOf reads it): a page's or a folder's name holds
// it nowhere else (SafePath, IterPages; mdtext.ToSlug makes no other),
// named or not, so "spaces/~alice/x" is refused. And what is in
// that folder is a user's name that would be opened without it: not empty
// ("spaces/~//x" cleaned), nor starting with "_" ("spaces/~/_x"), as
// Zonewiki's own folders do, which SafePath opens and IterPages lists
// nothing in.
func UserMarkPlaced(p string) bool {
	if !strings.Contains(p, UserMark) {
		return true
	}
	dir, rest, _ := strings.Cut(p, "/")
	mark, after, inside := strings.Cut(rest, "/")
	if !strings.EqualFold(dir, SpacesDir) || mark != UserMark || strings.Contains(after, UserMark) {
		return false
	}
	user, _, _ := strings.Cut(after, "/")
	return !inside || user != "" && !strings.HasPrefix(user, "_") && !strings.HasPrefix(user, ".")
}

// Place: whose a page or a file is, which its path alone says (where
// something is kept is who sees it): everyone's, one user's, a made
// space's (a group's folder among them), or no one's. Every question about who sees what is asked of a place, so the
// answers are here and nowhere else.
//
// A place nobody named is no one's: place{}, a variable or a field left as
// it was, what a map gives for a key it doesn't have. So code that forgets
// to say whose something is shows it to nobody; what is everyone's says so
// (everyone).
type Place struct {
	Kind PlaceKind // whose it is: no one's, everyone's, a user's, a group's or a task's
	Name string    // the user (OfUser), the group (OfSpace) or the task (OfTask, its id) whose it is, else ""
	// Space: of a user's place, the private space's name, its folder
	// spaces/~/<user>/<space>; "" for the personal space, spaces/~/<user>,
	// and for every other kind. Who is in it is the personal space's
	// question alone (MembersIn reads Kind and Name), so a private space is
	// seen by its user alone, as everything of their folder is.
	Space string
}

// PlaceKind: whose a place is: no one's, everyone's, a user's, a group's, or
// a task's files'. Read only in place.go, membership.go and placewords.go;
// elsewhere code asks the place what it wants to know (Place.Personal,
// Place.Shared …).
type PlaceKind int

const (
	OfNoOne    PlaceKind = iota // the first, so a place's zero value: in spaces/ but in no user's folder nor a group's ("spaces/~/carol/x", "spaces/~/alice" itself, "spaces/~/x", "spaces/~alice/x", "spaces/x_y/z"), or the name spaces itself
	OfEveryone                  // shared: outside spaces/
	OfUser                      // in spaces/~/<user>/
	OfSpace                     // in spaces/<name>/: a made space's, whoever its file's list takes in now (nobody, too; with no file, nobody)
	OfTask                      // a task's files, in _tasks/files/<id>/: whoever sees the task (PlaceOfTask; no page is there, so PlaceOf never says it)
	OfGuide                     // the wiki's guide (wiki-guide, the AGENTS.md and CLAUDE.md at the top, what they pull in): a place of its own, every user reads it, admins write it
)

// Everyone: the shared place, everyone's: the wiki's pages outside spaces/
// and its uploads in _assets/, a shared list's tasks.
func Everyone() Place { return Place{Kind: OfEveryone} }

// TaskFilesDir: the folder of the tasks' files in a space's folder, a
// folder a task (_tasks/files/<id>/_assets/<file>; spaces/dev/_tasks/files/…
// for a task of dev): a file attached to a task is kept in the task's
// space (TaskFilesFolder; a new task's dialog's in its uploader's own until
// the task is made), seen by who sees the task, and goes with it to
// another space (Content.carryTaskFiles). Its address stays this one,
// /_tasks/files/<id>/_assets/<file>, wherever the task is: the route finds
// the file by the task (Wiki.KeptFolder), so no task's text names a space.
const TaskFilesDir = taskfiles.DirName + "/files"

// TaskFilesFolder: the folder the files of the task id of owner are kept
// in, relative to the wiki: _tasks/files/<id> in owner's folder
// (OwnerFolder: the main space's at the wiki's top).
func TaskFilesFolder(owner taskmodel.Owner, id string) string {
	return path.Join(OwnerFolder(owner), TaskFilesDir, id)
}

// PlaceOfTask: the place of the files of the task id.
func PlaceOfTask(id string) Place { return Place{Kind: OfTask, Name: id} }

// SpaceName: name can be a made space's, the name of its folder in
// spaces/ and of its file in .zone/spaces/: as a group's may be
// (GroupNameRE), but none of the words that stand for a place or an entry
// wherever a space is named (private, main, everyone, admins), nor shared,
// which once named the main space's lists (SharedWord), so that no folder
// of such a name is ever read as a made space's.
func SpaceName(name string) bool {
	switch name {
	case PrivateWord, "main", EveryoneEntry, AdminsEntry, SharedWord:
		return false
	}
	return GroupNameRE.MatchString(name)
}

// SpaceOfPast: the space p's history belongs to (OnePast): the main
// space's for the wiki's guide, p's own for any other.
func (p Place) SpaceOfPast() Place {
	if p.Kind == OfGuide {
		return Everyone()
	}
	return p
}

// FormerPathNow: the path rel (slash-separated) had in private/<user>/ or
// groups/<group>/ before spaces/ became in spaces/: spaces/~/<user>/… or
// spaces/<group>/…, its folders' names read as the history reads them
// (A–Z in any case, nothing else folded: HistoryPlaceOf), the rest as it
// is; false for a path anywhere else, or of a name no user or group can
// have. For what follows a path there to where it went (noshare's folders,
// sharing mode's judgement of the past) and the move into spaces/.
func FormerPathNow(rel string) (string, bool) {
	dir, rest, _ := strings.Cut(path.Clean(rel), "/")
	name, after, inside := strings.Cut(rest, "/")
	name = ASCIILower(name)
	switch {
	case !inside:
	case ASCIILower(dir) == FormerUsersFolder() && UserNameRE.MatchString(name):
		return UserFolder(name) + "/" + after, true
	case ASCIILower(dir) == FormerGroupsFolder() && GroupNameRE.MatchString(name):
		return SpaceFolder(name) + "/" + after, true
	}
	return "", false
}

// ASCIILower: s with A–Z in small letters, every other letter as it is.
func ASCIILower(s string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}

// Shared: everyone's.
func (p Place) Shared() bool { return p.Kind == OfEveryone }

// WikiGuide: the wiki's guide, its own place: read by every user and
// written by admins whatever the main space's list says.
func (p Place) WikiGuide() bool { return p.Kind == OfGuide }

// Personal: one user's alone, their private place: what is kept there is
// seen by no one else and done in their name (no Discuss… on a page there,
// Make shared… from it, a note in it, a tag on it theirs alone).
func (p Place) Personal() bool { return p.Kind == OfUser }

// ForMembers: who sees it is who is in it now, whoever that is (nobody,
// too): a group's place, which has members and a name, a home page of its
// own, and the module Groups.
func (p Place) ForMembers() bool { return p.Kind == OfSpace }

// Author: who made a change found at p that Zonewiki didn't see made (a
// file written on disk, an edit from before a restart): the user of a
// personal place, the one person who writes there; "" anywhere else, where
// that is no one in particular (CommitOthersDrafts commits it as
// Zonewiki's).
func (p Place) Author() string { return p.User() }

// ListsOwner: whose lists a list's plain name means on a page kept at p, as
// the task store names an owner (OwnerPlace): its space's (a private
// space's own, not its user's), the main space's for a place that keeps no
// tasks (ListOnPage). So also whose rename of a list rewrites a plain name
// on that page.
func (p Place) ListsOwner() taskmodel.Owner {
	if o, ok := p.TasksOwner(); ok {
		return o
	}
	return taskmodel.SharedOwner()
}

// TasksOwner: whose tasks and lists are kept at p, as the task store names
// an owner (OwnerPlace the other way): everyone's, the user's, the private
// space's (asked before the user's), the space's; false, with the zero
// Owner (no one's, never the shared one), for a place that keeps none. A
// user's place without a name answers the zero Owner with true, so that
// ListsOwner doesn't turn it into the shared one: the store refuses it.
func (p Place) TasksOwner() (taskmodel.Owner, bool) {
	if p.Kind == OfUser && p.Space != "" {
		return taskmodel.PrivateSpaceOwner(p.User(), p.Space), true
	}
	switch p.Kind {
	case OfEveryone:
		return taskmodel.SharedOwner(), true
	case OfUser:
		return taskmodel.UserOwner(p.User()), true
	case OfSpace:
		return taskmodel.SpaceOwner(p.Group()), true
	}
	return taskmodel.Owner{}, false
}

// IndexPage: the name of a folder's index page, and of the wiki's home.
const IndexPage = "index"

// Home: the slug of the place's home page, the hub of its pages: the
// wiki's own (index) for everyone's, the index of its folder for a user's
// (PrivateHomeSlug) and a group's (GroupHomeSlug); "" for a task's files
// and no one's, which have none.
func (p Place) Home() string {
	switch p.Kind {
	case OfEveryone:
		return path.Join(MainFolder(), IndexPage)
	case OfUser, OfSpace:
		return p.LinkedFolder() + "/" + IndexPage
	}
	return ""
}

// Uploads: the folder the place keeps its uploads in, relative to the
// wiki (UploadFolderGlobs): the shared _assets/ for everyone's, the
// _assets/ in its folder for a user's, a group's and a task's; ok false for
// no one's, which keeps none.
func (p Place) Uploads() (string, bool) {
	switch p.Kind {
	case OfEveryone:
		return path.Join(MainFolder(), "_assets"), true
	case OfUser, OfSpace, OfTask:
		folder, ok := p.Folder()
		return folder + "/_assets", ok
	}
	return "", false
}

// IndexName: the name a place's own search index is kept under on disk
// (searchindex.go PlacePath, in the folder of the groups' index files): a
// group's, read by its members' searches alone; "" for a place whose index
// stays in memory (a user's own) or that has none of its own.
func (p Place) IndexName() string {
	if p.Kind == OfSpace && GroupNameRE.MatchString(p.Name) {
		return p.Name
	}
	return ""
}

// LimitName: the name a connection's limit gives the place p by: a made
// space its name, the main space "main" (MainSpaceName), and the wiki's
// guide, kept in the main space's folder, the main space's; "" for a place
// no limit names (a personal space, whose limit is HasPrivate; no one's).
func (p Place) LimitName() string {
	switch p.Kind {
	case OfSpace:
		return p.Name
	case OfEveryone, OfGuide:
		return MainSpaceName
	}
	return ""
}

// User: the one user whose place it is, "" for any other place.
func (p Place) User() string {
	if p.Kind == OfUser {
		return p.Name
	}
	return ""
}

// Group: the group whose place it is, "" for any other place.
func (p Place) Group() string {
	if p.Kind == OfSpace {
		return p.Name
	}
	return ""
}

// Folder: the place's folder, relative to the wiki ("spaces/~/alice", a
// private space's "spaces/~/alice/journal", "spaces/dev"), the main
// space's (MainFolder) for the shared pages and for the wiki's guide, kept
// there; ok false for no one's, which has none, so that no caller reads
// its "" as the main space's. A task's files' is an address,
// _tasks/files/<id>: the files lie in their owner's folder (KeptFolder).
// Code that means "a user's or a space's folder" asks LinkedFolder.
func (p Place) Folder() (folder string, ok bool) {
	switch p.Kind {
	case OfEveryone, OfGuide:
		return MainFolder(), true
	case OfUser:
		return UserFolder(p.Name) + p.spaceSuffix(), true
	case OfSpace:
		return SpaceFolder(p.Name), true
	case OfTask:
		return TaskFilesDir + "/" + p.Name, true
	}
	return "", false
}

// LinkedFolder: the folder of a user's or a group's place (Folder), the
// one a new page from a link on a page there goes into (the editor's
// offer, and a save's links pointed into the page's space); "" for any
// other place.
func (p Place) LinkedFolder() string {
	switch p.Kind {
	case OfUser:
		return UserFolder(p.Name) + p.spaceSuffix()
	case OfSpace:
		return SpaceFolder(p.Name)
	}
	return ""
}

// Lists: what is kept at q is listed in a folder of p's, the place of
// what is put in that folder (ListFolder): p's own, and a private space's
// in its user's personal folder, whose folder is one of theirs. So the main
// space's top leaves spaces/ out and a made space's folder another's, while
// a user's personal folder still shows their private spaces' folders. No
// one's place, which has no folder, lists nothing and is listed nowhere,
// at the main space's top neither.
func (p Place) Lists(q Place) bool {
	pf, pok := p.Folder()
	qf, qok := q.Folder()
	return pok && qok && (pf == qf || p.Kind == OfUser && p.Space == "" && q.Kind == OfUser && q.Name == p.Name)
}

// SamePeople: what moves from p to q stays with the same people by the
// places alone: one place, or two private spaces of one user (their
// personal space among them), which their user alone sees. Such a move
// asks nothing, as one inside a space doesn't (MoveQuestion).
func (p Place) SamePeople(q Place) bool {
	return p == q || p.Kind == OfUser && q.Kind == OfUser && p.Name == q.Name
}

// spaceSuffix: what a private space adds to its user's folder, "/<space>";
// "" for any other place.
func (p Place) spaceSuffix() string {
	if p.Kind != OfUser || p.Space == "" {
		return ""
	}
	return "/" + p.Space
}

// PrivateSpaceFolder: the folder of the user name's private space space
// ("spaces/~/alice/journal"), by the names alone, as UserFolder.
func PrivateSpaceFolder(user, space string) string {
	return Place{Kind: OfUser, Name: user, Space: space}.LinkedFolder()
}

// UserFolder: the folder the user name's private pages are kept in
// ("spaces/~/alice"), as SpaceFolder is a made space's ("spaces/dev"), by
// the name alone: for where such a folder is (a user who was removed, a
// group that is being renamed or ended, a page to be filed there), with
// users or without, the name unchecked. A folder, not a place: whose what
// is kept there is, and who sees it, is PlaceOf's to judge (no one's for a
// folder no group can be named as, or of no user; everyone's without
// users). PrivateFolder(user) is the asker's own, where they have one.
func UserFolder(name string) string { return UsersDir + "/" + name }

// SpaceFolder: the folder in spaces/ of a made space's name ("dev"), the
// name unchecked (PlaceAt judges what it is): of "~alice" spaces/~alice,
// which is no one's. A personal space's folder is UserFolder's, and the
// folder of a space as an address names it ("~alice" too) AddressedFolder's.
func SpaceFolder(name string) string { return SpacesDir + "/" + name }

// AddressedFolder: the folder of the space named name where an address
// names a personal space as "~" and its user, beside the made spaces by
// their names: the route of a space's uploads (/spaces/{space}/_assets/…),
// a link to one (OwnUploadRE). "~alice" is UserFolder("alice") and
// "~alice/journal" the folder of her private space journal in it, any
// other name SpaceFolder's, the name unchecked (PlaceAt judges what it is:
// "~", "~Alice", "~alice/x" where she has no private space x are no
// place's folder).
func AddressedFolder(name string) string {
	if user, mine := strings.CutPrefix(name, UserMark); mine {
		return UserFolder(user)
	}
	return SpaceFolder(name)
}

// AddressFolder: the place's folder as an address names it (AddressedFolder
// the other way): a user's by the personal space's name, "spaces/~alice",
// a private space's by that and its own, "spaces/~alice/journal", a
// group's its folder, a task's its files' address; "" for the main space
// and the wiki's guide (/_assets/x), whichever folder the main space keeps
// on disk (MainFolder). ok false for no one's, which no address names.
func (p Place) AddressFolder() (string, bool) {
	switch p.Kind {
	case OfEveryone, OfGuide:
		return "", true
	case OfUser:
		return SpaceFolder(UserMark+p.Name) + p.spaceSuffix(), true
	case OfSpace, OfTask:
		return p.Folder()
	}
	return "", false
}

// NoOwnersFolder: the folder OwnerFolder gives an owner it can't file, one
// whose name FolderOwner wouldn't read back: spaces/~ itself, no one's
// place, read as no one's tasks, so a mistake there is kept from everyone.
const NoOwnersFolder = UsersDir

// OwnerFolder: the folder the task store keeps owner's files in, relative
// to the wiki (Store.Folder; its _tasks/ is Store.Dir): "" for the shared
// ones (the wiki itself), a user's private folder for theirs, a private
// space's folder for its (asked before the user's), a group's for a
// group's. For any owner; one with a "/" (a private
// space's, or so spelled) only where FolderOwner reads its folder back as
// it (names that could be a user's and a space's), any other the no one's
// folder (NoOwnersFolder: "alice/../x" is never spaces/~/x, nor "alice/"
// alice's own), as is the zero Owner's (Check), never the shared ones'.
// Who sees what is kept there is OwnerPlace's question.
func OwnerFolder(owner taskmodel.Owner) string {
	if owner.Check() != nil {
		return NoOwnersFolder
	}
	if owner.Shared() {
		return MainFolder()
	}
	if g, ok := owner.Group(); ok {
		return SpaceFolder(g)
	}
	u, ok := owner.User()
	if !ok {
		return NoOwnersFolder
	}
	space, spaced := owner.Space()
	if !spaced && !strings.Contains(u, "/") {
		return UserFolder(u)
	}
	if back, ok := FolderOwner(PrivateSpaceFolder(u, space)); !spaced || !ok || back != owner {
		return NoOwnersFolder
	}
	return PrivateSpaceFolder(u, space)
}

// FolderOwner: whose task files a folder (relative to the wiki:
// "spaces/~/alice", "spaces/dev") holds, as OwnerFolder files them
// (Store.FolderOwner): a user's folder that user's (of a name that reads
// as a user's, Owner.Private: one starting with "@" no user's, nor one
// UserMarkPlaced refuses, "spaces/~/_visitor"), a private space's folder
// that space's (privateSpaceOwner), a group's that group's; false for any
// other folder ("spaces/~alice" too). As spelled, not in any case: the
// store reads back what it wrote.
func FolderOwner(folder string) (taskmodel.Owner, bool) {
	dir, name, _ := strings.Cut(folder, "/")
	user, mine := strings.CutPrefix(name, UserMark+"/")
	switch {
	case dir != SpacesDir || name == "":
		return taskmodel.Owner{}, false
	case mine && strings.Count(user, "/") == 1:
		return privateSpaceOwner(folder, user)
	case mine && user != "" && !strings.Contains(user, "/") && UserMarkPlaced(folder) && taskmodel.UserOwner(user).Private():
		return taskmodel.UserOwner(user), true
	case !mine && !strings.HasPrefix(name, UserMark) && !strings.Contains(name, "/"):
		return taskmodel.SpaceOwner(name), true
	}
	return taskmodel.Owner{}, false
}

// privateSpaceOwner: whose task files the folder spaces/~/<rel> holds, rel
// "<user>/<space>": that private space's where the user's name could be a
// user's (UserNameRE, UserMarkPlaced) and the space's a private space's
// (PrivateSpaceName), as spelled; false for any other.
func privateSpaceOwner(folder, rel string) (taskmodel.Owner, bool) {
	user, space, _ := strings.Cut(rel, "/")
	if !UserNameRE.MatchString(user) || !UserMarkPlaced(folder) || !PrivateSpaceName(space) {
		return taskmodel.Owner{}, false
	}
	return taskmodel.PrivateSpaceOwner(user, space), true
}

// spaceAddress: a space's folder as an address names it (AddressFolder),
// as a pattern: spaces/ and a made space's name, a personal space's
// ("~alice") or a private space's ("~alice/journal").
const spaceAddress = SpacesDir + `/(?:~[a-z0-9-]+(?:/[a-z0-9-]+)?|[a-z0-9-]+)`

// The other ways a user's or a group's folder is spelled in a text, as
// patterns, each beside what reads it.
var (
	// PrivateUploadRE: a link's target that is an upload kept in a user's or
	// a group's folder (UploadFile), as the routes GET
	// /spaces/{space}/_assets/{file} and, for a private space's,
	// /spaces/{space}/{sub}/_assets/{file} serve it: the folder of folders
	// (spaces), the folder's name in it ("~alice", "~alice/journal", "dev"),
	// the file.
	PrivateUploadRE = regexp.MustCompile(`^/(` + SpacesDir + `)/(~[^/\\]+/[^/\\]+|[^/\\]+)/_assets/([^/\\]+)$`)
	// OwnUploadRE: an address of an upload kept in a space (UploadURL), in
	// a page's text, with a site's address before it or not: group 1 the
	// space's folder as an address names it ("spaces/~alice", kept in
	// spaces/~/alice, AddressedFolder; "spaces/~alice/journal";
	// "spaces/dev"; "" for the main
	// space's _assets/), group 2 the file and what follows it. Whether it is
	// a link of the wiki's own is asked of what comes before it and of the
	// site (uploadRefs, which finds the other forms too).
	OwnUploadRE = regexp.MustCompile(`(?:https?://[^\s()<>"'/]+)?/(?:(` + spaceAddress + `)/)?_assets/([^\s()"'<>/]+)`)
	// SpacedUploadRE: a link to an upload written with the file's name as it
	// is, spaces and all: `[Deck](/_assets/My Deck.pdf)`, which markdown
	// reads as text, not a link (EncodeUploadLinks). The editor wrote such
	// links for every attached file with a space in its name, until
	// uploadURL encoded them. Group 2 is the target, up to the file's
	// extension before the closing bracket.
	SpacedUploadRE = regexp.MustCompile(`(\]\()(/(?:` + spaceAddress + `/)?_assets/[^\n<>"]*?\.[A-Za-z0-9]{1,8})(\))`)
	// QuicknoteRE: a note's slug's shape, at the top of a user's private
	// folder (IsQuicknote checks that), or at the top level as notes were
	// before users (now pages); the first group is its timestamp.
	QuicknoteRE = regexp.MustCompile(`^(?:` + UsersDir + `/[a-z0-9-]+/)?(\d{4}-\d{2}-\d{2}_` +
		`\d{2}-\d{2}-\d{2})_(.+)$`)
)

// uploadPathRE: the start of an upload's path in a space, from the wiki's
// top: group 1 the space's folder, "" for the main space's (UploadPath).
var uploadPathRE = regexp.MustCompile(`^/(?:(` + spaceAddress + `)/)?_assets/`)

// UploadPath: target, a path from the wiki's top, taken apart as an
// upload's in a space: the space's folder as an address names it ("" for
// the main space's), and what follows its _assets/ (parseUploadRef).
func UploadPath(target string) (folder, rest string, ok bool) {
	m := uploadPathRE.FindStringSubmatch(target)
	if m == nil {
		return "", "", false
	}
	return m[1], target[len(m[0]):], true
}

// UploadFolderGlobs: where the uploads are kept, as globs of folders in the
// wiki (what git is told to store whole, NoDeltaForUploads): the shared
// ones, every user's and every group's in their folders, every task's in
// its space's folder, and every private space's in its user's folder, its
// tasks' too (a folder of a personal space that is none keeps no uploads
// there, and is told no more than to store them whole).
func UploadFolderGlobs() []string {
	return []string{"_assets", SpacesDir + "/*/_assets", TaskFilesDir + "/*/_assets", SpacesDir + "/*/" + TaskFilesDir + "/*/_assets",
		UsersDir + "/*/_assets", UsersDir + "/*/" + TaskFilesDir + "/*/_assets", UsersDir + "/*/*/_assets",
		UsersDir + "/*/*/" + TaskFilesDir + "/*/_assets"}
}

// UploadIn: the name of the file rel where rel lies directly in an
// uploads' folder (UploadFolderGlobs: the folder matches one of them part
// by part, each "*" a part starOK takes and with no UserMark, which only
// the users' folder is), ok false where it lies in none.
// The name itself is the caller's to judge, as are the parts starOK is
// asked about: the wiki's file rule (access) and the stores' tests' copy
// of it hold their rules to the one list of folders.
func UploadIn(rel string, starOK func(part string) bool) (name string, ok bool) {
	i := strings.LastIndex(rel, "/")
	if i < 0 {
		return "", false
	}
	parts := strings.Split(rel[:i], "/")
	for _, glob := range UploadFolderGlobs() {
		if globParts := strings.Split(glob, "/"); len(globParts) == len(parts) && partsMatch(globParts, parts, starOK) {
			return rel[i+1:], true
		}
	}
	return "", false
}

// partsMatch: each of parts is its glob's part, or one starOK takes where
// that is "*" (UploadIn).
func partsMatch(glob, parts []string, starOK func(string) bool) bool {
	for i, g := range glob {
		if g == "*" && (strings.Contains(parts[i], UserMark) || !starOK(parts[i])) || g != "*" && g != parts[i] {
			return false
		}
	}
	return true
}

// TaskFolderRE: a task's id as a folder's name: a uuid as Zonewiki makes them,
// or what an import brought, as long as it is one plain word.
var TaskFolderRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// NamesKeptDir: msg may name a path in a user's or a group's folder (in
// spaces/), or a task's file, in any case as the wiki's PlaceOf
// folds it (EqualFold's, which RE2's (?i) shares: "ſpaces/" and
// "_tasKs/files/", with the Kelvin sign, are such paths, as strings.ToLower
// doesn't say).
func NamesKeptDir(msg string) bool { return keptDirRE.MatchString(msg) }

// keptDirRE: spaces/ or the tasks' files, with its "/", in any case
// (NamesKeptDir).
var keptDirRE = regexp.MustCompile(`(?i)(?:` + SpacesDir + `|` + TaskFilesDir + `)/`)
