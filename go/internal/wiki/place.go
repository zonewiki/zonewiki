// What a place is and where it is kept (docs/spec/users.md): with users, a
// folder in spaces/ is one user's (spaces/~/<user>/, which only that user
// sees) or a made space's (spaces/<name>/, which whoever its file's member
// list takes in sees: a group's folder is the space of its name), and
// anything outside spaces/ is everyone's; what else lies under spaces/ (a
// page in spaces/ itself, a folder of no user, of no space's name) is no
// one's, and so is all of private/ and groups/ at the wiki's top, where a
// user's and a group's pages were kept before spaces/. Without users
// everything is everyone's, and spaces/, private/ and groups/ are ordinary
// folders. A place says whose a page, a file, a task or a list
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
// place's folder (Place.Folder, UserFolder, SpaceFolder,
// OwnerFolder for the task store; PrivateFolder in membership.go for an
// asker's own), whether a path is in a user's or a group's folder
// (InUserFolder, InSpaceFolder), and for the name of the folder of them all
// where it lists it or names it in a message (SpacesFolder); the patterns
// that spell such a path in a text are here too. The routes are spelled
// where they are registered (/private, /groups/{group}, the uploads'), not
// built from these.
//
// This file, membership.go and placewords.go are where a place's kind and
// name are read, and a place is made with its fields only in the first
// two: access.go and the rest of the server's Go code ask the place what
// they want to know, get a place from PlaceOf, PlaceAt, OwnerPlace,
// PlaceOfTask or Everyone() (HistoryPlaceOf for what the history holds),
// and say a place in words or marks with a
// function of placewords.go (access_guard_test.go).

package wiki

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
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

// userMark: the name of the folder in spaces/ that holds the users'
// folders (spaces/~/alice/), the first letter of a personal space's name
// in an address ("~alice", AddressedFolder), and the one name a page's
// path may hold it as (UserMarkPlaced, mdtext.ToSlug).
const userMark = "~"

// usersDir: the folder of the users' folders, spaces/~: no place itself,
// what lies in it outside a user's folder is no one's (PlaceOf). Its own
// folder rather than beside the made spaces' in spaces/, so that a commit
// in one space rewrites a small tree, not one with an entry per user.
const usersDir = SpacesDir + "/" + userMark

// closedDirs: the folders at the wiki's top where, before spaces/, a user's
// pages were kept (private/<user>/) and a group's (groups/<group>/): with
// users no one's, whatever lies in them, so what is left there is shown to
// no one; what the history holds there is its former place's
// (HistoryPlaceOf).
var closedDirs = []string{closedPrivate, closedGroups}

// closedPrivate, closedGroups: the two closedDirs by name, the second for
// what a hidden path there is called (hiddenAs).
const (
	closedPrivate = "private"
	closedGroups  = "groups"
)

// keptDirs: the folders at the wiki's top whose paths a text may name as a
// place's that isn't everyone's (spaces/, and the closed private/ and
// groups/), as a pattern: what hides such a path in a commit message is
// made from it (privateNameRE).
var keptDirs = SpacesDir + "|" + strings.Join(closedDirs, "|")

// FormerUsersFolder, FormerGroupsFolder: the folders at the wiki's top
// where, before spaces/, a user's pages were kept (private/<user>/) and a
// group's (groups/<group>/), by their names: for the start that moves what
// is there into spaces/ (upgrade_spaces.go) and names what it leaves. No
// place's folder: with users what lies there is no one's (closedDirs).
func FormerUsersFolder() string { return closedPrivate }

// FormerGroupsFolder: the groups' folder before spaces/, as
// FormerUsersFolder says the users'.
func FormerGroupsFolder() string { return closedGroups }

// FormerFolder: the folder name had in the folder of folders dir before
// spaces/ ("private/alice", "groups/dev"), dir one of FormerUsersFolder and
// FormerGroupsFolder, the name unchecked.
func FormerFolder(dir, name string) string { return dir + "/" + name }

// TopNamesKept: the names at the wiki's top that, with users, are no
// place's own whatever lies there (spaces, private, groups): a folder of
// that name, or a page (spaces.md), outside every user's and group's
// folder. The start that moves private/ and groups/ into spaces/ stops for
// such a page, and for a folder spaces/ the wiki had of its own.
func TopNamesKept() []string { return append([]string{SpacesDir}, closedDirs...) }

// FormerIndexFolder: the folder in .zone/index/ the groups' index files
// were kept in before spaces/ (groups), which the move into spaces/
// removes: its files are a cache that nothing reads any more.
func FormerIndexFolder() string { return closedGroups }

// FormerUploadRE: a link to an upload kept in a user's or a group's folder
// before spaces/ ("/private/alice/_assets/f.png", "/groups/dev/_assets/x"),
// as the routes served them then, from the start of the path to the
// folder's _assets/: group 1 what is before it (nothing, or a character
// no path holds), group 2 the folder of folders (private or groups), group
// 3 the folder's name. The move into spaces/ re-points such links to the
// folder's new place (upgrade_spaces.go).
var FormerUploadRE = regexp.MustCompile(`(^|[^\p{L}\p{N}\p{M}_./~%-])/(` + strings.Join(closedDirs, "|") + `)/([a-z0-9-]+)/_assets/`)

// SpacesFolder: the folder that holds the users' and the groups' folders
// (spaces), no place itself: what lies in it outside such a folder is no
// one's (PlaceOf). For what takes that folder as a whole: lists it (what is
// in it, what lies uncommitted there), compares with it, or names it in a
// message or a log line. A place's own folder is UserFolder or
// SpaceFolder, never this with a name joined to it, and whether a path
// is in one is InUserFolder or InSpaceFolder, never this compared with a
// part of it.
func SpacesFolder() string { return SpacesDir }

// spacesFolderKey: the watch key is spaces/ itself or spaces/~/ (holdsFolders):
// no one's place, whose watch lists only what its user sees below it.
func spacesFolderKey(key string) bool {
	folder, ok := strings.CutSuffix(key, "/")
	return ok && holdsFolders(folder)
}

// holdsFolders: rel (slash-separated, cleaned) is spaces/ itself or the
// users' folder in it, spaces/~, spaces in any case: a folder that holds
// places' folders and is no place itself, where what is put straight in it
// is no one's, so no folder a page may be put in, but walked, watched and
// listed for the places below it.
func holdsFolders(rel string) bool {
	dir, rest, found := strings.Cut(rel, "/")
	return strings.EqualFold(dir, SpacesDir) && (!found || rest == userMark)
}

// InUserFolder, InSpaceFolder: the path p (slash-separated, relative to the
// wiki) is in a user's folder ("spaces/~/alice/x", "spaces/~/alice"), or in
// a group's ("spaces/dev/x"): it starts with spaces/~/ and a name, as
// spelled, or its first name is spaces and its second is there and doesn't
// start with "~". Not whose it is (PlaceOf, which cleans the path, folds
// its case and knows the users): what asks this cleans or folds p first
// where it means to.
func InUserFolder(p string) bool {
	user, ok := strings.CutPrefix(p, usersDir+"/")
	return ok && user != "" && !strings.HasPrefix(user, "/")
}

// spaceTopByName: folder is a space's own folder or one above it by its
// names alone: the wiki's top, spaces, spaces/<name>, spaces/~ and
// spaces/~/<name>, spelt as PlaceOf reads them (the top folder as EqualFold
// folds it: spaceſ too). Not by PlaceOf, which takes spaces/~/<name> for
// no one's where no user has that name: so what a door answers of it
// (Move folder…'s refusal, SpaceTop) is alike whether the space or user is
// there or not.
func spaceTopByName(folder string) bool {
	parts := strings.Split(folder, "/")
	if !strings.EqualFold(parts[0], SpacesDir) {
		return folder == ""
	}
	return len(parts) <= 2 || len(parts) == 3 && parts[1] == userMark
}

// privateTop: folder is a private space's own folder,
// spaces/~/<user>/<name> as PlaceOf finds the space (PlaceAt), in any
// case it folds.
func (wk *Wiki) privateTop(folder string) bool {
	p := wk.PlaceOf(folder + "/x")
	return p.Space != "" && strings.EqualFold(p.Folder(), folder)
}

// InSpaceFolder: p is in a made space's folder, as InUserFolder says of a
// user's.
func InSpaceFolder(p string) bool {
	dir, rest, _ := strings.Cut(p, "/")
	return dir == SpacesDir && rest != "" && !strings.HasPrefix(rest, userMark)
}

// UserMarkPlaced: every "~" in the path p (slash-separated, cleaned) is
// the users' folder, the whole of the second name under spaces/ (in any
// case of spaces, as PlaceOf reads it): a page's or a folder's name holds
// it nowhere else (SafePath, IterPages; mdtext.ToSlug makes no other),
// with users or without, so "spaces/~alice/x" is refused. And what is in
// that folder is a user's name that would be opened without it: not empty
// ("spaces/~//x" cleaned), nor starting with "_" ("spaces/~/_x"), as
// Zonewiki's own folders do, which SafePath opens and IterPages lists
// nothing in.
func UserMarkPlaced(p string) bool {
	if !strings.Contains(p, userMark) {
		return true
	}
	dir, rest, _ := strings.Cut(p, "/")
	mark, after, inside := strings.Cut(rest, "/")
	if !strings.EqualFold(dir, SpacesDir) || mark != userMark || strings.Contains(after, userMark) {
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
	Name string    // the user (OfUser), the group (OfSpace) or the task (ofTask, its id) whose it is, else ""
	// Space: of a user's place, the private space's name, its folder
	// spaces/~/<user>/<space>; "" for the personal space, spaces/~/<user>,
	// and for every other kind. Who is in it is the personal space's
	// question alone (membersIn reads Kind and Name), so a private space is
	// seen by its user alone, as everything of their folder is.
	Space string
}

// PlaceKind: whose a place is: no one's, everyone's, a user's, a group's, or
// a task's files'. Read only in place.go, membership.go and placewords.go;
// elsewhere code asks the place what it wants to know (Place.Personal,
// Place.Shared …).
type PlaceKind int

const (
	OfNoOne    PlaceKind = iota // the first, so a place's zero value: in spaces/ but in no user's folder nor a group's ("spaces/~/carol/x", "spaces/~/alice" itself, "spaces/~/x", "spaces/~alice/x", "spaces/x_y/z"), or in private/ or groups/
	OfEveryone                  // shared: outside spaces/, private/ and groups/, or a wiki without users
	OfUser                      // in spaces/~/<user>/
	OfSpace                     // in spaces/<name>/: a made space's, whoever its file's list takes in now (nobody, too; with no file, nobody)
	ofTask                      // a task's files, in _tasks/files/<id>/: whoever sees the task (PlaceOfTask; no page is there, so PlaceOf never says it)
	ofGuide                     // the wiki's guide (wiki-guide, the AGENTS.md and CLAUDE.md at the top, what they pull in): a place of its own, every user reads it, admins write it
)

// Everyone: the shared place, everyone's: the wiki's pages outside spaces/
// (and the closed private/ and groups/) and its uploads in _assets/, a shared list's tasks, and all
// there is in a wiki without users.
func Everyone() Place { return Place{Kind: OfEveryone} }

// TaskFilesDir: the folder of the tasks' files in a space's folder, a
// folder a task (_tasks/files/<id>/_assets/<file>; spaces/dev/_tasks/files/…
// for a task of dev): a file attached to a task is kept in the task's
// space (TaskFilesFolder; a new task's dialog's in its uploader's own until
// the task is made), seen by who sees the task, and goes with it to
// another space (Wiki.carryTaskFiles). Its address stays this one,
// /_tasks/files/<id>/_assets/<file>, wherever the task is: the route finds
// the file by the task (Wiki.keptFolder), so no task's text names a space.
const TaskFilesDir = taskfiles.DirName + "/files"

// TaskFilesFolder: the folder the files of the task id of owner are kept
// in, relative to the wiki: _tasks/files/<id> in owner's folder
// (OwnerFolder: the main space's at the wiki's top).
func TaskFilesFolder(owner Owner, id string) string {
	return path.Join(OwnerFolder(owner), TaskFilesDir, id)
}

// taskFilesOwner: whose folder the files of the task id are kept in: the
// task's owner; for an id no task has, its dialog's uploader's own space
// (ClaimUnsaved), where the files a new task's dialog sends wait for the
// task and are committed as theirs alone; else the main space's (a task
// deleted for good there).
func (wk *Wiki) taskFilesOwner(id string) Owner {
	if t := wk.TaskFiles.Find(id); t != nil && t.ID == id {
		return t.Owner
	}
	if by := wk.unsavedBy(id); by != "" {
		return taskmodel.UserOwner(by)
	}
	return taskmodel.SharedOwner
}

// keptFolder: where the uploads of p are on disk, relative to the wiki:
// a page's place's as uploads says; a task's (PlaceOfTask) in the
// folder of the task's space (taskFilesOwner), whose address uploads
// keeps. ok false for no one's, which keeps none.
func (wk *Wiki) keptFolder(p Place) (string, bool) {
	if p.Kind == ofTask {
		return TaskFilesFolder(wk.taskFilesOwner(p.Name), p.Name) + "/_assets", true
	}
	return p.uploads()
}

// taskFolderAnywhere: some space's folder holds a folder of the task id's
// files (_tasks/files/<id> at the top or in spaces/*/), as the file system
// spells it: an id whose files are there, a deleted task's among them.
func (wk *Wiki) taskFolderAnywhere(id string) bool {
	for _, folder := range wk.taskFilesFolders() {
		if _, err := os.Lstat(filepath.Join(wk.Cfg.Data, filepath.FromSlash(folder), id)); err == nil {
			return true
		}
	}
	return false
}

// taskFilesFolders: every space's folder of tasks' files that is there
// (_tasks/files at the top, spaces/<name>/_tasks/files,
// spaces/~/<user>/_tasks/files), relative to the wiki, as the file system
// spells them.
func (wk *Wiki) taskFilesFolders() []string {
	out := []string{TaskFilesDir}
	for _, folder := range wk.foldersOnDisk() {
		if Exists(filepath.Join(wk.Cfg.Data, filepath.FromSlash(folder), filepath.FromSlash(TaskFilesDir))) {
			out = append(out, folder+"/"+TaskFilesDir)
		}
	}
	return out
}

// foldersOnDisk: the folders in spaces/ and in spaces/~/ as the file
// system spells them, relative to the wiki (spaces/dev, spaces/~/alice),
// whoever's they are or not: not spaces/~ itself, nor a file.
func (wk *Wiki) foldersOnDisk() []string {
	var out []string
	for _, dir := range []string{SpacesDir, usersDir} {
		entries, _ := os.ReadDir(filepath.Join(wk.Cfg.Data, filepath.FromSlash(dir)))
		for _, e := range entries {
			if e.IsDir() && dir+"/"+e.Name() != usersDir {
				out = append(out, dir+"/"+e.Name())
			}
		}
	}
	return out
}

// taskFolderRE: a task's id as a folder's name: a uuid as Zonewiki makes them, or
// what an import brought, as long as it is one plain word.
var taskFolderRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// PlaceOfTask: the place of the files of the task id.
func PlaceOfTask(id string) Place { return Place{Kind: ofTask, Name: id} }

// PlaceOf: the place of the page slug, or of the file rel (slash-separated,
// relative to the wiki): spaces/~/<user>/… is that user's, spaces/<name>/…
// the made space's of that name (spaceName), anything else in spaces/ no
// one's (spaces/~ and what lies straight in it, a folder of no user, a
// name starting with "~" as spaces/~alice/), and so is spaces itself and
// all of private/ and groups/ (the names alone too, a page "private" at
// the top), the rest everyone's. A space's folder is its space's whether
// or not its list takes anyone in, or there is a file of it: so what is
// shared never depends on who is in which space, and emptying a list
// publishes nothing. The users' folders are in spaces/~/, a name no
// space's starts with, so spaces/alice/ is the space alice's, never the
// user's. Without users nothing is private. It is judged as SafePath
// opens it, cleaned ("spaces/~/bob/../alice/x" is alice's), and in any
// case: where file names don't tell case apart, "Spaces/~/Alice" is
// spaces/~/alice, and so is "SPACES" or "ſpaces" (ſ is an s to a
// case-insensitive volume, which folds case as EqualFold does).
func (wk *Wiki) PlaceOf(rel string) Place { return wk.placeOf(rel, true) }

// placeApart: the place of the page slug as PlaceOf says it but for the
// wiki's guide's pulls (wikiGuidePulls): where the page is kept by its
// path, a page of the main space's folder the main space's whether or not
// a line "@page.md" of the guide pulls it in (guidePullsRefused).
func (wk *Wiki) placeApart(slug string) Place { return wk.placeOf(slug, false) }

// placeOf: PlaceOf, the wiki's guide's pulls counted or not (pulls).
func (wk *Wiki) placeOf(rel string, pulls bool) Place {
	s := wk.Settings()
	if s == nil || s.Users == nil { // no settings yet: a text function's test
		return Everyone()
	}
	dir, rest, found := strings.Cut(path.Clean(rel), "/")
	if !found {
		dir = strings.TrimSuffix(dir, ".md") // the page of that name, as git names its file
	}
	switch {
	case slices.ContainsFunc(closedDirs, func(c string) bool { return strings.EqualFold(dir, c) }):
		return Place{Kind: OfNoOne}
	case !strings.EqualFold(dir, SpacesDir) && wk.wikiGuide(path.Clean(rel), dir, found, pulls):
		return Place{Kind: ofGuide}
	case !strings.EqualFold(dir, SpacesDir):
		return Everyone()
	case !found:
		return Place{Kind: OfNoOne}
	}
	name, after, inside := strings.Cut(strings.ToLower(rest), "/")
	user, below, in := strings.Cut(after, "/")
	switch {
	case !inside:
		return Place{Kind: OfNoOne}
	case name == userMark && in && user != "" && s.Users[user] != nil:
		return Place{Kind: OfUser, Name: user, Space: s.spaces.privateIn(user, below)}
	case !strings.HasPrefix(name, userMark):
		return spacePlace(name)
	}
	return Place{Kind: OfNoOne}
}

// privateIn: the private space of user that below (what lies in their
// folder, its case folded) is in: its first name where a folder is below
// it and the space book has a file of that name under that very user
// (privateSpace: one that can't be read is none), the name as the file's
// is written; "" for the personal space, as without the file. Never from
// the path alone, so a folder with no file is the personal space's, and a
// look-alike spelling ("journaſ") another folder's.
func (b *spaceBook) privateIn(user, below string) string {
	space, _, deeper := strings.Cut(below, "/")
	if !deeper || !b.privateSpace(user, space) {
		return ""
	}
	return space
}

// privateUnread: the private space of user that below (as privateIn has
// it) may be, where the space book can't say: its file is there and can't
// be read, or user's files, or the spaces' folder, can't be listed
// (unlisted); false where it is a space or its file isn't there (the
// personal space's folder).
func (b *spaceBook) privateUnread(user, below string) (string, bool) {
	space, _, deeper := strings.Cut(below, "/")
	if b == nil || !deeper {
		return "", false
	}
	if k := b.private[user][space]; b.unread.all || b.unread.users[user] || k != nil && k.Broken != "" {
		return space, true
	}
	return "", false
}

// spaceGoneIn: p is a private space whose file the settings s don't keep,
// or keep and can't read (privateSpace): one removed, or never made, whose
// tasks no one sees (seesTasksAt). The book only denies here, never grants.
func (s *Settings) spaceGoneIn(p Place) bool {
	return p.Kind == OfUser && p.Space != "" && !s.spaces.privateSpace(p.Name, p.Space)
}

// wikiGuide: the path clean (cleaned; dir its first name, without .md
// where it is all of it, found: there is more) outside spaces/ is the
// wiki's guide: the page wiki-guide or a guide's file (AGENTS.md,
// CLAUDE.md) at the top, in any case, as guidePage takes them, or a page
// they pull in (wikiGuidePulls) as it is spelled, where pulls.
func (wk *Wiki) wikiGuide(clean, dir string, found, pulls bool) bool {
	if !found && (strings.EqualFold(dir, GuideSlug) || GuideFiles[strings.ToLower(dir)+".md"]) {
		return true
	}
	return pulls && wk.Cfg != nil && wk.wikiGuidePulls()[strings.TrimSuffix(clean, ".md")]
}

// inMainFolder: rel (slash-separated, cleaned, relative to the wiki) lies
// in the main space's folder, by its names alone: not in spaces/ or the
// closed private/ and groups/ (any case, as PlaceOf reads them), not in or
// below a folder of Zonewiki's own (_…, .…). Where the wiki's guide may
// pull a page in from (wikiGuidePulls), which can't ask PlaceOf.
func inMainFolder(rel string) bool {
	parts := strings.Split(rel, "/")
	if len(parts) > 1 && slices.ContainsFunc(TopNamesKept(), func(d string) bool { return strings.EqualFold(parts[0], d) }) {
		return false
	}
	for _, part := range parts[:len(parts)-1] {
		if strings.HasPrefix(part, "_") || strings.HasPrefix(part, ".") || part == ".." {
			return false
		}
	}
	return rel != "" && !strings.HasPrefix(rel, "/")
}

// spaceName: name can be a made space's, the name of its folder in
// spaces/ and of its file in .zone/spaces/: as a group's may be
// (GroupNameRE), but none of the words that stand for a place or an entry
// wherever a space is named (private, main, everyone, admins), nor shared,
// which once named the main space's lists (sharedWord), so that no folder
// of such a name is ever read as a made space's.
func spaceName(name string) bool {
	switch name {
	case closedPrivate, "main", everyoneEntry, adminsEntry, sharedWord:
		return false
	}
	return GroupNameRE.MatchString(name)
}

// spacePlace: the place of the made space name, whose folder is
// spaces/<name>/: who is in it is what its file says, and with no file no
// one; no one's for a name no space can have (spaceName).
func spacePlace(name string) Place {
	if spaceName(name) {
		return Place{Kind: OfSpace, Name: name}
	}
	return Place{Kind: OfNoOne}
}

// keptNowhere: what with users nothing can be kept at rel (slash-separated,
// relative to the wiki), by its name alone, whoever asks and whoever the
// users are: the name spaces itself (a page or a file of that name at the
// top, never in it), and private/ and groups/ at the top, those names too,
// in any case as PlaceOf reads them. The folder it is in (or is), as
// Zonewiki spells it, and whether rel is the name of spaces/. Not a path in
// spaces/ that is no one's (spaces/~/ghost/x, spaces/x_y/z): whether that is
// a user's depends on who the users are, which a refusal doesn't tell.
func (wk *Wiki) keptNowhere(rel string) (folder string, spaces, ok bool) {
	if s := wk.Settings(); s == nil || s.Users == nil {
		return "", false, false
	}
	dir, _, found := strings.Cut(path.Clean(rel), "/")
	if !found {
		dir = strings.TrimSuffix(dir, ".md")
	}
	for _, c := range closedDirs {
		if strings.EqualFold(dir, c) {
			return c, false, true
		}
	}
	if !found && strings.EqualFold(dir, SpacesDir) {
		return SpacesDir, true, true
	}
	return "", false, false
}

// HistoryPlaceOf: the place whose people read what the history holds at
// rel (a file as git names it, or a slug): PlaceOf's, but a path in
// private/<user>/ or groups/<group>/, where a user's and a group's pages
// were kept before spaces/, is in the place it became, as PlaceOf judged
// it there before: a user's of that name now (one removed and added again
// has it again), a group's of that name (whoever is in it now; a name a
// group went by before is no group's). Cleaned, and in any ASCII case,
// as git's icase pathspec finds a folder for the name checks
// (folderHasHistory): a letter only Unicode folds to one of theirs (the
// Kelvin sign, ſ) makes the path no one's, so no name check misses what
// is read here; anything else there no one's too. What the history holds
// in spaces/ is read the same way, a user's (~) and a group's folder alike,
// where PlaceOf, for what is on disk, folds every case: ſpaces/kit/ or a
// Kelvin-sign Kit is no one's in the past. For the doors that read the past
// alone (CanSeeInHistory): what lies in those folders now is PlaceOf's, no
// one's.
func (wk *Wiki) HistoryPlaceOf(rel string) Place {
	s := wk.Settings()
	dir, rest, _ := strings.Cut(path.Clean(rel), "/")
	name, after, inside := strings.Cut(asciiLower(rest), "/")
	user, _, in := strings.Cut(after, "/")
	switch {
	case s == nil || s.Users == nil:
	case asciiLower(dir) == SpacesDir && !inside:
		return Place{Kind: OfNoOne}
	case asciiLower(dir) == closedPrivate && inside && s.Users[name] != nil:
		return Place{Kind: OfUser, Name: name}
	case asciiLower(dir) == SpacesDir && name == userMark && in && UserNameRE.MatchString(user) && s.Users[user] != nil:
		return Place{Kind: OfUser, Name: user}
	case asciiLower(dir) == closedGroups && inside && GroupNameRE.MatchString(name),
		asciiLower(dir) == SpacesDir && GroupNameRE.MatchString(name):
		return spacePlace(name)
	case asciiLower(dir) == SpacesDir, strings.EqualFold(dir, SpacesDir):
		return Place{Kind: OfNoOne} // a spelling the name check (:(icase), A–Z alone) can't find
	}
	return wk.PlaceOf(rel)
}

// OnePast: files at a and at b (as git names them) are in one place as
// the history reads it (HistoryPlaceOf), the wiki's guide counted as the
// main space's (whose people find it, and each version is still asked of
// its own path): a rename between them is one a page's history follows,
// one between two places a move to another space, where its history
// starts (GitLog).
func (wk *Wiki) OnePast(a, b string) bool {
	return wk.HistoryPlaceOf(a).spaceOfPast() == wk.HistoryPlaceOf(b).spaceOfPast()
}

// spaceOfPast: the space p's history belongs to (OnePast): the main
// space's for the wiki's guide, p's own for any other.
func (p Place) spaceOfPast() Place {
	if p.Kind == ofGuide {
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
	name = asciiLower(name)
	switch {
	case !inside:
	case asciiLower(dir) == closedPrivate && UserNameRE.MatchString(name):
		return UserFolder(name) + "/" + after, true
	case asciiLower(dir) == closedGroups && GroupNameRE.MatchString(name):
		return SpaceFolder(name) + "/" + after, true
	}
	return "", false
}

// asciiLower: s with A–Z in small letters, every other letter as it is.
func asciiLower(s string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}

// inFormerFolders: with users, rel (a slug, or a file as git names it)
// lies in private/ or groups/ at the wiki's top, in any case as PlaceOf
// reads it: what is left there is no one's, and no one's change writes it
// (pagesToRewrite). A page of the name at the top is no part of it.
func (wk *Wiki) inFormerFolders(rel string) bool {
	if s := wk.Settings(); s == nil || s.Users == nil {
		return false
	}
	dir, _, found := strings.Cut(path.Clean(rel), "/")
	return found && slices.ContainsFunc(closedDirs, func(c string) bool { return strings.EqualFold(dir, c) })
}

// UserFolders, SpaceFolders: every folder the history may hold the user's
// (or the group's) pages in under the name: its folder in spaces/, and the
// one before spaces/ (private/<name>, groups/<name>), whose history is its
// too (HistoryPlaceOf). For what asks whether a name left a history.
func UserFolders(name string) []string { return []string{UserFolder(name), closedPrivate + "/" + name} }

// SpaceFolders: a made space's, as UserFolders the user's.
func SpaceFolders(group string) []string {
	return []string{SpaceFolder(group), closedGroups + "/" + group}
}

// PlaceAt: the place whose folder (Place.Folder) is folder, exactly as it
// is spelled: a user's ("spaces/~/alice", of a user there is) or a group's
// ("spaces/dev", a name a group can have), as a route or a link names it.
// ok false for any other folder (one that only folds to a place's,
// "spaces/~/Alice"; of no user; everyone's; no one's), and the place then
// no one's: what it gives is PlaceOf's answer, never a place PlaceOf
// wouldn't give.
func (wk *Wiki) PlaceAt(folder string) (Place, bool) {
	if p := wk.PlaceOf(folder + "/x"); p.Folder() != "" && p.Folder() == folder {
		return p, true
	}
	return Place{}, false
}

// GroupPlace: the place of the group named group, as a route, a form or a
// tool names it: its folder's (PlaceAt of SpaceFolder), when that is a
// group's place. ok false for any other name, and the place no one's: a
// name no group can have, and above all a personal space's ("~alice",
// whose SpaceFolder spaces/~alice is no one's), which is never a group's.
func (wk *Wiki) GroupPlace(group string) (Place, bool) {
	if p, ok := wk.PlaceAt(SpaceFolder(group)); ok && p.Kind == OfSpace {
		return p, true
	}
	return Place{}, false
}

// Shared: everyone's.
func (p Place) Shared() bool { return p.Kind == OfEveryone }

// WikiGuide: the wiki's guide, its own place: read by every user and
// written by admins whatever the main space's list says.
func (p Place) WikiGuide() bool { return p.Kind == ofGuide }

// Personal: one user's alone, their private place: what is kept there is
// seen by no one else and done in their name (no Discuss… on a page there,
// Make shared… from it, a note in it, a tag on it theirs alone).
func (p Place) Personal() bool { return p.Kind == OfUser }

// ForMembers: who sees it is who is in it now, whoever that is (nobody,
// too): a group's place, which has members and a name, a home page of its
// own, and the module Groups.
func (p Place) ForMembers() bool { return p.Kind == OfSpace }

// author: who made a change found at p that Zonewiki didn't see made (a
// file written on disk, an edit from before a restart): the user of a
// personal place, the one person who writes there; "" anywhere else, where
// that is no one in particular (CommitOthersDrafts commits it as
// Zonewiki's).
func (p Place) author() string { return p.User() }

// listsOwner: whose lists a list's plain name means on a page kept at p, as
// the task store names an owner (OwnerPlace): its space's (a private
// space's own, not its user's), the main space's for a place that keeps no
// tasks (ListOnPage). So also whose rename of a list rewrites a plain name
// on that page.
func (p Place) listsOwner() Owner {
	o, _ := p.tasksOwner()
	return o
}

// listsOwnerAt: whose lists a plain list name means on the page at path:
// its place's (listsOwner), but in a folder of a user's that may be a
// private space the space book can't read (privateUnread) that space's,
// whose lists no one reads while it can't (seesTasksAt): no list, never
// its user's own.
func (wk *Wiki) listsOwnerAt(path string) Owner {
	p := wk.PlaceOf(path)
	if p.Kind != OfUser || p.Space != "" {
		return p.listsOwner()
	}
	below, _ := strings.CutPrefix(strings.ToLower(path), UserFolder(p.Name)+"/")
	if space, unread := wk.Settings().spaces.privateUnread(p.Name, below); unread {
		return taskmodel.PrivateSpaceOwner(p.Name, space)
	}
	return p.listsOwner()
}

// tasksOwner: whose tasks and lists are kept at p, as the task store names
// an owner (OwnerPlace the other way): everyone's, the user's, the private
// space's (asked before the user's), the space's; false for a place that
// keeps none.
func (p Place) tasksOwner() (Owner, bool) {
	if p.Kind == OfUser && p.Space != "" {
		return taskmodel.PrivateSpaceOwner(p.User(), p.Space), true
	}
	switch p.Kind {
	case OfEveryone:
		return taskmodel.SharedOwner, true
	case OfUser:
		return taskmodel.UserOwner(p.User()), true
	case OfSpace:
		return taskmodel.SpaceOwner(p.Group()), true
	}
	return taskmodel.SharedOwner, false
}

// home: the slug of the place's home page, the hub of its pages: the
// wiki's own (index) for everyone's, the index of its folder for a user's
// (PrivateHomeSlug) and a group's (GroupHomeSlug); "" for a task's files
// and no one's, which have none.
func (p Place) home() string {
	switch p.Kind {
	case OfEveryone:
		return "index"
	case OfUser, OfSpace:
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
	if p.Kind == OfSpace && GroupNameRE.MatchString(p.Name) {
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
	if p.Kind == OfSpace {
		return p.Name
	}
	return ""
}

// Folder: the place's folder ("spaces/~/alice", a private space's
// "spaces/~/alice/journal", "spaces/dev"), "" for the shared pages (the
// wiki itself) and for no one's.
func (p Place) Folder() string {
	switch p.Kind {
	case OfUser:
		return UserFolder(p.Name) + p.spaceSuffix()
	case OfSpace:
		return SpaceFolder(p.Name)
	case ofTask:
		return TaskFilesDir + "/" + p.Name
	}
	return ""
}

// lists: what is kept at q is listed in a folder of p's, the place of
// what is put in that folder (ListFolder): p's own, and a private space's
// in its user's personal folder, whose folder is one of theirs. So the main
// space's top leaves spaces/ out and a made space's folder another's, while
// a user's personal folder still shows their private spaces' folders.
func (p Place) lists(q Place) bool {
	return p.Folder() == q.Folder() || p.Kind == OfUser && p.Space == "" && q.Kind == OfUser && q.Name == p.Name
}

// samePeople: what moves from p to q stays with the same people by the
// places alone: one place, or two private spaces of one user (their
// personal space among them), which their user alone sees. Such a move
// asks nothing, as one inside a space doesn't (moveQuestion).
func (p Place) samePeople(q Place) bool {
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
	return Place{Kind: OfUser, Name: user, Space: space}.Folder()
}

// UserFolder: the folder the user name's private pages are kept in
// ("spaces/~/alice"), as SpaceFolder is a made space's ("spaces/dev"), by
// the name alone: for where such a folder is (a user who was removed, a
// group that is being renamed or ended, a page to be filed there), with
// users or without, the name unchecked. A folder, not a place: whose what
// is kept there is, and who sees it, is PlaceOf's to judge (no one's for a
// folder no group can be named as, or of no user; everyone's without
// users). PrivateFolder(user) is the asker's own, where they have one.
func UserFolder(name string) string { return usersDir + "/" + name }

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
	if user, mine := strings.CutPrefix(name, userMark); mine {
		return UserFolder(user)
	}
	return SpaceFolder(name)
}

// addressedPlace: the place whose folder an address names as folder
// (addressFolder the other way: "spaces/~alice", "spaces/~alice/journal",
// "spaces/dev", "" for the main space's); ok false, the place no one's,
// for a folder that is no place's.
func (wk *Wiki) addressedPlace(folder string) (Place, bool) {
	if folder == "" {
		return Everyone(), true
	}
	name, ok := strings.CutPrefix(folder, SpacesDir+"/")
	if !ok {
		return Place{}, false
	}
	return wk.PlaceAt(AddressedFolder(name))
}

// addressFolder: the place's folder as an address names it (AddressedFolder
// the other way): a user's by the personal space's name, "spaces/~alice",
// a private space's by that and its own, "spaces/~alice/journal"; any
// other its Folder.
func (p Place) addressFolder() string {
	if p.Kind == OfUser {
		return SpaceFolder(userMark+p.Name) + p.spaceSuffix()
	}
	return p.Folder()
}

// FolderAddress: the path rel (slash-separated) as an address names it: in
// a user's folder by the personal space's name ("spaces/~/alice/_assets/x"
// is "spaces/~alice/_assets/x", and one of her private space journal's
// "spaces/~alice/journal/_assets/x"), any other as it is. For a link to an
// upload made from where it is kept (the move into spaces/ re-pointing one).
func FolderAddress(rel string) string {
	if !InUserFolder(rel) {
		return rel
	}
	return SpaceFolder(userMark + strings.TrimPrefix(rel, usersDir+"/"))
}

// OwnerPlace: the place of the tasks and lists of owner, as the task store
// files them (Store.Dir): the shared owner's everyone's, a user's
// (Owner.User) their private place, a private space's (Owner.Space, asked
// first) that space's, by the names alone (seesTasksAt denies one without
// its file; one OwnerFolder can't file no one's), a group's (Owner.Group)
// the group's: where a task is kept is who sees it, as for a page
// (PlaceOf). Without users nothing is anyone's.
func (wk *Wiki) OwnerPlace(owner Owner) Place {
	if wk.Settings().Users == nil || owner.Shared() {
		return Everyone()
	}
	if g, ok := owner.Group(); ok {
		return spacePlace(g)
	}
	if OwnerFolder(owner) == noOnesFolder {
		return Place{}
	}
	u, _ := owner.User()
	space, _ := owner.Space()
	return Place{Kind: OfUser, Name: u, Space: space}
}

// noOnesFolder: the folder OwnerFolder gives an owner it can't file, one
// whose name FolderOwner wouldn't read back: spaces/~ itself, no one's
// place, read as no one's tasks, so a mistake there is kept from everyone.
const noOnesFolder = usersDir

// OwnerFolder: the folder the task store keeps owner's files in, relative
// to the wiki (Store.Folder; its _tasks/ is Store.Dir): "" for the shared
// ones (the wiki itself), a user's private folder for theirs, a private
// space's folder for its (asked before the user's), a group's for a
// group's. For any owner, with users or without; one with a "/" (a private
// space's, or so spelled) only where FolderOwner reads its folder back as
// it (names that could be a user's and a space's), any other the no one's
// folder (noOnesFolder: "alice/../x" is never spaces/~/x, nor "alice/"
// alice's own). Who sees what is kept there is OwnerPlace's question.
func OwnerFolder(owner Owner) string {
	if g, ok := owner.Group(); ok {
		return SpaceFolder(g)
	}
	u, ok := owner.User()
	if !ok {
		return ""
	}
	space, spaced := owner.Space()
	if !spaced && !strings.Contains(u, "/") {
		return UserFolder(u)
	}
	if back, ok := FolderOwner(PrivateSpaceFolder(u, space)); !spaced || !ok || back != owner {
		return noOnesFolder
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
func FolderOwner(folder string) (Owner, bool) {
	dir, name, _ := strings.Cut(folder, "/")
	user, mine := strings.CutPrefix(name, userMark+"/")
	switch {
	case dir != SpacesDir || name == "":
		return taskmodel.SharedOwner, false
	case mine && strings.Count(user, "/") == 1:
		return privateSpaceOwner(folder, user)
	case mine && user != "" && !strings.Contains(user, "/") && UserMarkPlaced(folder) && taskmodel.UserOwner(user).Private():
		return taskmodel.UserOwner(user), true
	case !mine && !strings.HasPrefix(name, userMark) && !strings.Contains(name, "/"):
		return taskmodel.SpaceOwner(name), true
	}
	return taskmodel.SharedOwner, false
}

// privateSpaceOwner: whose task files the folder spaces/~/<rel> holds, rel
// "<user>/<space>": that private space's where the user's name could be a
// user's (UserNameRE, UserMarkPlaced) and the space's a private space's
// (privateSpaceName), as spelled; false for any other.
func privateSpaceOwner(folder, rel string) (Owner, bool) {
	user, space, _ := strings.Cut(rel, "/")
	if !UserNameRE.MatchString(user) || !UserMarkPlaced(folder) || !privateSpaceName(space) {
		return taskmodel.SharedOwner, false
	}
	return taskmodel.PrivateSpaceOwner(user, space), true
}

// StrayPrivate: what lies in spaces/~/ outside every user's folder (seen
// by no one), and in spaces/ under a name starting with "~" but the users'
// folder, for a warning at start: the folder of a user who was removed, a
// file so named, a folder spelled as no user's is (spaces/~alice/), or
// spaces/~ itself as a file. What else lies in spaces/ that no one sees is
// StraySpaces'.
func (wk *Wiki) StrayPrivate() []string {
	if wk.Settings().Users == nil {
		return nil
	}
	var stray []string
	entries, _ := os.ReadDir(filepath.Join(wk.Cfg.Data, SpacesDir))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), userMark) && (e.Name() != userMark || !e.IsDir()) {
			stray = append(stray, SpaceFolder(e.Name()))
		}
	}
	entries, _ = os.ReadDir(filepath.Join(wk.Cfg.Data, filepath.FromSlash(usersDir)))
	for _, e := range entries {
		if !e.IsDir() || wk.Settings().Users[strings.ToLower(e.Name())] == nil {
			stray = append(stray, UserFolder(e.Name()))
		}
	}
	return stray
}

// folderUser: the user whose folder rel is (spaces/~/<name> exactly,
// spaces in any case, the rest as spelled), the name unchecked; ok false
// for any other path.
func folderUser(rel string) (string, bool) {
	dir, rest, _ := strings.Cut(rel, "/")
	user, mine := strings.CutPrefix(rest, userMark+"/")
	return user, strings.EqualFold(dir, SpacesDir) && mine && user != "" && !strings.Contains(user, "/")
}

// madeSpacesOnDisk: the names of the folders in spaces/ that are made
// spaces' (spaceName: not the users' folder, ~), A–Z, whatever the spaces'
// files say: a folder with no file is a space, no one's. No spaces/ is
// none; one that can't be listed is the error too, with what was read.
func (wk *Wiki) madeSpacesOnDisk() ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(wk.Cfg.Data, SpacesDir))
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && spaceName(e.Name()) {
			names = append(names, e.Name())
		}
	}
	return names, err
}

// spacesFolderStat: spaces/ as it is on disk (nil when it isn't there),
// whose time changes when a folder in it comes or goes.
func (wk *Wiki) spacesFolderStat() os.FileInfo {
	st, _ := os.Stat(filepath.Join(wk.Cfg.Data, SpacesDir))
	return st
}

// ClosedFolders: the folders at the wiki's top that, with users, are no
// one's (private/, groups/) and are there, by their names as on disk, for
// a warning at start: what lies in them no one sees.
func (wk *Wiki) ClosedFolders() []string {
	if wk.Settings().Users == nil {
		return nil
	}
	entries, _ := os.ReadDir(wk.Cfg.Data)
	var found []string
	for _, e := range entries {
		if slices.ContainsFunc(closedDirs, func(c string) bool { return strings.EqualFold(e.Name(), c) }) {
			found = append(found, e.Name())
		}
	}
	return found
}

// privateNameRE: a page's or file's path in a user's or a group's folder
// as a commit message names it ("Move spaces/~/alice/2026-…_idea into the
// wiki as ideas/x"), at the start of a path, not inside one
// ("notspaces/x", "notes/spaces/x"): group 2, after group 1. Its letters
// are any script's ("Gehälter"), "~" among them. A task's files likewise
// ("Upload _tasks/files/<id>/_assets/scan.png": the task's id and the
// file's name), and a path in private/ or groups/, which with users is no
// one's (what the history holds there from before spaces/). In any case:
// PlaceOf judges a path in lower case, so "Spaces/~Alice/x" (a folder made
// by hand) is alice's too, and is named to no one else either.
var privateNameRE = regexp.MustCompile(`(?i)(^|[^` + nameClass + `./~-])((?:` + keptDirs + `|` + TaskFilesDir + `)/[` + nameClass + `./~-]*[` + nameClass + `/])`)

// nameClass: the letters, digits and marks of a path's name in a commit
// message (inside a regex's brackets), with "_".
const nameClass = `\p{L}\p{N}\p{M}_`

// namesKeptDir: msg may name a path in a user's or a group's folder (or in
// private/ or groups/), or a task's file, in any case as PlaceOf folds it
// (EqualFold's, which RE2's (?i) shares: "ſpaces/" and "_tasKs/files/",
// with the Kelvin sign, are such paths, as strings.ToLower doesn't say).
func namesKeptDir(msg string) bool { return keptDirRE.MatchString(msg) }

// keptDirRE: a folder of keptDirs or the tasks' files, with its "/", in any
// case (namesKeptDir).
var keptDirRE = regexp.MustCompile(`(?i)(?:` + keptDirs + `|` + TaskFilesDir + `)/`)

// spaceAddress: a space's folder as an address names it (addressFolder),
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
	// uploadPathRE: the start of an upload's path in a space, from the
	// wiki's top: group 1 the space's folder, "" for the main space's
	// (parseUploadRef).
	uploadPathRE = regexp.MustCompile(`^/(?:(` + spaceAddress + `)/)?_assets/`)
	OwnUploadRE  = regexp.MustCompile(`(?:https?://[^\s()<>"'/]+)?/(?:(` + spaceAddress + `)/)?_assets/([^\s()"'<>/]+)`)
	// SpacedUploadRE: a link to an upload written with the file's name as it
	// is, spaces and all: `[Deck](/_assets/My Deck.pdf)`, which markdown
	// reads as text, not a link (EncodeUploadLinks). The editor wrote such
	// links for every attached file with a space in its name, until
	// uploadURL encoded them. Group 2 is the target, up to the file's
	// extension before the closing bracket.
	SpacedUploadRE = regexp.MustCompile(`(\]\()(/(?:` + spaceAddress + `/)?_assets/[^\n<>"]*?\.[A-Za-z0-9]{1,8})(\))`)
	// QuicknoteRE: a note's slug, at the wiki's top level or at the top of
	// a user's private folder (IsQuicknote checks the user); the first group
	// is its timestamp.
	QuicknoteRE = regexp.MustCompile(`^(?:` + usersDir + `/[a-z0-9-]+/)?(\d{4}-\d{2}-\d{2}_` +
		`\d{2}-\d{2}-\d{2})_(.+)$`)
)

// UploadFolderGlobs: where the uploads are kept, as globs of folders in the
// wiki (what git is told to store whole, NoDeltaForUploads): the shared
// ones, every user's and every group's in their folders, every task's in
// its space's folder, and every private space's in its user's folder (a
// folder of a personal space that is none keeps no uploads there, and is
// told no more than to store them whole).
func UploadFolderGlobs() []string {
	return []string{"_assets", SpacesDir + "/*/_assets", TaskFilesDir + "/*/_assets", SpacesDir + "/*/" + TaskFilesDir + "/*/_assets",
		usersDir + "/*/_assets", usersDir + "/*/" + TaskFilesDir + "/*/_assets", usersDir + "/*/*/_assets"}
}

// taskFile: rel is a task's file (_tasks/files/<id>/… of any space's
// folder), whose place is the task's and its space's (seesTaskFilesAt),
// not the folder's alone: in any case, as EqualFold folds it (taskFileAt).
func taskFile(rel string) bool {
	_, ok := taskFileAt(rel)
	return ok
}

// mainTaskFile: rel is a task's file in the main space's folder
// (_tasks/files/<id>/… at the wiki's top), in any case (taskFileOf).
func mainTaskFile(rel string) bool {
	_, ok := taskFileOf(rel)
	return ok
}

// taskFileAt: the id of the task whose file rel is: in _tasks/files/<id>/
// at the wiki's top (taskFileOf) or in a space's folder
// (spaces/<name>/_tasks/files/<id>/…, spaces/~/<user>/_tasks/files/<id>/…,
// spaces/ in any case as PlaceOf reads it); ok false for any other path,
// and for a task's folder itself.
func taskFileAt(rel string) (id string, ok bool) {
	rest, ok := taskFileOf(rel)
	if !ok {
		top, after, found := strings.Cut(rel, "/")
		if users, mine := strings.CutPrefix(after, userMark+"/"); mine {
			after = users
		}
		if _, inner, inside := strings.Cut(after, "/"); found && inside && strings.EqualFold(top, SpacesDir) {
			rest, ok = taskFileOf(inner)
		}
	}

	id, _, inFolder := strings.Cut(rest, "/")
	return id, ok && inFolder
}

// taskFileOf: what follows _tasks/files/ in rel ("<id>/_assets/scan.png"),
// its two first names compared as EqualFold compares them (as PlaceOf
// compares spaces/, and a case-insensitive volume a folder's name:
// "_TASKS/Files/", "_taſks/files/" with ſ, "_tasKs/" with the Kelvin sign);
// ok false for any other path.
func taskFileOf(rel string) (rest string, ok bool) {
	dir, files, _ := strings.Cut(TaskFilesDir, "/")
	first, after, ok1 := strings.Cut(rel, "/")
	second, rest, ok2 := strings.Cut(after, "/")
	if ok1 && ok2 && strings.EqualFold(first, dir) && strings.EqualFold(second, files) {
		return rest, true
	}
	return "", false
}

// inTasksDir: rel is in the tasks' folder (_tasks/, any case as EqualFold
// folds it): a task file or a task's file, which no visitor sees.
func inTasksDir(rel string) bool {
	dir, _, _ := strings.Cut(TaskFilesDir, "/")
	first, _, found := strings.Cut(rel, "/")
	return found && strings.EqualFold(first, dir)
}

// foldTop: p with its first name as Zonewiki spells the folder it folds to
// (spaces, private, groups), as EqualFold folds it ("ſPACES/dev" is
// spaces/dev), for what reads that name as text (hiddenAs); any other
// first name as it is.
func foldTop(p string) string {
	dir, rest, found := strings.Cut(p, "/")
	for _, d := range append([]string{SpacesDir}, closedDirs...) {
		if strings.EqualFold(dir, d) {
			dir = d
		}
	}
	if !found {
		return dir
	}
	return dir + "/" + rest
}

// hiddenAs: what a commit message says for a path user may not see.
func hiddenAs(name string) string {
	switch low := strings.ToLower(foldTop(name)); {
	case taskFile(name):
		return "a task's file"
	case InSpaceFolder(low), strings.HasPrefix(low, closedGroups+"/"):
		return "a group's page"
	}
	return "a private page"
}

// strayMarksShown: how many of StrayMarks a line names, the rest counted.
const strayMarksShown = 20

// StrayMarks: the pages' files, and the folders that hold pages, whose
// name holds a "~" where no page's name may (UserMarkPlaced), by their
// paths as on disk, sorted, a folder's with "/": with users or without,
// what Zonewiki lists, opens, searches and re-points links on none of, for
// a warning at start (StrayMarksLine) and the dry run. IterPages' walk,
// what it skips handed back.
func (wk *Wiki) StrayMarks() []string {
	var found []string
	wk.walkPages("", func(PageFile) bool { return true }, func(rel string) { found = append(found, rel) })
	slices.Sort(found)
	return found
}

// StrayMarksLine: what a start and the dry run say of StrayMarks (paths,
// each as given, the first strayMarksShown of them), and what to do; ""
// for none. An earlier Zonewiki, whose rename re-points the links, is
// named only while it opens the wiki: its format on disk before 2.
func (wk *Wiki) StrayMarksLine(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	shown := paths
	if n := len(paths); n > strayMarksShown {
		shown = append(slices.Clone(paths[:strayMarksShown]), fmt.Sprintf("and %d more", n-strayMarksShown))
	}
	todo := `Rename each without the "~"; the links to it then need re-pointing by hand`
	if format, err := wk.readWikiFormat(); err == nil && format < spacesFormat {
		todo += ", unless it is renamed in an earlier Zonewiki first, which re-points them"
	}
	return fmt.Sprintf(`%s: a "~" in the name, where only a user's folder in %s/ may start with one (%s/), so Zonewiki doesn't `+
		"list, open or search these pages, nor re-point the links on them when a page moves. %s.",
		strings.Join(shown, ", "), SpacesDir, UserFolder("<name>"), todo)
}

// folderNames: how many names the folder of the place a file (slash-
// separated, relative to the wiki, in any case as a commit message may
// write it) is kept in has: three in the users' folder (spaces/~/alice),
// two anywhere else (spaces/dev, private/alice).
func folderNames(file string) int {
	if dir, rest, _ := strings.Cut(file, "/"); strings.EqualFold(dir, SpacesDir) && strings.HasPrefix(rest, userMark+"/") {
		return 3
	}
	return 2
}
