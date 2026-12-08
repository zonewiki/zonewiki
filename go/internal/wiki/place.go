// Which place a path is, with the wiki's users and spaces (docs/spec/users.md):
// with users, a folder in spaces/ is one user's (spaces/~/<user>/, which
// only that user sees) or a made space's (spaces/<name>/, which whoever its
// file's member list takes in sees: a group's folder is the space of its
// name), and anything outside spaces/ is everyone's; what else lies under
// spaces/ (a page in spaces/ itself, a folder of no user, of no space's
// name) is no one's, and so is all of private/ and groups/ at the wiki's
// top, where a user's and a group's pages were kept before spaces/. Without
// users everything is everyone's, and spaces/, private/ and groups/ are
// ordinary folders. What a place is, its kinds and where it keeps what is
// its, which doesn't depend on the wiki, are package place's (Place,
// Place.Folder, UserFolder, SpaceFolder …; Place and PlaceKind under the
// wiki's names in placealias.go); here a place is found for a path, an
// owner or a folder (PlaceOf, PlaceAt, OwnerPlace, HistoryPlaceOf), with
// what the wiki's settings and its folders on disk say. Nothing in this
// file takes an asker (TestAPlaceIsWhatItIsWhoeverAsks): who is in a place
// is membership.go's, who may see and change what is kept there access.go's.
//
// Where a place is kept is said here and in package place and nowhere
// else: in the server's Go code no place's folder is put together outside
// them, and a path into one starts from the folder they give (the
// templates' texts and the browser's code spell the names themselves).
// Elsewhere code asks for a place's folder (Place.Folder, UserFolder,
// SpaceFolder, OwnerFolder for the task store; PrivateFolder in
// membership.go for an asker's own), whether a path is in a user's or a
// group's folder (InUserFolder, InSpaceFolder), and for the name of the
// folder of them all where it lists it or names it in a message
// (SpacesFolder); the patterns that spell such a path in a text are there
// and here. The routes are spelled where they are registered (/private,
// /groups/{group}, the uploads'), not built from these.
//
// This file, package place, membership.go and placewords.go are where a
// place's kind and name are read, and a place is made with its fields only
// in the first three: access.go and the rest of the server's Go code ask
// the place what they want to know, get a place from PlaceOf, PlaceAt,
// OwnerPlace, PlaceOfTask or Everyone() (HistoryPlaceOf for what the
// history holds), and say a place in words or marks with a function of
// placewords.go (access_guard_test.go).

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
	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
)

// keptDirs: the folders at the wiki's top whose paths a text may name as a
// place's that isn't everyone's (spaces/, and the closed private/ and
// groups/), as a pattern: what hides such a path in a commit message is
// made from it (privateNameRE).
var keptDirs = place.SpacesDir + "|" + strings.Join(place.ClosedDirs, "|")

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
	return strings.EqualFold(dir, place.SpacesDir) && (!found || rest == place.UserMark)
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
	if !strings.EqualFold(parts[0], place.SpacesDir) {
		return folder == ""
	}
	return len(parts) <= 2 || len(parts) == 3 && parts[1] == place.UserMark
}

// privateTop: folder is a private space's own folder,
// spaces/~/<user>/<name> as PlaceOf finds the space (PlaceAt), in any
// case it folds.
func (wk *Wiki) privateTop(folder string) bool {
	p := wk.PlaceOf(folder + "/x")
	return p.Space != "" && strings.EqualFold(p.Folder(), folder)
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
	if p.Kind == place.OfTask {
		return place.TaskFilesFolder(wk.taskFilesOwner(p.Name), p.Name) + "/_assets", true
	}
	return p.Uploads()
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
	out := []string{place.TaskFilesDir}
	for _, folder := range wk.foldersOnDisk() {
		if Exists(filepath.Join(wk.Cfg.Data, filepath.FromSlash(folder), filepath.FromSlash(place.TaskFilesDir))) {
			out = append(out, folder+"/"+place.TaskFilesDir)
		}
	}
	return out
}

// foldersOnDisk: the folders in spaces/ and in spaces/~/ as the file
// system spells them, relative to the wiki (spaces/dev, spaces/~/alice),
// whoever's they are or not: not spaces/~ itself, nor a file.
func (wk *Wiki) foldersOnDisk() []string {
	var out []string
	for _, dir := range []string{place.SpacesDir, place.UsersDir} {
		entries, _ := os.ReadDir(filepath.Join(wk.Cfg.Data, filepath.FromSlash(dir)))
		for _, e := range entries {
			if e.IsDir() && dir+"/"+e.Name() != place.UsersDir {
				out = append(out, dir+"/"+e.Name())
			}
		}
	}
	return out
}

// taskFolderRE: a task's id as a folder's name: a uuid as Zonewiki makes them, or
// what an import brought, as long as it is one plain word.
var taskFolderRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// PlaceOf: the place of the page slug, or of the file rel (slash-separated,
// relative to the wiki): spaces/~/<user>/… is that user's, spaces/<name>/…
// the made space's of that name (SpaceName), anything else in spaces/ no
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
		return place.Everyone()
	}
	dir, rest, found := strings.Cut(path.Clean(rel), "/")
	if !found {
		dir = strings.TrimSuffix(dir, ".md") // the page of that name, as git names its file
	}
	switch {
	case slices.ContainsFunc(place.ClosedDirs, func(c string) bool { return strings.EqualFold(dir, c) }):
		return Place{Kind: place.OfNoOne}
	case !strings.EqualFold(dir, place.SpacesDir) && wk.wikiGuide(path.Clean(rel), dir, found, pulls):
		return Place{Kind: place.OfGuide}
	case !strings.EqualFold(dir, place.SpacesDir):
		return place.Everyone()
	case !found:
		return Place{Kind: place.OfNoOne}
	}
	name, after, inside := strings.Cut(strings.ToLower(rest), "/")
	user, below, in := strings.Cut(after, "/")
	switch {
	case !inside:
		return Place{Kind: place.OfNoOne}
	case name == place.UserMark && in && user != "" && s.Users[user] != nil:
		return Place{Kind: place.OfUser, Name: user, Space: s.spaces.privateIn(user, below)}
	case !strings.HasPrefix(name, place.UserMark):
		return spacePlace(name)
	}
	return Place{Kind: place.OfNoOne}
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
	return p.Kind == place.OfUser && p.Space != "" && !s.spaces.privateSpace(p.Name, p.Space)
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
	if len(parts) > 1 && slices.ContainsFunc(place.TopNamesKept(), func(d string) bool { return strings.EqualFold(parts[0], d) }) {
		return false
	}
	for _, part := range parts[:len(parts)-1] {
		if strings.HasPrefix(part, "_") || strings.HasPrefix(part, ".") || part == ".." {
			return false
		}
	}
	return rel != "" && !strings.HasPrefix(rel, "/")
}

// spacePlace: the place of the made space name, whose folder is
// spaces/<name>/: who is in it is what its file says, and with no file no
// one; no one's for a name no space can have (SpaceName).
func spacePlace(name string) Place {
	if place.SpaceName(name) {
		return Place{Kind: place.OfSpace, Name: name}
	}
	return Place{Kind: place.OfNoOne}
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
	for _, c := range place.ClosedDirs {
		if strings.EqualFold(dir, c) {
			return c, false, true
		}
	}
	if !found && strings.EqualFold(dir, place.SpacesDir) {
		return place.SpacesDir, true, true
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
	name, after, inside := strings.Cut(place.ASCIILower(rest), "/")
	user, _, in := strings.Cut(after, "/")
	switch {
	case s == nil || s.Users == nil:
	case place.ASCIILower(dir) == place.SpacesDir && !inside:
		return Place{Kind: place.OfNoOne}
	case place.ASCIILower(dir) == place.ClosedPrivate && inside && s.Users[name] != nil:
		return Place{Kind: place.OfUser, Name: name}
	case place.ASCIILower(dir) == place.SpacesDir && name == place.UserMark && in && place.UserNameRE.MatchString(user) && s.Users[user] != nil:
		return Place{Kind: place.OfUser, Name: user}
	case place.ASCIILower(dir) == place.ClosedGroups && inside && place.GroupNameRE.MatchString(name),
		place.ASCIILower(dir) == place.SpacesDir && place.GroupNameRE.MatchString(name):
		return spacePlace(name)
	case place.ASCIILower(dir) == place.SpacesDir, strings.EqualFold(dir, place.SpacesDir):
		return Place{Kind: place.OfNoOne} // a spelling the name check (:(icase), A–Z alone) can't find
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
	return wk.HistoryPlaceOf(a).SpaceOfPast() == wk.HistoryPlaceOf(b).SpaceOfPast()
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
	return found && slices.ContainsFunc(place.ClosedDirs, func(c string) bool { return strings.EqualFold(dir, c) })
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
	if p, ok := wk.PlaceAt(place.SpaceFolder(group)); ok && p.Kind == place.OfSpace {
		return p, true
	}
	return Place{}, false
}

// listsOwnerAt: whose lists a plain list name means on the page at path:
// its place's (listsOwner), but in a folder of a user's that may be a
// private space the space book can't read (privateUnread) that space's,
// whose lists no one reads while it can't (seesTasksAt): no list, never
// its user's own.
func (wk *Wiki) listsOwnerAt(path string) Owner {
	p := wk.PlaceOf(path)
	if p.Kind != place.OfUser || p.Space != "" {
		return p.ListsOwner()
	}
	below, _ := strings.CutPrefix(strings.ToLower(path), place.UserFolder(p.Name)+"/")
	if space, unread := wk.Settings().spaces.privateUnread(p.Name, below); unread {
		return taskmodel.PrivateSpaceOwner(p.Name, space)
	}
	return p.ListsOwner()
}

// addressedPlace: the place whose folder an address names as folder
// (addressFolder the other way: "spaces/~alice", "spaces/~alice/journal",
// "spaces/dev", "" for the main space's); ok false, the place no one's,
// for a folder that is no place's.
func (wk *Wiki) addressedPlace(folder string) (Place, bool) {
	if folder == "" {
		return place.Everyone(), true
	}
	name, ok := strings.CutPrefix(folder, place.SpacesDir+"/")
	if !ok {
		return Place{}, false
	}
	return wk.PlaceAt(place.AddressedFolder(name))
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
		return place.Everyone()
	}
	if g, ok := owner.Group(); ok {
		return spacePlace(g)
	}
	if place.OwnerFolder(owner) == place.NoOwnersFolder {
		return Place{}
	}
	u, _ := owner.User()
	space, _ := owner.Space()
	return Place{Kind: place.OfUser, Name: u, Space: space}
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
	entries, _ := os.ReadDir(filepath.Join(wk.Cfg.Data, place.SpacesDir))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), place.UserMark) && (e.Name() != place.UserMark || !e.IsDir()) {
			stray = append(stray, place.SpaceFolder(e.Name()))
		}
	}
	entries, _ = os.ReadDir(filepath.Join(wk.Cfg.Data, filepath.FromSlash(place.UsersDir)))
	for _, e := range entries {
		if !e.IsDir() || wk.Settings().Users[strings.ToLower(e.Name())] == nil {
			stray = append(stray, place.UserFolder(e.Name()))
		}
	}
	return stray
}

// folderUser: the user whose folder rel is (spaces/~/<name> exactly,
// spaces in any case, the rest as spelled), the name unchecked; ok false
// for any other path.
func folderUser(rel string) (string, bool) {
	dir, rest, _ := strings.Cut(rel, "/")
	user, mine := strings.CutPrefix(rest, place.UserMark+"/")
	return user, strings.EqualFold(dir, place.SpacesDir) && mine && user != "" && !strings.Contains(user, "/")
}

// madeSpacesOnDisk: the names of the folders in spaces/ that are made
// spaces' (SpaceName: not the users' folder, ~), A–Z, whatever the spaces'
// files say: a folder with no file is a space, no one's. No spaces/ is
// none; one that can't be listed is the error too, with what was read.
func (wk *Wiki) madeSpacesOnDisk() ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(wk.Cfg.Data, place.SpacesDir))
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && place.SpaceName(e.Name()) {
			names = append(names, e.Name())
		}
	}
	return names, err
}

// spacesFolderStat: spaces/ as it is on disk (nil when it isn't there),
// whose time changes when a folder in it comes or goes.
func (wk *Wiki) spacesFolderStat() os.FileInfo {
	st, _ := os.Stat(filepath.Join(wk.Cfg.Data, place.SpacesDir))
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
		if slices.ContainsFunc(place.ClosedDirs, func(c string) bool { return strings.EqualFold(e.Name(), c) }) {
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
var privateNameRE = regexp.MustCompile(`(?i)(^|[^` + nameClass + `./~-])((?:` + keptDirs + `|` + place.TaskFilesDir + `)/[` + nameClass + `./~-]*[` + nameClass + `/])`)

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
var keptDirRE = regexp.MustCompile(`(?i)(?:` + keptDirs + `|` + place.TaskFilesDir + `)/`)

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
		if users, mine := strings.CutPrefix(after, place.UserMark+"/"); mine {
			after = users
		}
		if _, inner, inside := strings.Cut(after, "/"); found && inside && strings.EqualFold(top, place.SpacesDir) {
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
	dir, files, _ := strings.Cut(place.TaskFilesDir, "/")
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
	dir, _, _ := strings.Cut(place.TaskFilesDir, "/")
	first, _, found := strings.Cut(rel, "/")
	return found && strings.EqualFold(first, dir)
}

// foldTop: p with its first name as Zonewiki spells the folder it folds to
// (spaces, private, groups), as EqualFold folds it ("ſPACES/dev" is
// spaces/dev), for what reads that name as text (hiddenAs); any other
// first name as it is.
func foldTop(p string) string {
	dir, rest, found := strings.Cut(p, "/")
	for _, d := range append([]string{place.SpacesDir}, place.ClosedDirs...) {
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
	case place.InSpaceFolder(low), strings.HasPrefix(low, place.ClosedGroups+"/"):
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
		strings.Join(shown, ", "), place.SpacesDir, place.UserFolder("<name>"), todo)
}

// folderNames: how many names the folder of the place a file (slash-
// separated, relative to the wiki, in any case as a commit message may
// write it) is kept in has: three in the users' folder (spaces/~/alice),
// two anywhere else (spaces/dev, private/alice).
func folderNames(file string) int {
	if dir, rest, _ := strings.Cut(file, "/"); strings.EqualFold(dir, place.SpacesDir) && strings.HasPrefix(rest, place.UserMark+"/") {
		return 3
	}
	return 2
}
