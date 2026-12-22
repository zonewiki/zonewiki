// The folders of places under the layout of the time (design-R7): which
// folder a place, an owner or a space's name has, and which folders and
// paths a rel's names say it is in. Under OneStore every answer is the one
// the free functions of place.go gave (testdata/folders.json records them);
// under SpaceStores a space's folder is its store's key (StoreOf), read as
// spelled: no case folded, no rel cleaned, an unclean one no one's.
// A layout that is neither answers as no one's: false, and the no one's
// folder (NoOwnersFolder) where a folder is answered without an ok.

package place

import (
	"path"
	"regexp"
	"strings"
	"zonewiki/internal/taskmodel"
)

// MainFolder: the main space's folder under l: "" (the wiki's top) under
// OneStore, main under SpaceStores.
func (l StoreLayout) MainFolder() string {
	switch l {
	case OneStore:
		return ""
	case SpaceStores:
		return MainSpaceName
	}
	return NoOwnersFolder
}

// PrivateFolderHolds: rel is below folder, the folder of a user's
// private space (PrivateSpaceFolder), as l reads a rel's place by its
// names: under OneStore in any case of the space's name, as PlaceOf reads
// a path (spaces/~/alice/Journal/x is in alice's journal there); under
// SpaceStores in folder's store as spelled, the rel clean (spacedRel);
// false for a layout that is neither.
func (l StoreLayout) PrivateFolderHolds(folder, rel string) bool {
	switch l {
	case OneStore:
		rest, in := strings.CutPrefix(rel, path.Dir(folder)+"/")
		first, _, below := strings.Cut(rest, "/")
		return in && below && strings.EqualFold(first, path.Base(folder))
	case SpaceStores:
		key, _, ok := spacedRel(rel)
		return ok && key == folder
	}
	return false
}

// MainHolds: rel is in the main space's folder under l, by its names
// alone: under OneStore MainHolds; under SpaceStores its first name is
// exactly main, more follows, and the rel is clean (spacedRel).
func (l StoreLayout) MainHolds(rel string) bool {
	switch l {
	case OneStore:
		first, _, _ := strings.Cut(rel, "/")
		return !strings.EqualFold(first, SpacesDir)
	case SpaceStores:
		key, _, ok := spacedRel(rel)
		return ok && key == MainSpaceName
	}
	return false
}

// spacedRel: StoreOf's answer for rel under SpaceStores, where the rel is
// also clean inside its store (cleanRel, as FromPage asks it): an unclean
// rel ("dev/../main/x", "main//x") is no one's, so that what reads a rel's
// place and the router read one string.
func spacedRel(rel string) (key, inner string, ok bool) {
	key, inner, ok = StoreOf(SpaceStores, rel)
	if !ok || !cleanRel(inner) {
		return "", "", false
	}
	return key, inner, true
}

// SpaceFolder: the folder of a made space's name under l ("spaces/dev",
// "dev"), the name unchecked (SpaceFolder).
func (l StoreLayout) SpaceFolder(name string) string {
	switch l {
	case OneStore:
		return SpacesDir + "/" + name
	case SpaceStores:
		return name
	}
	return NoOwnersFolder
}

// UserFolder: the folder of the user name's personal space under l
// ("spaces/~/alice", "~/alice/home"), the name unchecked (UserFolder).
func (l StoreLayout) UserFolder(name string) string {
	switch l {
	case OneStore:
		return UsersDir + "/" + name
	case SpaceStores:
		return UserMark + "/" + name + "/" + personalSpaceName
	}
	return NoOwnersFolder
}

// PrivateSpaceFolder: the folder of the user's private space under l
// ("spaces/~/alice/journal", "~/alice/journal"), the personal space's for
// the space ""; under OneStore the names unchecked, as today; under
// SpaceStores false where it is no store's key (spacedFolder: a name no
// user or private space may have), and for the space home, whose folder
// is the personal space's (a private space so named has none).
func (l StoreLayout) PrivateSpaceFolder(user, space string) (string, bool) {
	switch {
	case l == OneStore:
		return l.LinkedFolder(Place{Kind: OfUser, Name: user, Space: space}), true
	case l == SpaceStores && space == "":
		return spacedFolder(l.UserFolder(user))
	case l == SpaceStores && space != personalSpaceName:
		return spacedFolder(UserMark + "/" + user + "/" + space)
	}
	return "", false
}

// PrivateStoresFolder: the folder all of the user's private spaces'
// folders lie in under l, their personal space's too: the parent of any of
// them ("spaces/~/alice"; "~/alice", beside ~/alice/home and
// ~/alice/journal), what names all of a user's private pages at once (a
// removed user's) and holds their private spaces' folders. False where
// PrivateSpaceFolder keeps no private space for the user. The user's
// name is the caller's to check (a user's, UserNameRE): an empty one, or
// one with a "/" (Alice/..), names a folder above every user's
// ("spaces/~" under OneStore), so all of their private pages.
func (l StoreLayout) PrivateStoresFolder(user string) (string, bool) {
	folder, ok := l.PrivateSpaceFolder(user, "x")
	if !ok {
		return "", false
	}
	return path.Dir(folder), true
}

// UsersFolder: the folder every user's PrivateStoresFolder lies in under
// l ("spaces/~", "~"); false under a layout that keeps none.
func (l StoreLayout) UsersFolder() (string, bool) {
	switch l {
	case OneStore:
		return UsersDir, true
	case SpaceStores:
		return UserMark, true
	}
	return "", false
}

// SpacesFolderKept: the folder that holds the users' and the made spaces'
// folders and nothing itself under l ("spaces"); false where no folder
// does: under SpaceStores they lie at the wiki's top and in ~/.
func (l StoreLayout) SpacesFolderKept() (string, bool) {
	if l == OneStore {
		return SpacesDir, true
	}
	return "", false
}

// spacedFolder: folder where it is a store's key under SpaceStores other
// than main's (IsStoreKey): the folder of a made space, a user's personal
// space or a private space; false for any other ("", "spaces", "Dev",
// "~//home", main).
func spacedFolder(folder string) (string, bool) {
	if folder == MainSpaceName || !IsStoreKey(folder) {
		return "", false
	}
	return folder, true
}

// Folder: p's folder under l, relative to the wiki: under OneStore
// "spaces/~/alice", a private space's "spaces/~/alice/journal",
// "spaces/dev", the main space's (MainFolder) for the shared pages and for
// the wiki's guide, kept there, and a task's files' address,
// _tasks/files/<id> (the files lie in their owner's folder, KeptFolder).
// Under SpaceStores ok only where it is a store's key (a made space's
// name, a user's and a private space's that StoreOf reads back), never for
// a task's files, whose address is no rel there, nor for no one's. ok
// false for no one's under either, which has none, so that no caller
// reads its "" as the main space's. Code that means "a user's or a
// space's folder" asks LinkedFolder. There is no Place.Folder: a method
// that silently answers for one layout is how its callers went wrong.
func (l StoreLayout) Folder(p Place) (string, bool) {
	switch l {
	case OneStore:
		switch p.Kind {
		case OfEveryone, OfGuide:
			return l.MainFolder(), true
		case OfUser:
			return l.UserFolder(p.Name) + p.spaceSuffix(), true
		case OfSpace:
			return l.SpaceFolder(p.Name), true
		case OfTask:
			return TaskFilesDir + "/" + p.Name, true
		}
	case SpaceStores:
		switch p.Kind {
		case OfEveryone, OfGuide:
			return l.MainFolder(), true
		case OfUser:
			return l.PrivateSpaceFolder(p.Name, p.Space)
		case OfSpace:
			return spacedFolder(l.SpaceFolder(p.Name))
		}
	}
	return "", false
}

// LinkedFolder: the folder of a user's or a group's place under l (Folder),
// the one a new page from a link on a page there goes into (the editor's
// offer, and a save's links pointed into the page's space); "" for any
// other place, and under SpaceStores for one with no folder there.
func (l StoreLayout) LinkedFolder(p Place) string {
	if l == OneStore {
		switch p.Kind {
		case OfUser:
			return l.UserFolder(p.Name) + p.spaceSuffix()
		case OfSpace:
			return l.SpaceFolder(p.Name)
		}
		return ""
	}
	if p.Kind != OfUser && p.Kind != OfSpace {
		return ""
	}
	folder, ok := l.Folder(p)
	if !ok {
		return ""
	}
	return folder
}

// Home: the slug of p's home page under l, the hub of its pages: the
// index of the main space's folder for everyone's, the index of its
// folder for a user's (PrivateHomeSlug) and a group's (GroupHomeSlug);
// "" for a task's files and no one's, which have none, and under
// SpaceStores for one with no folder there.
func (l StoreLayout) Home(p Place) string {
	switch p.Kind {
	case OfEveryone:
		if l == OneStore || l == SpaceStores {
			return IndexOf(l.MainFolder())
		}
	case OfUser, OfSpace:
		if folder := l.LinkedFolder(p); folder != "" {
			return IndexOf(folder)
		}
	}
	return ""
}

// Uploads: the folder p keeps its uploads in under l, relative to the
// wiki (UploadFolderGlobs): the _assets of its folder, the main space's
// for everyone's; under SpaceStores none for a task's files (their one rel
// is the owner's, KeptFolder); ok false for no one's, which keeps none.
func (l StoreLayout) Uploads(p Place) (string, bool) {
	switch p.Kind {
	case OfEveryone:
		if folder, ok := l.Folder(p); ok {
			return path.Join(folder, "_assets"), true
		}
	case OfUser, OfSpace, OfTask:
		if folder, ok := l.Folder(p); ok {
			return folder + "/_assets", true
		}
	}
	return "", false
}

// Lists: what is kept at q is listed in a folder of p's under l, the
// place of what is put in that folder (ListFolder): p's own, and under
// OneStore a private space's in its user's personal folder, whose folder
// is one of theirs; under SpaceStores only in p's own folder: a private
// space is a store beside its user's personal one, not in it. No one's
// place, which has no folder, lists nothing and is listed nowhere.
func (l StoreLayout) Lists(p, q Place) bool {
	pf, pok := l.Folder(p)
	qf, qok := l.Folder(q)
	return pok && qok && (pf == qf || l == OneStore && p.Kind == OfUser && p.Space == "" && q.Kind == OfUser && q.Name == p.Name)
}

// TaskFilesFolder: the folder the files of the task id of owner are kept
// in under l: _tasks/files/<id> in owner's folder (OwnerFolder). ok false
// for an id that is no folder's name (TaskFolderRE): a task file's id is
// read as it is stored, and "../../x" would name a folder outside
// _tasks/files; its caller keeps no files for that task, never others.
func (l StoreLayout) TaskFilesFolder(owner taskmodel.Owner, id string) (string, bool) {
	if !TaskFolderRE.MatchString(id) {
		return "", false
	}
	return path.Join(l.OwnerFolder(owner), TaskFilesDir, id), true
}

// OwnerFolder: the folder the task store keeps owner's files in under l
// (OwnerFolder); under SpaceStores its space's key (OwnerSpace): main for
// the shared owner, ~/<user>/home for a user's own, a private space's or
// a group's folder; NoOwnersFolder for any owner OwnerSpace refuses (the
// zero Owner, the visitor's "_visitor", "@" names, a private space
// home, a group main).
func (l StoreLayout) OwnerFolder(owner taskmodel.Owner) string {
	if l == OneStore {
		return oneStoreOwnerFolder(owner)
	}
	if key, ok := OwnerSpace(owner); ok && l == SpaceStores {
		return key
	}
	return NoOwnersFolder
}

// FolderOwner: whose task files folder holds under l, as OwnerFolder
// files them (FolderOwner); under SpaceStores the owner whose space's key
// the folder is, as spelled (main the shared owner's, ~/<user>/home the
// user's own), false for any folder that is no owner's key. Every key
// IsStoreKey takes is one OwnerSpace gives that owner (the shared one's
// main, a group's its name, a user's ~/<user>/home, a private space's
// its folder), so the owner is read from the key's names alone.
func (l StoreLayout) FolderOwner(folder string) (taskmodel.Owner, bool) {
	if l == OneStore {
		return oneStoreFolderOwner(folder)
	}
	if l != SpaceStores || !IsStoreKey(folder) {
		return taskmodel.Owner{}, false
	}
	var o taskmodel.Owner
	if rest, mine := strings.CutPrefix(folder, UserMark+"/"); mine {
		user, space, _ := strings.Cut(rest, "/")
		o = taskmodel.PrivateSpaceOwner(user, space)
		if space == personalSpaceName {
			o = taskmodel.UserOwner(user)
		}
	} else {
		o = taskmodel.SpaceOwner(folder)
		if folder == MainSpaceName {
			o = taskmodel.SharedOwner()
		}
	}
	return o, true
}

// AddressedFolder: the folder of the space an address names name
// (AddressedFolder) under l: under OneStore unchecked, as today; under
// SpaceStores "~alice" is ~/alice/home, "~alice/journal" ~/alice/journal,
// any other name a made space's folder, each only where it is a store's
// key other than main's (spacedFolder); false for "", "~", "spaces",
// "Dev", "main" and "~alice/home", no address of a space's store.
func (l StoreLayout) AddressedFolder(name string) (string, bool) {
	switch l {
	case OneStore:
		if user, mine := strings.CutPrefix(name, UserMark); mine {
			return l.UserFolder(user), true
		}
		return l.SpaceFolder(name), true
	case SpaceStores:
		rest, mine := strings.CutPrefix(name, UserMark)
		if !mine {
			return spacedFolder(l.SpaceFolder(name))
		}
		user, space, _ := strings.Cut(rest, "/")
		return l.PrivateSpaceFolder(user, space)
	}
	return "", false
}

// UserMarkPlaced: every "~" in the path p (slash-separated, cleaned) is
// where l keeps the users' folders (UserMarkPlaced): under SpaceStores the
// whole first name, followed by a user's name that is neither empty nor
// starts with "_" or ".".
// Names as spelled, the rel not judged clean ("dev/../main/x" is in
// dev's): no place, and under SpaceStores an unclean rel is no one's at
// PlaceOf. Its callers ask it for a message or a notice, never for
// access; one that decides who sees what asks PlaceOf.
func (l StoreLayout) UserMarkPlaced(p string) bool {
	switch l {
	case OneStore, SpaceStores:
		if !strings.Contains(p, UserMark) {
			return true
		}
	default:
		return false
	}
	mark, after, inside := strings.Cut(p, "/")
	if l == OneStore {
		dir, rest, _ := strings.Cut(p, "/")
		mark, after, inside = strings.Cut(rest, "/")
		if !strings.EqualFold(dir, SpacesDir) {
			return false
		}
	}
	if mark != UserMark || strings.Contains(after, UserMark) {
		return false
	}
	user, _, _ := strings.Cut(after, "/")
	return !inside || user != "" && !strings.HasPrefix(user, "_") && !strings.HasPrefix(user, ".")
}

// InUserFolder: p is in a user's folder under l, as spelled
// (InUserFolder): under SpaceStores it starts with "~/" and a name.
// Names as spelled, the rel not judged clean ("dev/../main/x" is in
// dev's): no place, and under SpaceStores an unclean rel is no one's at
// PlaceOf. Its callers ask it for a message or a notice, never for
// access; one that decides who sees what asks PlaceOf.
func (l StoreLayout) InUserFolder(p string) bool {
	prefix := UserMark + "/"
	switch l {
	case OneStore:
		prefix = UsersDir + "/"
	case SpaceStores:
	default:
		return false
	}
	user, ok := strings.CutPrefix(p, prefix)
	return ok && user != "" && !strings.HasPrefix(user, "/")
}

// InSpaceFolder: p is in a made space's folder under l, as spelled
// (InSpaceFolder): under SpaceStores its first name is a SpaceName (never
// main, nor one starting with "~") other than spaces, as StoreOf reads it.
// Names as spelled, the rel not judged clean ("dev/../main/x" is in
// dev's): no place, and under SpaceStores an unclean rel is no one's at
// PlaceOf. Its callers ask it for a message or a notice, never for
// access; one that decides who sees what asks PlaceOf.
func (l StoreLayout) InSpaceFolder(p string) bool {
	switch l {
	case OneStore:
		dir, rest, _ := strings.Cut(p, "/")
		return dir == SpacesDir && rest != "" && !strings.HasPrefix(rest, UserMark)
	case SpaceStores:
		first, _, _ := strings.Cut(p, "/")
		return first != SpacesDir && SpaceName(first)
	}
	return false
}

// QuicknoteRE: a note's slug's shape under l (QuicknoteRE): under
// SpaceStores at the top of a user's personal space,
// ~/<user>/home/<stamp>_<title>, the first group its timestamp. Under a
// layout that is neither, a pattern nothing matches.
func (l StoreLayout) QuicknoteRE() *regexp.Regexp {
	switch l {
	case OneStore:
		return QuicknoteRE
	case SpaceStores:
		return spacedQuicknoteRE
	}
	return nothingRE
}

var (
	spacedQuicknoteRE = regexp.MustCompile(`^` + UserMark + `/[a-z0-9-]+/` + personalSpaceName + `/(\d{4}-\d{2}-\d{2}_` +
		`\d{2}-\d{2}-\d{2})_(.+)$`)
	nothingRE = regexp.MustCompile(`[^\x00-\x{10FFFF}]`)
)

// UploadFolderGlobs: where the uploads are kept under l, as globs of
// folders in the wiki (UploadFolderGlobs): under SpaceStores the _assets
// of a store's top and of its tasks' files, each "*" before them a part of
// a store's key (UploadIn holds them to StoreOf).
func (l StoreLayout) UploadFolderGlobs() []string {
	switch l {
	case OneStore:
		return []string{"_assets", SpacesDir + "/*/_assets", TaskFilesDir + "/*/_assets", SpacesDir + "/*/" + TaskFilesDir + "/*/_assets",
			UsersDir + "/*/_assets", UsersDir + "/*/" + TaskFilesDir + "/*/_assets", UsersDir + "/*/*/_assets",
			UsersDir + "/*/*/" + TaskFilesDir + "/*/_assets"}
	case SpaceStores:
		private := UserMark + "/*/*"
		return []string{"*/_assets", "*/" + TaskFilesDir + "/*/_assets", private + "/_assets", private + "/" + TaskFilesDir + "/*/_assets"}
	}
	return nil
}

// UploadIn: the name of the file rel where it lies directly in an
// uploads' folder under l (UploadIn); under SpaceStores also only where
// the rel is a store's and clean (spacedRel), so "spaces/_assets/x",
// "dev/../main/_assets/x" or "Dev/_assets/x" are in none. Read from the
// names alone: "~/ghost/x/_assets/y" is in one though no user ghost has a
// space x; whether that store exists is the router's and PlaceOf's to
// refuse, never this answer's.
func (l StoreLayout) UploadIn(rel string, starOK func(part string) bool) (name string, ok bool) {
	switch l {
	case OneStore:
		return uploadIn(l.UploadFolderGlobs(), rel, starOK)
	case SpaceStores:
		if _, _, ok := spacedRel(rel); !ok {
			return "", false
		}
		return uploadIn(l.UploadFolderGlobs(), rel, starOK)
	}
	return "", false
}

// NamesKeptDir: msg may name a path that is not the main space's under l
// (NamesKeptDir); under SpaceStores any message holding "/", "~", a
// backslash or "%2F" (in any case), as every space's folder is at the
// top beside main's and StoreWords reads the last two as "/".
func (l StoreLayout) NamesKeptDir(msg string) bool {
	switch l {
	case OneStore:
		return keptDirRE.MatchString(msg)
	case SpaceStores:
		return strings.ContainsAny(msg, "/\\"+UserMark) || strings.Contains(strings.ToLower(msg), "%2f")
	}
	return true
}

// FolderNames: how many names the folder of the place a file (slash-
// separated, relative to the wiki) is kept in has under l. OneStore, in
// any case as a commit message may write it: three in the users' folder
// (spaces/~/alice), two anywhere else (spaces/dev, private/alice).
// SpaceStores, as spelled: its store's key's (StoreOf), three for
// ~/alice/home and ~/alice/journal, one for dev and main; one for a
// file of no store, and under a layout that is neither, so that every
// folder below its first name counts as inside the place.
func (l StoreLayout) FolderNames(file string) int {
	switch l {
	case OneStore:
		if dir, rest, _ := strings.Cut(file, "/"); strings.EqualFold(dir, SpacesDir) && strings.HasPrefix(rest, UserMark+"/") {
			return 3
		}
		return 2
	case SpaceStores:
		if key, _, ok := StoreOf(l, file); ok {
			return strings.Count(key, "/") + 1
		}
	}
	return 1
}

// FoldersWithin: the folders a file kept in a user's or a group's folder
// is in under l, below that folder (the place's own is its user's or
// group's name, which privateNameRE takes whole; its store's key under
// SpaceStores: l.FolderNames), each with its "/" as a commit message
// writes a folder: of spaces/~/alice/a b/c/d.md, spaces/~/alice/a b/ and
// spaces/~/alice/a b/c/; under SpaceStores of ~/alice/home/a b/d.md,
// ~/alice/home/a b/.
func (l StoreLayout) FoldersWithin(file string) []string {
	var folders []string
	depth, own := 0, l.FolderNames(file)
	for i := 0; i < len(file); i++ {
		if file[i] == '/' {
			if depth++; depth > own {
				folders = append(folders, file[:i+1])
			}
		}
	}
	return folders
}

// oneStoreOwnerFolder: OwnerFolder under OneStore, its body before the
// layouts.
func oneStoreOwnerFolder(owner taskmodel.Owner) string {
	if owner.Check() != nil {
		return NoOwnersFolder
	}
	if owner.Shared() {
		return OneStore.MainFolder()
	}
	if g, ok := owner.Group(); ok {
		return OneStore.SpaceFolder(g)
	}
	u, ok := owner.User()
	if !ok {
		return NoOwnersFolder
	}
	space, spaced := owner.Space()
	if !spaced && !strings.Contains(u, "/") {
		return OneStore.UserFolder(u)
	}
	folder, _ := OneStore.PrivateSpaceFolder(u, space) // never false under OneStore
	if back, ok := oneStoreFolderOwner(folder); !spaced || !ok || back != owner {
		return NoOwnersFolder
	}
	return folder
}

// oneStoreFolderOwner: FolderOwner under OneStore, its body before the
// layouts.
func oneStoreFolderOwner(folder string) (taskmodel.Owner, bool) {
	dir, name, _ := strings.Cut(folder, "/")
	user, mine := strings.CutPrefix(name, UserMark+"/")
	switch {
	case dir != SpacesDir || name == "":
		return taskmodel.Owner{}, false
	case mine && strings.Count(user, "/") == 1:
		return privateSpaceOwner(folder, user)
	case mine && user != "" && !strings.Contains(user, "/") && OneStore.UserMarkPlaced(folder) && taskmodel.UserOwner(user).Private():
		return taskmodel.UserOwner(user), true
	case !mine && !strings.HasPrefix(name, UserMark) && !strings.Contains(name, "/"):
		return taskmodel.SpaceOwner(name), true
	}
	return taskmodel.Owner{}, false
}
