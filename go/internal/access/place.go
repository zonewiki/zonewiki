// Which place a path is, with the wiki's users and spaces (docs/spec/users.md):
// a folder in spaces/ is one user's (spaces/~/<user>/, which
// only that user sees) or a made space's (spaces/<name>/, which whoever its
// file's member list takes in sees: a group's folder is the space of its
// name), and anything outside spaces/ is everyone's; what else lies under
// spaces/ (a page in spaces/ itself, a folder of no user, of no space's
// name) is no one's; private/ and groups/ at the top, where Zonewiki 0.7
// kept a user's and a group's pages, are main-space folders as any other.
// A wiki not named yet has no users: what is in spaces/ is no one's there,
// as a folder of no user is. What a place is, its kinds and where it keeps
// what is its, which doesn't depend on the wiki, are package place's (Place,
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

package access

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// SpacesFolderKey: the watch key is spaces/ itself or spaces/~/ (HoldsFolders):
// no one's place, whose watch lists only what its user sees below it.
func SpacesFolderKey(key string) bool {
	folder, ok := strings.CutSuffix(key, "/")
	return ok && HoldsFolders(folder)
}

// mainPagesScope: the store's scope of the main space's pages
// (WalkMainPages): the whole wiki but spaces/, which it doesn't go into
// (one spelled in another case is left out by its pages, HoldsFolders).
func mainPagesScope() storage.Scope { return storage.Whole().But(place.SpacesDir) }

// HoldsFolders: rel (slash-separated, cleaned) is spaces/ itself or the
// users' folder in it, spaces/~, spaces in any case: a folder that holds
// places' folders and is no place itself, where what is put straight in it
// is no one's, so no folder a page may be put in, but walked, watched and
// listed for the places below it.
func HoldsFolders(rel string) bool {
	dir, rest, found := strings.Cut(rel, "/")
	return strings.EqualFold(dir, place.SpacesDir) && (!found || rest == place.UserMark)
}

// SpaceTopByName: folder is a space's own folder or one above it by its
// names alone: the wiki's top, spaces, spaces/<name>, spaces/~ and
// spaces/~/<name>, spelt as PlaceOf reads them (the top folder as EqualFold
// folds it: spaceſ too). Not by PlaceOf, which takes spaces/~/<name> for
// no one's where no user has that name: so what a door answers of it
// (Move folder…'s refusal, SpaceTop) is alike whether the space or user is
// there or not.
func SpaceTopByName(folder string) bool {
	parts := strings.Split(folder, "/")
	if place.MainHolds(folder) {
		return folder == place.MainFolder()
	}
	if !strings.EqualFold(parts[0], place.SpacesDir) {
		return false
	}
	return len(parts) <= 2 || len(parts) == 3 && parts[1] == place.UserMark
}

// privateTop: folder is a private space's own folder,
// spaces/~/<user>/<name> as PlaceOf finds the space (PlaceAt), in any
// case it folds.
func (ac *Access) privateTop(folder string) bool {
	p := ac.PlaceOf(folder + "/x")
	return p.Space != "" && strings.EqualFold(p.LinkedFolder(), folder)
}

// taskFilesOwner: whose folder the files of the task id are kept in: the
// task's owner; for an id no task has, its dialog's uploader's own space
// (ClaimUnsaved), where the files a new task's dialog sends wait for the
// task and are committed as theirs alone; else the main space's (a task
// deleted for good there). ok false while a task file can't be read
// (FindStrict's error): the task may be in it, so whose they are can't be
// told, and they are no one's.
func (ac *Access) taskFilesOwner(id string) (owner Owner, ok bool) {
	t, err := ac.TaskFiles.FindStrict(id)
	switch {
	case err != nil:
		return Owner{}, false
	case t != nil && t.ID == id:
		return t.Owner, true
	}
	if by := ac.UnsavedBy(id); by != "" {
		return taskmodel.UserOwner(by), true
	}
	return taskmodel.SharedOwner(), true
}

// KeptFolder: where the uploads of p are on disk, relative to the wiki:
// a page's place's as uploads says; a task's (PlaceOfTask) in the
// folder of the task's space (taskFilesOwner), whose address uploads
// keeps. ok false for no one's, which keeps none, for a task whose id is
// no folder's name (place.TaskFolderRE: "../lists" would name a list's
// folder, whose task files the file rule takes), and while whose a task's
// files are can't be told (taskFilesOwner).
func (ac *Access) KeptFolder(p place.Place) (string, bool) {
	if p.Kind == place.OfTask {
		if !place.TaskFolderRE.MatchString(p.Name) {
			return "", false
		}
		owner, ok := ac.taskFilesOwner(p.Name)
		folder, named := place.TaskFilesFolder(owner, p.Name)
		return folder + "/_assets", ok && named
	}
	return p.Uploads()
}

// TaskFolderAnywhere: some space's folder holds files of the task id's
// (anything at all under _tasks/files/<id> at the top or in spaces/*/, not
// only the uploads in its _assets the store serves: a file beside
// _assets, in a folder in it, a dot file), as the file system spells it:
// an id whose files are there, a deleted task's among them; and where the
// folders can't be listed (TaskFilesFolders' error), where what is under
// one can't all be seen or is a link (the store's Entries: any entry, a
// link among them, or an error, a Skipped too) and where <id> itself is
// reached through a link (Entries leaves out its scope's own folder; the
// store's List of its _assets fails there): anything but "nothing there".
func (ac *Access) TaskFolderAnywhere(id string) bool {
	folders, err := ac.TaskFilesFolders()
	if err != nil {
		return true
	}
	files := ac.wikiPages().Files()
	for _, folder := range folders {
		held := false
		err := files.Entries(context.Background(), storage.Under(folder+"/"+id), func(storage.Entry) bool {
			held = true
			return false
		})
		if err != nil || held {
			return true
		}
		if _, err := files.List(context.Background(), folder+"/"+id+"/_assets"); err != nil {
			return true
		}
	}
	return false
}

// TaskFilesFolders: every space's folder of tasks' files there may be
// (_tasks/files at the top, spaces/<name>/_tasks/files,
// spaces/~/<user>/_tasks/files), relative to the wiki, as the file system
// spells them: of each folder the store holds something in
// (foldersOnDisk); with an error where those can't be listed (those found
// so far then).
func (ac *Access) TaskFilesFolders() ([]string, error) {
	out := []string{place.TaskFilesDir}
	folders, err := ac.foldersOnDisk()
	for _, folder := range folders {
		out = append(out, folder+"/"+place.TaskFilesDir)
	}
	return out, err
}

// foldersOnDisk: the folders in spaces/ and in spaces/~/ as the file
// system spells them, relative to the wiki (spaces/dev, spaces/~/alice),
// whoever's they are or not, that hold a file (the store's Folders: a
// folder holding nothing holds no task's files): not spaces/~ itself. An
// error where spaces/ or spaces/~/ is there and can't be listed: never
// "none".
func (ac *Access) foldersOnDisk() ([]string, error) {
	var out []string
	for _, dir := range []string{place.SpacesDir, place.UsersDir} {
		folders, err := ac.wikiPages().Folders(context.Background(), dir)
		if err != nil {
			return out, fmt.Errorf("%s/ can't be listed: %w", dir, err)
		}
		for _, f := range folders {
			if f != place.UsersDir {
				out = append(out, f)
			}
		}
	}
	slices.Sort(out)
	return out, nil
}

// OwnersOnDisk: the owners whose folder is on disk (place.FolderOwner of
// foldersOnDisk's, and of the folders in each user's, a private space's),
// whoever's the settings say they are or not: where a registry may lie
// that no owner listed has (the step to format 3 takes those too). An
// error where one of those folders can't be listed: never "none".
func (ac *Access) OwnersOnDisk() ([]Owner, error) {
	folders, err := ac.foldersOnDisk()
	if err != nil {
		return nil, err
	}
	var out []Owner
	for _, folder := range folders {
		owner, ok := place.FolderOwner(folder)
		if !ok {
			continue
		}
		out = append(out, owner)
		if _, user := owner.User(); !user {
			continue
		}
		inner, err := ac.wikiPages().Folders(context.Background(), folder)
		if err != nil {
			return nil, fmt.Errorf("%s/ can't be listed: %w", folder, err)
		}
		for _, f := range inner {
			if o, ok := place.FolderOwner(f); ok {
				out = append(out, o)
			}
		}
	}
	return out, nil
}

// PlaceOf: the place of the page slug, or of the file rel (slash-separated,
// relative to the wiki): spaces/~/<user>/… is that user's, spaces/<name>/…
// the made space's of that name (SpaceName), anything else in spaces/ no
// one's (spaces/~ and what lies straight in it, a folder of no user, a
// name starting with "~" as spaces/~alice/), and so is spaces itself,
// the rest everyone's (private/ and groups/ too). A space's folder is its space's whether
// or not its list takes anyone in, or there is a file of it: so what is
// shared never depends on who is in which space, and emptying a list
// publishes nothing. The users' folders are in spaces/~/, a name no
// space's starts with, so spaces/alice/ is the space alice's, never the
// user's. It is judged as SafePath
// opens it, cleaned ("spaces/~/bob/../alice/x" is alice's), and in any
// case: where file names don't tell case apart, "Spaces/~/Alice" is
// spaces/~/alice, and so is "SPACES" or "ſpaces" (ſ is an s to a
// case-insensitive volume, which folds case as EqualFold does). The names
// below are folded so too (place.FoldName), as the store's Taken compares
// a name taken: "spaces/Kiln" is kiln's, "spaces/lİft" no one's, never
// lift's, as strings.ToLower would have it.
func (ac *Access) PlaceOf(rel string) place.Place { return ac.placeOf(rel, true) }

// placeApart: the place of the page slug as PlaceOf says it but for the
// wiki's guide's pulls (WikiGuidePulls): where the page is kept by its
// path, a page of the main space's folder the main space's whether or not
// a line "@page.md" of the guide pulls it in (GuidePullsRefused).
func (ac *Access) placeApart(slug string) place.Place { return ac.placeOf(slug, false) }

// placeOf: PlaceOf, the wiki's guide's pulls counted or not (pulls).
func (ac *Access) placeOf(rel string, pulls bool) place.Place {
	s := ac.Settings()
	if s == nil { // no settings yet: no one's, so nothing reads as the main space's before they load
		return place.Place{Kind: place.OfNoOne}
	}
	dir, rest, found := strings.Cut(path.Clean(rel), "/")
	if !found {
		dir = strings.TrimSuffix(dir, ".md") // the page of that name, as git names its file
	}
	switch {
	case place.MainHolds(dir) && ac.wikiGuide(path.Clean(rel), dir, found, pulls):
		return place.Place{Kind: place.OfGuide}
	case place.MainHolds(dir):
		return place.Everyone()
	case !strings.EqualFold(dir, place.SpacesDir) || !found:
		return place.Place{Kind: place.OfNoOne} // in no space's folder, or spaces itself
	}
	name, after, inside := strings.Cut(place.FoldName(rest), "/")
	user, below, in := strings.Cut(after, "/")
	switch {
	case !inside:
		return place.Place{Kind: place.OfNoOne}
	case name == place.UserMark && in && user != "" && s.Users[user] != nil:
		return place.Place{Kind: place.OfUser, Name: user, Space: s.Spaces().PrivateIn(user, below)}
	case !strings.HasPrefix(name, place.UserMark):
		return SpacePlace(name)
	}
	return place.Place{Kind: place.OfNoOne}
}

// wikiGuide: the path clean (cleaned; dir its first name, without .md
// where it is all of it, found: there is more) outside spaces/ is the
// wiki's guide: the page wiki-guide or a guide's file (AGENTS.md,
// CLAUDE.md) at the top, in any case, as guidePage takes them, or a page
// they pull in (WikiGuidePulls) as it is spelled, where pulls.
func (ac *Access) wikiGuide(clean, dir string, found, pulls bool) bool {
	if !found && (strings.EqualFold(dir, GuideSlug) || GuideFiles[strings.ToLower(dir)+".md"]) {
		return true
	}
	return pulls && ac.Cfg != nil && ac.WikiGuidePulls()[strings.TrimSuffix(clean, ".md")]
}

// inMainFolder: rel (slash-separated, cleaned, relative to the wiki) lies
// in the main space's folder, by its names alone: not in spaces/ (any
// case, as PlaceOf reads it), not in or
// below a folder of Zonewiki's own (_…, .…). Where the wiki's guide may
// pull a page in from (WikiGuidePulls), which can't ask PlaceOf.
func inMainFolder(rel string) bool {
	if !place.MainHolds(rel) {
		return false
	}
	parts := strings.Split(rel, "/")
	for _, part := range parts[:len(parts)-1] {
		if strings.HasPrefix(part, "_") || strings.HasPrefix(part, ".") || part == ".." {
			return false
		}
	}
	return rel != "" && !strings.HasPrefix(rel, "/")
}

// SpacePlace: the place of the made space name, whose folder is
// spaces/<name>/: who is in it is what its file says, and with no file no
// one; no one's for a name no space can have (SpaceName).
func SpacePlace(name string) place.Place {
	if place.SpaceName(name) {
		return place.Place{Kind: place.OfSpace, Name: name}
	}
	return place.Place{Kind: place.OfNoOne}
}

// KeptNowhere: what nothing can be kept at rel (slash-separated,
// relative to the wiki), by its name alone, whoever asks and whoever the
// users are: the name spaces itself (a page or a file of that name at the
// top, never in it), in any case as PlaceOf reads it. Not a path in
// spaces/ that is no one's (spaces/~/ghost/x, spaces/x_y/z): whether that is
// a user's depends on who the users are, which a refusal doesn't tell.
func (ac *Access) KeptNowhere(rel string) bool {
	if ac.Settings() == nil {
		return false
	}
	dir, _, found := strings.Cut(path.Clean(rel), "/")
	return !found && !place.MainHolds(strings.TrimSuffix(dir, ".md"))
}

// HistoryPlaceOf: the place whose people read what the history holds at
// rel (a file as git names it, or a slug): PlaceOf's, but what the history
// holds in spaces/ is read in any ASCII case alone, as git's icase pathspec
// finds a folder for the name checks (FolderHasHistory), a user's (~) and a
// group's folder alike: a letter only Unicode folds to one of theirs (the
// Kelvin sign, ſ) makes the path no one's, so no name check misses what is
// read here, where PlaceOf, for what is on disk, folds every case; spaces/
// itself no one's. A path anywhere else, in private/ and groups/ too, is
// read as any main-space path: PlaceOf's. Cleaned. For the doors that read
// the past alone (CanSeeInHistory).
func (ac *Access) HistoryPlaceOf(rel string) place.Place {
	s := ac.Settings()
	dir, rest, _ := strings.Cut(path.Clean(rel), "/")
	name, after, inside := strings.Cut(place.ASCIILower(rest), "/")
	user, _, in := strings.Cut(after, "/")
	switch {
	case s == nil: // no settings yet: no one's, as PlaceOf says then
		return place.Place{Kind: place.OfNoOne}
	case place.ASCIILower(dir) == place.SpacesDir && !inside:
		return place.Place{Kind: place.OfNoOne}
	case place.ASCIILower(dir) == place.SpacesDir && name == place.UserMark && in && place.UserNameRE.MatchString(user) && s.Users[user] != nil:
		return place.Place{Kind: place.OfUser, Name: user}
	case place.ASCIILower(dir) == place.SpacesDir && place.GroupNameRE.MatchString(name):
		return SpacePlace(name)
	case place.ASCIILower(dir) == place.SpacesDir, strings.EqualFold(dir, place.SpacesDir):
		return place.Place{Kind: place.OfNoOne} // a spelling the name check (:(icase), A–Z alone) can't find
	case place.MainHolds(dir):
		return ac.PlaceOf(rel)
	}
	return place.Place{Kind: place.OfNoOne}
}

// OnePast: files at a and at b (as git names them) are in one place as
// the history reads it (HistoryPlaceOf), the wiki's guide counted as the
// main space's (whose people find it, and each version is still asked of
// its own path): a rename between them is one a page's history follows,
// one between two places a move to another space, where its history
// starts (GitLog).
func (ac *Access) OnePast(a, b string) bool {
	return ac.HistoryPlaceOf(a).SpaceOfPast() == ac.HistoryPlaceOf(b).SpaceOfPast()
}

// PlaceAt: the place whose folder (Place.LinkedFolder) is folder, exactly as it
// is spelled: a user's ("spaces/~/alice", of a user there is) or a group's
// ("spaces/dev", a name a group can have), as a route or a link names it.
// ok false for any other folder (one that only folds to a place's,
// "spaces/~/Alice"; of no user; everyone's; no one's), and the place then
// no one's: what it gives is PlaceOf's answer, never a place PlaceOf
// wouldn't give.
func (ac *Access) PlaceAt(folder string) (place.Place, bool) {
	if p := ac.PlaceOf(folder + "/x"); p.LinkedFolder() != "" && p.LinkedFolder() == folder {
		return p, true
	}
	return place.Place{}, false
}

// UploadAt: the place and file an address of an upload names, in any form
// it is served under (place.ParseUploadPath of a decoded URL path): the
// main space's ("/uploads/main/x", "/_assets/x"), a task's, or a user's,
// a private space's or a made space's by PlaceAt of its addressed folder,
// exactly as spelled. ok false for any other path, and for a space that is
// no place's ("~Alice", a private space she doesn't have, "_x"): the
// place then no one's, never the main space's. Who may read it is the
// caller's question (Sees, Theirs); whether the file's name is one an
// upload can have, UploadPath's.
func (ac *Access) UploadAt(urlPath string) (p place.Place, file string, ok bool) {
	at, ok := place.ParseUploadPath(urlPath)
	switch {
	case !ok:
		return place.Place{}, "", false
	case at.Main:
		return place.Everyone(), at.File, true
	case at.Task != "":
		return place.PlaceOfTask(at.Task), at.File, true
	}
	// PlaceAt answers ok for a user's or a made space's place alone (the
	// kinds with a LinkedFolder), else no one's.
	if p, ok = ac.PlaceAt(place.AddressedFolder(at.Space)); !ok {
		return place.Place{}, "", false
	}
	return p, at.File, true
}

// GroupPlace: the place of the group named group, as a route, a form or a
// tool names it: its folder's (PlaceAt of SpaceFolder), when that is a
// group's place. ok false for any other name, and the place no one's: a
// name no group can have, and above all a personal space's ("~alice",
// whose SpaceFolder spaces/~alice is no one's), which is never a group's.
func (ac *Access) GroupPlace(group string) (place.Place, bool) {
	if p, ok := ac.PlaceAt(place.SpaceFolder(group)); ok && p.Kind == place.OfSpace {
		return p, true
	}
	return place.Place{}, false
}

// ListsOwnerAt: whose lists a plain list name means on the page at path:
// its place's (ListsOwner), but in a folder of a user's that may be a
// private space the space book can't read (PrivateUnread) that space's,
// whose lists no one reads while it can't (SeesTasksAt): no list, never
// its user's own.
func (ac *Access) ListsOwnerAt(path string) Owner {
	p := ac.PlaceOf(path)
	if p.Kind != place.OfUser || p.Space != "" {
		return p.ListsOwner()
	}
	below, _ := strings.CutPrefix(place.FoldName(foldTop(path)), place.UserFolder(p.Name)+"/")
	if space, unread := ac.Settings().Spaces().PrivateUnread(p.Name, below); unread {
		return taskmodel.PrivateSpaceOwner(p.Name, space)
	}
	return p.ListsOwner()
}

// AddressedPlace: the place whose folder an address names as folder
// (AddressFolder the other way: "spaces/~alice", "spaces/~alice/journal",
// "spaces/dev", "" for the main space's); ok false, the place no one's,
// for a folder that is no place's.
func (ac *Access) AddressedPlace(folder string) (place.Place, bool) {
	if folder == "" {
		return place.Everyone(), true
	}
	name, ok := strings.CutPrefix(folder, place.SpacesDir+"/")
	if !ok {
		return place.Place{}, false
	}
	return ac.PlaceAt(place.AddressedFolder(name))
}

// OwnerPlace: the place of the tasks and lists of owner, as the task store
// files them (Store.Dir): the shared owner's everyone's, a user's
// (Owner.User) their private place, a private space's (Owner.Space, asked
// first) that space's, by the names alone (SeesTasksAt denies one without
// its file; one OwnerFolder can't file no one's), a group's (Owner.Group)
// the group's: where a task is kept is who sees it, as for a page
// (PlaceOf). The zero Owner's is no one's (OwnerFolder files it so). A
// user's is labelled by the name alone, a user's or not: the visitor's
// tasks (store.Visitor, no user in the settings) are their place's; so
// one of a name no user has is seen only by an asker of that very name
// (Sees), as a removed user's folder isn't (PlaceOf).
func (ac *Access) OwnerPlace(owner Owner) place.Place {
	if owner.Shared() {
		return place.Everyone()
	}
	if g, ok := owner.Group(); ok {
		return SpacePlace(g)
	}
	if place.OwnerFolder(owner) == place.NoOwnersFolder {
		return place.Place{}
	}
	u, _ := owner.User()
	space, _ := owner.Space()
	return place.Place{Kind: place.OfUser, Name: u, Space: space}
}

// StrayPrivate: what lies in spaces/~/ outside every user's folder (seen
// by no one), and in spaces/ under a name starting with "~" but the users'
// folder, for a warning at start: the folder of a user who was removed, a
// file so named, a folder spelled as no user's is (spaces/~alice/), or
// spaces/~ itself as a file. What else lies in spaces/ that no one sees is
// StraySpaces'. A wiki not named yet has no users: every folder in
// spaces/~/ is listed. A folder that can't be listed (but isn't there) is
// the error, with what was read.
func (ac *Access) StrayPrivate() ([]string, error) {
	var stray []string
	entries, err := ac.strayEntries(place.SpacesDir)
	if err != nil {
		return stray, err
	}
	for _, e := range entries {
		if strings.HasPrefix(e.name, place.UserMark) && (e.name != place.UserMark || !e.folder) {
			stray = append(stray, place.SpaceFolder(e.name))
		}
	}
	entries, err = ac.strayEntries(place.UsersDir)
	for _, e := range entries {
		if !e.folder || ac.Settings().Users[place.FoldName(e.name)] == nil {
			stray = append(stray, place.UserFolder(e.name))
		}
	}
	return stray, err
}

// strayEntry: a name lying directly in a folder (strayEntries), and
// whether it is a folder.
type strayEntry struct {
	name   string
	folder bool
}

// strayEntries: what lies directly in the folder dir (slash-separated,
// relative to the wiki: spaces, spaces/~), by name, A–Z, for StraySpaces
// and StrayPrivate. Where the wiki is kept as files, os.ReadDir's (an
// empty folder among them); in another store (store.OpenerInUse()), the
// folders it holds something in (Folders: none the rules refuse, which
// it never lands, as spaces/~alice) and the files lying directly there
// (Files' Entries, whatever the rules say: a page as its file,
// spaces/loose.md). A folder that isn't there is none; any other error,
// a store that can't be opened among them, is the error (on disk with
// what was read): never "none stray".
func (ac *Access) strayEntries(dir string) ([]strayEntry, error) {
	var out []strayEntry
	if store.OpenerInUse() == nil {
		entries, err := readDirThere(filepath.Join(ac.Cfg.Data, filepath.FromSlash(dir)))
		for _, e := range entries {
			out = append(out, strayEntry{e.Name(), e.IsDir()})
		}
		return out, err
	}
	ctx := context.Background()
	folders, err := ac.wikiPages().Folders(ctx, dir)
	if err != nil {
		return nil, err
	}
	for _, f := range folders {
		out = append(out, strayEntry{path.Base(f), true})
	}
	err = ac.wikiPages().Files().Entries(ctx, storage.In(dir), func(e storage.Entry) bool {
		out = append(out, strayEntry{path.Base(e.Rel), false})
		return true
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b strayEntry) int { return strings.Compare(a.name, b.name) })
	return out, nil
}

// readDirThere: os.ReadDir of dir, a folder that isn't there none; any
// other error the error, with what was read.
func readDirThere(dir string) ([]os.DirEntry, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return entries, err
}

// madeSpaces: the names of the folders in spaces/ that are made spaces'
// (SpaceName: not the users' folder, ~), A–Z, whatever the spaces' files
// say: a folder with no file is a space, no one's. Where the wiki is kept
// as files, those on disk (an empty one among them); in another store
// (store.OpenerInUse()), those it holds something in (Folders), as no folder
// is kept there but by what is in it. No spaces/ is none; one that can't
// be listed, or a store that can't be opened, is the error, never none.
func (ac *Access) madeSpaces() ([]string, error) {
	if store.OpenerInUse() == nil {
		return ac.madeSpacesOnDisk()
	}
	folders, err := ac.wikiPages().Folders(context.Background(), place.SpacesDir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, f := range folders {
		if name := path.Base(f); place.SpaceName(name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names, nil
}

// madeSpacesOnDisk: madeSpaces where the wiki is kept as files: the
// folders in spaces/ on disk.
func (ac *Access) madeSpacesOnDisk() ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(ac.Cfg.Data, place.SpacesDir))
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

// privateNameRE: a page's or file's path in a user's or a group's folder
// as a commit message names it ("Move spaces/~/alice/2026-…_idea into the
// wiki as ideas/x"), at the start of a path, not inside one
// ("notspaces/x", "notes/spaces/x"): group 2, after group 1. Its letters
// are any script's ("Gehälter"), "~" among them. A task's files likewise
// ("Upload _tasks/files/<id>/_assets/scan.png": the task's id and the
// file's name). In any case:
// PlaceOf judges a path in lower case, so "Spaces/~Alice/x" (a folder made
// by hand) is alice's too, and is named to no one else either.
var privateNameRE = regexp.MustCompile(`(?i)(^|[^` + nameClass + `./~-])((?:` + place.SpacesDir + `|` + place.TaskFilesDir + `)/[` + nameClass + `./~-]*[` + nameClass + `/])`)

// nameClass: the letters, digits and marks of a path's name in a commit
// message (inside a regex's brackets), with "_".
const nameClass = `\p{L}\p{N}\p{M}_`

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

// foldTop: p with its first name spelled spaces if it folds to that, as
// EqualFold folds it ("ſPACES/dev" is spaces/dev), for what reads that name
// as text (hiddenAs); any other first name as it is.
func foldTop(p string) string {
	if dir, rest, found := strings.Cut(p, "/"); found && strings.EqualFold(dir, place.SpacesDir) {
		return place.SpacesDir + "/" + rest
	}
	return p
}

// hiddenAs: what a commit message says for a path user may not see.
func hiddenAs(name string) string {
	switch low := strings.ToLower(foldTop(name)); {
	case taskFile(name):
		return "a task's file"
	case place.InSpaceFolder(low):
		return "a group's page"
	}
	return "a private page"
}

// strayMarksShown: how many of StrayMarks a line names, the rest counted.
const strayMarksShown = 20

// StrayMarks: the pages' files, and the folders that hold pages, whose
// name holds a "~" where no page's name may (UserMarkPlaced), by their
// paths as on disk, sorted, a folder's with "/": named or not,
// what Zonewiki lists, opens, searches and re-points links on none of, for
// a warning at start (StrayMarksLine). IterPages' walk,
// what it skips handed back (StartWalk's).
func (ac *Access) StrayMarks() []string {
	marks, _ := ac.StartWalk()
	return marks
}

// StrayMarksLine: what a start says of StrayMarks (paths,
// each as given, the first strayMarksShown of them), and what to do; ""
// for none. An earlier Zonewiki, whose rename re-points the links, is
// named only while it opens the wiki: its format on disk before 2.
func (ac *Access) StrayMarksLine(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	shown := paths
	if n := len(paths); n > strayMarksShown {
		shown = append(slices.Clone(paths[:strayMarksShown]), fmt.Sprintf("and %d more", n-strayMarksShown))
	}
	todo := `Rename each without the "~"; the links to it then need re-pointing by hand`
	if format, err := ac.ReadWikiFormat(); err == nil && format < store.SpacesFormat {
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
