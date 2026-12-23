// The folders of places: which folder a place, an owner or a space's name
// has, and which folders and paths a rel's names say it is in
// (testdata/folders.json holds the answers). A space's folder is its
// store's key (StoreOf), read as spelled: no case folded, no rel cleaned,
// an unclean one no one's.

package place

import (
	"path"
	"regexp"
	"strings"
	"zonewiki/internal/taskmodel"
)

// MainFolder: the main space's folder, main.
func MainFolder() string { return MainSpaceName }

// MainHolds: rel is in the main space's folder, by its names alone: its
// first name is exactly main, more follows, and the rel is clean
// (spacedRel).
func MainHolds(rel string) bool {
	key, _, ok := spacedRel(rel)
	return ok && key == MainSpaceName
}

// spacedRel: StoreOf's answer for rel, where the rel is also clean
// inside its store (cleanRel, as FromPage asks it): an unclean rel ("dev/../main/x", "main//x") is no one's, so that what reads a rel's
// place and the router read one string.
func spacedRel(rel string) (key, inner string, ok bool) {
	key, inner, ok = StoreOf(rel)
	if !ok || !cleanRel(inner) {
		return "", "", false
	}
	return key, inner, true
}

// SpaceFolder: the folder of a made space's name ("dev"), the name
// unchecked.
func SpaceFolder(name string) string { return name }

// UserFolder: the folder of the user name's personal space
// ("~/alice/home"), the name unchecked.
func UserFolder(name string) string {
	return UserMark + "/" + name + "/" + personalSpaceName
}

// PrivateSpaceFolder: the folder of the user's private space
// ("~/alice/journal"), the personal space's for the space ""; false where
// it is no store's key (spacedFolder: a name no user or private space may
// have), and for the space home, whose folder is the personal space's (a
// private space so named has none).
func PrivateSpaceFolder(user, space string) (string, bool) {
	switch space {
	case "":
		return spacedFolder(UserFolder(user))
	case personalSpaceName:
		return "", false
	}
	return spacedFolder(UserMark + "/" + user + "/" + space)
}

// PrivateStoresFolder: the folder all of the user's private spaces'
// folders lie in, their personal space's too: the parent of any of them
// ("~/alice", of ~/alice/home and ~/alice/journal), what names all of a
// user's private pages at once (a removed user's) and holds their private
// spaces' folders. False where
// PrivateSpaceFolder keeps no private space for the user (no user's name).
func PrivateStoresFolder(user string) (string, bool) {
	folder, ok := PrivateSpaceFolder(user, "x")
	if !ok {
		return "", false
	}
	return path.Dir(folder), true
}

// UsersFolder: the folder every user's PrivateStoresFolder lies in, "~";
// always true.
func UsersFolder() (string, bool) { return UserMark, true }

// spacedFolder: folder where it is a store's key other than main's
// (IsStoreKey): the folder of a made space, a user's personal space or a
// private space; false for any other ("", "spaces", "Dev",
// "~//home", main).
func spacedFolder(folder string) (string, bool) {
	if folder == MainSpaceName || !IsStoreKey(folder) {
		return "", false
	}
	return folder, true
}

// Folder: p's folder, relative to the wiki: "~/alice/home", a private
// space's "~/alice/journal", "dev", the main space's (MainFolder) for the
// shared pages and for the wiki's guide, kept there. ok only where it is a
// store's key (a made space's name, a user's and a private space's that
// StoreOf reads back), never for a task's files, whose address is no rel
// (the files lie in their owner's folder, KeptFolder), nor for no one's,
// so that no caller reads its "" as the main space's. Code that means "a
// user's or a space's folder" asks LinkedFolder.
func (p Place) Folder() (string, bool) {
	switch p.Kind {
	case OfEveryone, OfGuide:
		return MainFolder(), true
	case OfUser:
		return PrivateSpaceFolder(p.Name, p.Space)
	case OfSpace:
		return spacedFolder(SpaceFolder(p.Name))
	}
	return "", false
}

// LinkedFolder: the folder of a user's or a group's place (Folder), the
// one a new page from a link on a page there goes into (the editor's
// offer, and a save's links pointed into the page's space); "" for any
// other place, and for one with no folder.
func (p Place) LinkedFolder() string {
	if p.Kind != OfUser && p.Kind != OfSpace {
		return ""
	}
	folder, ok := p.Folder()
	if !ok {
		return ""
	}
	return folder
}

// Home: the slug of p's home page, the hub of its pages: the index of the
// main space's folder for everyone's, the index of its folder for a user's
// (PrivateHomeSlug) and a group's (GroupHomeSlug); "" for a task's files
// and no one's, which have none, and for one with no folder.
func (p Place) Home() string {
	if p.Kind == OfEveryone {
		return IndexOf(MainFolder())
	}
	if folder := p.LinkedFolder(); folder != "" {
		return IndexOf(folder)
	}
	return ""
}

// Uploads: the folder p keeps its uploads in, relative to the wiki
// (UploadFolderGlobs): the _assets of its folder, the main space's for
// everyone's; ok false for the wiki's guide, for a task's files (their one
// rel is the owner's, KeptFolder) and for no one's, which keep none.
func (p Place) Uploads() (string, bool) {
	switch p.Kind {
	case OfEveryone, OfUser, OfSpace:
		if folder, ok := p.Folder(); ok {
			return folder + "/_assets", true
		}
	}
	return "", false
}

// Lists: what is kept at q is listed in a folder of p's, the place of what
// is put in that folder (ListFolder): in p's own folder only, as a private
// space is a store beside its user's personal one, not in it. No one's
// place, which has no folder, lists nothing and is listed nowhere.
func (p Place) Lists(q Place) bool {
	pf, pok := p.Folder()
	qf, qok := q.Folder()
	return pok && qok && pf == qf
}

// TaskFilesFolder: the folder the files of the task id of owner are kept
// in: _tasks/files/<id> in owner's folder (OwnerFolder). ok false
// for an id that is no folder's name (TaskFolderRE): a task file's id is
// read as it is stored, and "../../x" would name a folder outside
// _tasks/files; its caller keeps no files for that task, never others.
func TaskFilesFolder(owner taskmodel.Owner, id string) (string, bool) {
	if !TaskFolderRE.MatchString(id) {
		return "", false
	}
	return path.Join(OwnerFolder(owner), TaskFilesDir, id), true
}

// OwnerFolder: the folder the task store keeps owner's files in: its
// space's key (OwnerSpace), main for the shared owner, ~/<user>/home for a
// user's own, a private space's or a group's folder; NoOwnersFolder for
// any owner OwnerSpace refuses (the zero Owner, the visitor's "_visitor",
// "@" names, a private space home, a group main).
func OwnerFolder(owner taskmodel.Owner) string {
	if key, ok := OwnerSpace(owner); ok {
		return key
	}
	return NoOwnersFolder
}

// FolderOwner: whose task files folder holds, as OwnerFolder files them:
// the owner whose space's key the folder is, as spelled (main the shared
// owner's, ~/<user>/home the user's own), false for any folder that is no
// owner's key. Every key IsStoreKey takes is one OwnerSpace gives that
// owner (the shared one's main, a group's its name, a user's
// ~/<user>/home, a private space's its folder), so the owner is read from
// the key's names alone.
func FolderOwner(folder string) (taskmodel.Owner, bool) {
	if !IsStoreKey(folder) {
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

// AddressedFolder: the folder of the space an address names name: "~alice"
// is ~/alice/home, "~alice/journal" ~/alice/journal, any other name a made
// space's folder, each only where it is a store's key other than main's
// (spacedFolder); false for "", "~", "spaces", "Dev", "main" and
// "~alice/home", no address of a space's store.
func AddressedFolder(name string) (string, bool) {
	rest, mine := strings.CutPrefix(name, UserMark)
	if !mine {
		return spacedFolder(SpaceFolder(name))
	}
	user, space, _ := strings.Cut(rest, "/")
	return PrivateSpaceFolder(user, space)
}

// UserMarkPlaced: every "~" in the path p (slash-separated, cleaned) is
// where the users' folders are kept: the whole first name, followed by a
// user's name that is neither empty nor starts with "_" or ".".
// Names as spelled, the rel not judged clean ("dev/../main/x" is in
// dev's): no place, and an unclean rel is no one's at PlaceOf. Its callers
// ask it for a message or a notice, never for access; one that decides who
// sees what asks PlaceOf.
func UserMarkPlaced(p string) bool {
	if !strings.Contains(p, UserMark) {
		return true
	}
	mark, after, inside := strings.Cut(p, "/")
	if mark != UserMark || strings.Contains(after, UserMark) {
		return false
	}
	user, _, _ := strings.Cut(after, "/")
	return !inside || user != "" && !strings.HasPrefix(user, "_") && !strings.HasPrefix(user, ".")
}

// InUserFolder: p is in a user's folder, as spelled: it starts with "~/"
// and a name. Of names as UserMarkPlaced is: no place.
func InUserFolder(p string) bool {
	user, ok := strings.CutPrefix(p, UserMark+"/")
	return ok && user != "" && !strings.HasPrefix(user, "/")
}

// InSpaceFolder: p is in a made space's folder, as spelled: its first name
// is a SpaceName (never main, nor one starting with "~") other than
// spaces, as StoreOf reads it. Of names as UserMarkPlaced is: no place.
func InSpaceFolder(p string) bool {
	first, _, _ := strings.Cut(p, "/")
	return first != SpacesDir && SpaceName(first)
}

// QuicknoteRE: a note's slug's shape, at the top of a user's personal
// space, ~/<user>/home/<stamp>_<title>, the first group its timestamp.
func QuicknoteRE() *regexp.Regexp { return quicknoteRE }

var quicknoteRE = regexp.MustCompile(`^` + UserMark + `/[a-z0-9-]+/` + personalSpaceName + `/(\d{4}-\d{2}-\d{2}_` +
	`\d{2}-\d{2}-\d{2})_(.+)$`)

// UploadFolderGlobs: where the uploads are kept, as globs of folders in the
// wiki: the _assets of a store's top and of its tasks' files, each "*"
// before them a part of a store's key (UploadIn holds them to StoreOf).
func UploadFolderGlobs() []string {
	private := UserMark + "/*/*"
	return []string{"*/_assets", "*/" + TaskFilesDir + "/*/_assets", private + "/_assets", private + "/" + TaskFilesDir + "/*/_assets"}
}

// UploadIn: the name of the file rel where it lies directly in an
// uploads' folder (UploadFolderGlobs) and is a store's and clean
// (spacedRel), so "spaces/_assets/x", "dev/../main/_assets/x" or
// "Dev/_assets/x" are in none. Read from the names alone:
// "~/ghost/x/_assets/y" is in one though no user ghost has a space x;
// whether that store exists is the router's and PlaceOf's to refuse,
// never this answer's.
func UploadIn(rel string, starOK func(part string) bool) (name string, ok bool) {
	if _, _, ok := spacedRel(rel); !ok {
		return "", false
	}
	return uploadIn(UploadFolderGlobs(), rel, starOK)
}

// NamesKeptDir: msg may name a path that is not the main space's: any
// message holding "/", "~", a backslash or "%2F" (in any case), as every
// space's folder is at the top beside main's and StoreWords reads the last
// two as "/".
func NamesKeptDir(msg string) bool {
	return strings.ContainsAny(msg, "/\\"+UserMark) || strings.Contains(strings.ToLower(msg), "%2f")
}

// FolderNames: how many names the folder of the place a file (slash-
// separated, relative to the wiki) is kept in has, as spelled: its
// store's key's (StoreOf), three for ~/alice/home and ~/alice/journal, one
// for dev and main; one for a file of no store, so that every folder below
// its first name counts as inside the place.
func FolderNames(file string) int {
	if key, _, ok := StoreOf(file); ok {
		return strings.Count(key, "/") + 1
	}
	return 1
}

// FoldersWithin: the folders a file kept in a user's or a group's folder
// is in, below that folder (its store's key: FolderNames), each with its
// "/" as a commit message writes a folder: of ~/alice/home/a b/c/d.md,
// ~/alice/home/a b/ and ~/alice/home/a b/c/.
func FoldersWithin(file string) []string {
	var folders []string
	depth, own := 0, FolderNames(file)
	for i := 0; i < len(file); i++ {
		if file[i] == '/' {
			if depth++; depth > own {
				folders = append(folders, file[:i+1])
			}
		}
	}
	return folders
}

// SpaceAt: the place of the space whose folder is folder (FolderOwner), by
// its name alone: a made space's, a user's home or private space; ok false
// for the main space's folder and any that is no space's.
func SpaceAt(folder string) (p Place, ok bool) {
	owner, ok := FolderOwner(folder)
	if !ok || owner.Shared() {
		return Place{}, false
	}
	if group, made := owner.Group(); made {
		return Place{Kind: OfSpace, Name: group}, true
	}
	user, ok := owner.User()
	space, _ := owner.Space()
	return Place{Kind: OfUser, Name: user, Space: space}, ok
}
