// What a place is and where it is kept (docs/spec/users.md): with users, a
// folder is one user's (private/<user>/, which only that user sees), a
// group's (groups/<group>/, which whoever is in the group sees) or
// everyone's (anything else); what else lies under private/ or groups/ (a
// page in private/ itself, a folder of no user, of no group's name) is no
// one's. Without users everything is everyone's, and private/ and groups/
// are ordinary folders. A place says whose a page, a file, a task or a list
// is (placeOf, placeAt, ownerPlace, taskPlace, everyone), and here it
// answers what doesn't depend on who asks: which kind it is (shared,
// personal, forMembers), where it keeps what is its (folder, home,
// uploads), and whose it is under the names written for one use each
// (author, listsOwner, indexName). Nothing in this file takes an asker
// (TestAPlaceIsWhatItIsWhoeverAsks): who is in a place is membership.go's,
// who may see and change what is kept there access.go's.
//
// Where a place is kept is said here and nowhere else: in the server's Go
// code no place's folder is put together outside this file, and a path into
// one starts from the folder this file gives (the templates' texts and the
// browser's code spell the names themselves). Elsewhere code asks for a
// place's folder (place.folder, userFolder, groupFolder, ownerFolder for
// the task store; privateFolder in membership.go for an asker's own),
// whether a path is in the users' or the groups' folder (inUsersFolder,
// inGroupsFolder), and for the name of that folder of them all where it
// lists it or names it in a message (usersFolder, groupsFolder); the
// patterns that spell such a path in a text are here too. The routes are
// spelled where they are registered (/private, /groups/{group}, the
// uploads'), not built from these.
//
// This file, membership.go and placewords.go are where a place's kind and
// name are read, and a place is made with its fields only in the first
// two: access.go and the rest of the server's Go code ask the place what
// they want to know, get a place from placeOf, placeAt, ownerPlace,
// taskPlace or everyone(), and say a place in words or marks with a
// function of placewords.go (access_guard_test.go).
package main

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// privateDir is the folder of the users' private folders.
const privateDir = "private"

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
// (searchindex.go placePath, in the folder of the groups' index files): a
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
