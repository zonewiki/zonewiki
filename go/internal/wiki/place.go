// What a place is and where it is kept (docs/spec/users.md): with users, a
// folder is one user's (private/<user>/, which only that user sees), a
// group's (groups/<group>/, which whoever is in the group sees) or
// everyone's (anything else); what else lies under private/ or groups/ (a
// page in private/ itself, a folder of no user, of no group's name) is no
// one's. Without users everything is everyone's, and private/ and groups/
// are ordinary folders. A place says whose a page, a file, a task or a list
// is (PlaceOf, PlaceAt, OwnerPlace, PlaceOfTask, Everyone), and here it
// answers what doesn't depend on who asks: which kind it is (Shared,
// Personal, ForMembers), where it keeps what is its (Folder, home,
// uploads), and whose it is under the names written for one use each
// (author, listsOwner, indexName). Nothing in this file takes an asker
// (TestAPlaceIsWhatItIsWhoeverAsks): who is in a place is membership.go's,
// who may see and change what is kept there access.go's.
//
// Where a place is kept is said here and nowhere else: in the server's Go
// code no place's folder is put together outside this file, and a path into
// one starts from the folder this file gives (the templates' texts and the
// browser's code spell the names themselves). Elsewhere code asks for a
// place's folder (Place.Folder, UserFolder, GroupFolder, OwnerFolder for
// the task store; PrivateFolder in membership.go for an asker's own),
// whether a path is in the users' or the groups' folder (InUsersFolder,
// InGroupsFolder), and for the name of that folder of them all where it
// lists it or names it in a message (UsersFolder, GroupsFolder); the
// patterns that spell such a path in a text are here too. The routes are
// spelled where they are registered (/private, /groups/{group}, the
// uploads'), not built from these.
//
// This file, membership.go and placewords.go are where a place's kind and
// name are read, and a place is made with its fields only in the first
// two: access.go and the rest of the server's Go code ask the place what
// they want to know, get a place from PlaceOf, PlaceAt, OwnerPlace,
// PlaceOfTask or Everyone(), and say a place in words or marks with a
// function of placewords.go (access_guard_test.go).

package wiki

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// PrivateDir is the folder of the users' private folders.
const PrivateDir = "private"

// GroupsDir is the folder of the groups' folders: groups/<group>/ holds
// the pages (and their uploads) of the group's members (docs/spec/users.md,
// Group pages).
const GroupsDir = "groups"

// keptDirs: the folders whose first level names who sees what is kept in
// them (private/<user>/, groups/<group>/), as a pattern: what spells such a
// path in a text (an upload's link, a commit message) is made from it.
const keptDirs = PrivateDir + "|" + GroupsDir

// UsersFolder, GroupsFolder: the folder that holds the users' private
// folders (private) and the one that holds the groups' (groups), each no
// place itself: what lies in it outside such a folder is no one's
// (PlaceOf). For what takes that folder as a whole: lists it (what is in
// it, what lies uncommitted there), compares with it, or names it in a
// message or a log line. A place's own folder is UserFolder or
// GroupFolder, never one of these with a name joined to it, and whether a
// path is in one is InUsersFolder or InGroupsFolder, never one of these
// compared with a part of it.
func UsersFolder() string { return PrivateDir }

// GroupsFolder: the folder of the groups' folders, as UsersFolder is of the
// users'.
func GroupsFolder() string { return GroupsDir }

// InUsersFolder, InGroupsFolder: the path p (slash-separated, relative to
// the wiki) is the users' folder or in it ("private", "private/alice/x"),
// or the groups' or in it: its first name is that folder's, as spelled.
// Not whose it is (PlaceOf, which cleans the path and folds its case):
// what asks this cleans or folds p first where it means to.
func InUsersFolder(p string) bool { return firstName(p) == PrivateDir }

// InGroupsFolder: p is the groups' folder or in it, as InUsersFolder says of
// the users'.
func InGroupsFolder(p string) bool { return firstName(p) == GroupsDir }

// firstName: the first name of the slash-separated path p, all of it
// without a slash.
func firstName(p string) string {
	first, _, _ := strings.Cut(p, "/")
	return first
}

// Place: whose a page or a file is, which its path alone says (where
// something is kept is who sees it): everyone's, one user's, a group's, or
// no one's. Every question about who sees what is asked of a place, so the
// answers are here and nowhere else.
//
// A place nobody named is no one's: place{}, a variable or a field left as
// it was, what a map gives for a key it doesn't have. So code that forgets
// to say whose something is shows it to nobody; what is everyone's says so
// (everyone).
type Place struct {
	Kind PlaceKind // whose it is: no one's, everyone's, a user's, a group's or a task's
	Name string    // the user (OfUser), the group (OfGroup) or the task (ofTask, its id) whose it is, else ""
}

// PlaceKind: whose a place is: no one's, everyone's, a user's, a group's, or
// a task's files'. Read only in place.go, membership.go and placewords.go;
// elsewhere code asks the place what it wants to know (Place.Personal,
// Place.Shared …).
type PlaceKind int

const (
	OfNoOne    PlaceKind = iota // the first, so a place's zero value: in private/ but in no user's folder, or in groups/ but in no group's: "private/carol/x", "private/alice" itself, "groups/x"
	OfEveryone                  // shared: outside private/ and groups/, or a wiki without users
	OfUser                      // in private/<user>/
	OfGroup                     // in groups/<group>/: its members', whoever they are now (nobody, too)
	ofTask                      // a task's files, in _tasks/files/<id>/: whoever sees the task (PlaceOfTask; no page is there, so PlaceOf never says it)
)

// Everyone: the shared place, everyone's: the wiki's pages outside private/
// and groups/ and its uploads in _assets/, a shared list's tasks, and all
// there is in a wiki without users.
func Everyone() Place { return Place{Kind: OfEveryone} }

// TaskFilesDir: the folder of the tasks' files, a folder a task
// (_tasks/files/<id>/_assets/<file>): a file attached to a task is kept by
// the task, not by its list or its owner, so it is seen by who sees the
// task wherever the task goes (another list, a list narrowed or renamed, a
// private task shared) and nothing has to move with it.
const TaskFilesDir = taskfiles.DirName + "/files"

// taskFolderRE: a task's id as a folder's name: a uuid as Zonewiki makes them, or
// what an import brought, as long as it is one plain word.
var taskFolderRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// PlaceOfTask: the place of the files of the task id.
func PlaceOfTask(id string) Place { return Place{ofTask, id} }

// PlaceOf: the place of the page slug, or of the file rel (slash-separated,
// relative to the wiki): private/<user>/… is that user's, groups/<group>/…
// that group's, anything else in private/ or groups/ no one's, the rest
// everyone's. A group's folder is its group's whether or not anyone is in
// the group: so what is shared never depends on who is in which group, and
// emptying a group publishes nothing. Without users nothing is private. It
// is judged as SafePath opens it, cleaned ("private/bob/../alice/x" is
// alice's), and in any case: where file names don't tell case apart,
// "Private/alice" is private/alice, and so is "PRIVATE" or "groupſ" (ſ is
// an s to a case-insensitive volume, which folds case as EqualFold does).
func (wk *Wiki) PlaceOf(rel string) Place {
	s := wk.Settings()
	if s == nil || s.Users == nil { // no settings yet: a text function's test
		return Everyone()
	}
	users := s.Users
	dir, rest, found := strings.Cut(path.Clean(rel), "/")
	switch {
	case !found:
		return Everyone()
	case strings.EqualFold(dir, PrivateDir):
		dir = PrivateDir
	case strings.EqualFold(dir, GroupsDir):
		dir = GroupsDir
	default:
		return Everyone()
	}
	name, _, inside := strings.Cut(strings.ToLower(rest), "/")
	switch {
	case !inside:
		return Place{Kind: OfNoOne}
	case dir == PrivateDir && users[name] != nil:
		return Place{OfUser, name}
	case dir == GroupsDir && GroupNameRE.MatchString(name):
		return Place{OfGroup, name}
	}
	return Place{Kind: OfNoOne}
}

// PlaceAt: the place whose folder (Place.Folder) is folder, exactly as it
// is spelled: a user's ("private/alice", of a user there is) or a group's
// ("groups/dev", a name a group can have), as a route or a link names it.
// ok false for any other folder (one that only folds to a place's,
// "private/Alice"; of no user; everyone's; no one's), and the place then
// no one's: what it gives is PlaceOf's answer, never a place PlaceOf
// wouldn't give.
func (wk *Wiki) PlaceAt(folder string) (Place, bool) {
	if p := wk.PlaceOf(folder + "/x"); p.Folder() != "" && p.Folder() == folder {
		return p, true
	}
	return Place{}, false
}

// Shared: everyone's.
func (p Place) Shared() bool { return p.Kind == OfEveryone }

// Personal: one user's alone, their private place: what is kept there is
// seen by no one else and done in their name (no Discuss… on a page there,
// Make shared… from it, a note in it, a tag on it theirs alone).
func (p Place) Personal() bool { return p.Kind == OfUser }

// ForMembers: who sees it is who is in it now, whoever that is (nobody,
// too): a group's place, which has members and a name, a home page of its
// own, and the module Groups.
func (p Place) ForMembers() bool { return p.Kind == OfGroup }

// author: who made a change found at p that Zonewiki didn't see made (a
// file written on disk, an edit from before a restart): the user of a
// personal place, the one person who writes there; "" anywhere else, where
// that is no one in particular (CommitOthersDrafts commits it as
// Zonewiki's).
func (p Place) author() string { return p.User() }

// listsOwner: whose lists a list's bare name means on a page kept at p, as
// the task store names an owner (OwnerPlace): the user's on their private
// page, the shared ones on any other (ListOnPage). So also whose rename of
// a list rewrites that page.
func (p Place) listsOwner() Owner { return taskmodel.UserOwner(p.User()) }

// home: the slug of the place's home page, the hub of its pages: the
// wiki's own (index) for everyone's, the index of its folder for a user's
// (PrivateHomeSlug) and a group's (GroupHomeSlug); "" for a task's files
// and no one's, which have none.
func (p Place) home() string {
	switch p.Kind {
	case OfEveryone:
		return "index"
	case OfUser, OfGroup:
		return p.Folder() + "/index"
	}
	return ""
}

// uploads: the folder the place keeps its uploads in, relative to the
// wiki (UploadFolderGlobs): the shared _assets/ for everyone's, the
// _assets/ in its folder for a user's, a group's and a task's; ok false for
// no one's, which keeps none.
func (p Place) uploads() (string, bool) {
	if p.Shared() {
		return "_assets", true
	}
	if folder := p.Folder(); folder != "" {
		return folder + "/_assets", true
	}
	return "", false
}

// indexName: the name a place's own search index is kept under on disk
// (searchindex.go PlacePath, in the folder of the groups' index files): a
// group's, read by its members' searches alone; "" for a place whose index
// stays in memory (a user's own) or that has none of its own.
func (p Place) indexName() string {
	if p.Kind == OfGroup && GroupNameRE.MatchString(p.Name) {
		return p.Name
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
	if p.Kind == OfGroup {
		return p.Name
	}
	return ""
}

// Folder: the place's folder ("private/alice", "groups/dev"), "" for the
// shared pages (the wiki itself) and for no one's.
func (p Place) Folder() string {
	switch p.Kind {
	case OfUser:
		return UserFolder(p.Name)
	case OfGroup:
		return GroupFolder(p.Name)
	case ofTask:
		return TaskFilesDir + "/" + p.Name
	}
	return ""
}

// UserFolder, GroupFolder: the folder the user name's private pages are
// kept in ("private/alice"), and the one the group's are ("groups/dev"), by
// the name alone: for where such a folder is (a user who was removed, a
// group that is being renamed or ended, a page to be filed there), with
// users or without, the name unchecked. A folder, not a place: whose what
// is kept there is, and who sees it, is PlaceOf's to judge (no one's for a
// folder no group can be named as, or of no user; everyone's without
// users). PrivateFolder(user) is the asker's own, where they have one.
func UserFolder(name string) string { return PrivateDir + "/" + name }

// GroupFolder: the folder a group's pages are kept in, as UserFolder is a
// user's.
func GroupFolder(group string) string { return GroupsDir + "/" + group }

// OwnerPlace: the place of the tasks and lists of owner, as the task store
// files them (Store.Dir): the shared owner's everyone's, a user's
// (Owner.User) their private place, a group's (Owner.Group) the group's:
// where a task is kept is who sees it, as for a page (PlaceOf). Without
// users nothing is anyone's.
func (wk *Wiki) OwnerPlace(owner Owner) Place {
	if wk.Settings().Users == nil || owner.Shared() {
		return Everyone()
	}
	if g, ok := owner.Group(); ok {
		if GroupNameRE.MatchString(g) {
			return Place{OfGroup, g}
		}
		return Place{Kind: OfNoOne}
	}
	u, _ := owner.User()
	return Place{OfUser, u}
}

// OwnerFolder: the folder the task store keeps owner's files in, relative
// to the wiki (Store.Folder; its _tasks/ is Store.Dir): "" for the shared
// ones (the wiki itself), a user's private folder for theirs, a group's
// for a group's. For any owner, with users or without, its name checked
// or not: who sees what is kept there is OwnerPlace's question.
func OwnerFolder(owner Owner) string {
	if g, ok := owner.Group(); ok {
		return GroupFolder(g)
	}
	if u, ok := owner.User(); ok {
		return UserFolder(u)
	}
	return ""
}

// FolderOwner: whose task files a folder (relative to the wiki, two names:
// "private/alice") holds, as OwnerFolder files them (Store.FolderOwner):
// a user's private folder that user's (of a name that reads as a user's,
// Owner.Private: one starting with "@" no user's), a group's that group's;
// false for any other folder. As spelled, not in any case: the store reads
// back what it wrote.
func FolderOwner(folder string) (Owner, bool) {
	dir, name, _ := strings.Cut(folder, "/")
	switch {
	case name == "" || strings.Contains(name, "/"):
		return taskmodel.SharedOwner, false
	case dir == PrivateDir && taskmodel.UserOwner(name).Private():
		return taskmodel.UserOwner(name), true
	case dir == GroupsDir:
		return taskmodel.GroupOwner(name), true
	}
	return taskmodel.SharedOwner, false
}

// StrayPrivate: what lies in private/ outside every user's folder (seen by
// no one), for a warning at start: a user's folder whose user was removed,
// or a page put in private/ itself.
func (wk *Wiki) StrayPrivate() []string {
	if wk.Settings().Users == nil {
		return nil
	}
	entries, _ := os.ReadDir(filepath.Join(wk.Cfg.Data, PrivateDir))
	var stray []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if !e.IsDir() || wk.Settings().Users[strings.ToLower(e.Name())] == nil {
			stray = append(stray, PrivateDir+"/"+e.Name())
		}
	}
	return stray
}

// privateNameRE: a page's or file's path in private/ as a commit message
// names it ("Move private/alice/2026-…_idea into the wiki as ideas/x"), at
// the start of a path, not inside one ("notprivate/x", "notes/private/x"):
// group 2, after group 1. Its letters are any script's ("Gehälter"). A
// group's and a task's files likewise ("Upload
// _tasks/files/<id>/_assets/scan.png": the task's id and the file's name).
// In any case: PlaceOf judges a path in lower case, so "Private/alice/x" (a
// folder made by hand) is alice's too, and is named to no one else either.
var privateNameRE = regexp.MustCompile(`(?i)(^|[^` + nameClass + `./-])((?:` + keptDirs + `|` + TaskFilesDir + `)/[` + nameClass + `./-]*[` + nameClass + `/])`)

// nameClass: the letters, digits and marks of a path's name in a commit
// message (inside a regex's brackets), with "_".
const nameClass = `\p{L}\p{N}\p{M}_`

// namesKeptDir: msg may name a path in a private or a group's folder, or a
// task's file, in any case as PlaceOf folds it (keptDirRE).
func namesKeptDir(msg string) bool { return keptDirRE.MatchString(msg) }

// keptDirRE: the start of a path in a private or a group's folder, or of a
// task's file, in a text. In any case as EqualFold folds it, which a regex's
// (?i) does too: ſ is an s and the Kelvin sign a k, where strings.ToLower
// keeps both, so "groupſ/dev/x" is found as PlaceOf judges it.
var keptDirRE = regexp.MustCompile(`(?i)(?:` + keptDirs + `|` + TaskFilesDir + `)/`)

// The other ways a user's or a group's folder is spelled in a text, as
// patterns, each beside what reads it.
var (
	// PrivateUploadRE: a link's target that is an upload kept in a user's or
	// a group's folder (UploadFile): the folder of folders, the user or
	// group, the file.
	PrivateUploadRE = regexp.MustCompile(`^/(` + keptDirs + `)/([^/\\]+)/_assets/([^/\\]+)$`)
	// OwnUploadRE: a link to an upload kept in a user's or a group's folder
	// (uploadURL), in a page's text: group 1 the folder of folders (private,
	// groups), group 2 the user or group, group 3 the file (shareUploads).
	OwnUploadRE = regexp.MustCompile(`/(` + keptDirs + `)/([a-z0-9-]+)/_assets/([^\s)"'<>/]+)`)
	// SpacedUploadRE: a link to an upload written with the file's name as it
	// is, spaces and all: `[Deck](/_assets/My Deck.pdf)`, which markdown
	// reads as text, not a link (EncodeUploadLinks). The editor wrote such
	// links for every attached file with a space in its name, until
	// uploadURL encoded them. Group 2 is the target, up to the file's
	// extension before the closing bracket.
	SpacedUploadRE = regexp.MustCompile(`(\]\()(/(?:(?:` + keptDirs + `)/[a-z0-9-]+/)?_assets/[^\n<>"]*?\.[A-Za-z0-9]{1,8})(\))`)
	// QuicknoteRE: a note's slug, at the wiki's top level or at the top of
	// a user's private folder (IsQuicknote checks the user); the first group
	// is its timestamp.
	QuicknoteRE = regexp.MustCompile(`^(?:` + PrivateDir + `/[a-z0-9-]+/)?(\d{4}-\d{2}-\d{2}_` +
		`\d{2}-\d{2}-\d{2})_(.+)$`)
)

// UploadFolderGlobs: where the uploads are kept, as globs of folders in the
// wiki (what git is told to store whole, NoDeltaForUploads): the shared
// ones, every user's and every group's in their folders, every task's.
func UploadFolderGlobs() []string {
	return []string{"_assets", PrivateDir + "/*/_assets", GroupsDir + "/*/_assets", TaskFilesDir + "/*/_assets"}
}

// taskFile: rel is a task's file (_tasks/files/<id>/…), whose place is the
// task's (seesTaskFiles), not the folder's.
func taskFile(rel string) bool {
	_, ok := taskFileOf(rel)
	return ok
}

// taskFileOf: what follows the tasks' files' folder in rel
// ("<id>/_assets/scan.png" of "_tasks/files/<id>/_assets/scan.png"), ok
// false for a path outside it. The folder's two names in any case, as
// EqualFold folds them and PlaceOf reads a place's: where file names don't
// tell case apart, _TASKS/Files/ is that folder too.
func taskFileOf(rel string) (rest string, ok bool) {
	dir, files, _ := strings.Cut(TaskFilesDir, "/")
	first, after, in := strings.Cut(rel, "/")
	second, rest, deeper := strings.Cut(after, "/")
	if in && deeper && strings.EqualFold(first, dir) && strings.EqualFold(second, files) {
		return rest, true
	}
	return "", false
}

// inTasksDir: rel is in the tasks' folder (_tasks/, the folder of the task
// files, their lists and the tasks' own files), its name in any case as
// taskFileOf reads it.
func inTasksDir(rel string) bool {
	first, _, in := strings.Cut(rel, "/")
	return in && strings.EqualFold(first, taskfiles.DirName)
}

// hiddenAs: what a commit message says for a path user may not see.
func hiddenAs(name string) string {
	first, _, _ := strings.Cut(name, "/")
	switch {
	case strings.EqualFold(first, GroupsDir):
		return "a group's page"
	case taskFile(name):
		return "a task's file"
	}
	return "a private page"
}
