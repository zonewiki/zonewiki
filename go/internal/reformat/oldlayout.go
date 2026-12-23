// The old layout (format 3 and before: one repository for the whole wiki,
// the main space at its top, the others in spaces/) as a wiki in it read
// its own paths, which the format lays out anew and an import of an older
// archive still places. Nothing else reads that layout, so a mistake here
// shows nowhere else: it gives a file to the wrong people for good.

package reformat

import (
	"path"
	"strings"

	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
)

const (
	// oldUsersDir: the folder the users' folders were in, spaces/~.
	oldUsersDir = place.SpacesDir + "/" + place.UserMark
	// oldUploadsName: the name of a space's uploads' folder, the same in
	// the new layout.
	oldUploadsName = "_assets"
)

// oldPlaceOf: the place of rel (slash-separated, relative to the wiki) as
// a running wiki in the old layout read it with the settings s, but for
// the wiki's guide, which is the main space's here (Everyone): cleaned and
// its folders' names folded, a user's folder theirs only where s has the
// user, a private space's only where s's space book has its file
// (PrivateIn), else that user's personal space. No one's for nil settings,
// so nothing reads as the main space's before they load.
func oldPlaceOf(s *people.Settings, rel string) place.Place {
	noOnes := place.Place{Kind: place.OfNoOne}
	if s == nil {
		return noOnes
	}
	dir, rest, found := strings.Cut(path.Clean(rel), "/")
	if !found {
		dir = strings.TrimSuffix(dir, ".md") // the page of that name, as git names its file
	}
	switch {
	case !strings.EqualFold(dir, place.SpacesDir):
		return place.Everyone()
	case !found:
		return noOnes // spaces itself
	}
	name, after, inside := strings.Cut(place.FoldName(rest), "/")
	user, below, in := strings.Cut(after, "/")
	switch {
	case !inside:
		return noOnes
	case name == place.UserMark && in && user != "" && s.Users[user] != nil:
		return place.Place{Kind: place.OfUser, Name: user, Space: s.Spaces().PrivateIn(user, below)}
	case !strings.HasPrefix(name, place.UserMark) && place.SpaceName(name):
		return place.Place{Kind: place.OfSpace, Name: name}
	}
	return noOnes
}

// oldTaskFolderOwner: whose task files the folder of an old head holds, as
// the task store read it (taskfiles.Store.FolderOwner): the top the shared
// owner's, spaces/<name> the made space's, spaces/~/<user> the user's own,
// spaces/~/<user>/<space> the private space's, each as spelled and by its
// names alone; false for any other.
func oldTaskFolderOwner(folder string) (taskmodel.Owner, bool) {
	if folder == "" {
		return taskmodel.SharedOwner(), true
	}
	dir, name, _ := strings.Cut(folder, "/")
	if dir != place.SpacesDir || name == "" {
		return taskmodel.Owner{}, false
	}
	below, mine := strings.CutPrefix(name, place.UserMark+"/")
	user, space, private := strings.Cut(below, "/")
	switch {
	case !mine && !strings.HasPrefix(name, place.UserMark) && !strings.Contains(name, "/"):
		return taskmodel.SpaceOwner(name), true
	case !mine || !OldUserMarkPlaced(folder):
	case private && place.UserNameRE.MatchString(user) && place.PrivateSpaceName(space):
		return taskmodel.PrivateSpaceOwner(user, space), true
	case !private && user != "" && taskmodel.UserOwner(user).Private():
		return taskmodel.UserOwner(user), true
	}
	return taskmodel.Owner{}, false
}

// oldFolder: the folder of a user's or a made space's place (spaces/dev,
// spaces/~/alice, spaces/~/alice/journal); "" for any other place, the
// main space's among them, whose folder was the wiki's top.
func oldFolder(p place.Place) string {
	switch {
	case p.Kind == place.OfSpace:
		return place.SpacesDir + "/" + p.Name
	case p.Kind == place.OfUser && p.Space == "":
		return oldUsersDir + "/" + p.Name
	case p.Kind == place.OfUser:
		return oldUsersDir + "/" + p.Name + "/" + p.Space
	}
	return ""
}

// oldAddressedFolder: the folder of the space an upload's address names
// name (dev, ~alice, ~alice/journal), the name unchecked.
func oldAddressedFolder(name string) string {
	if user, mine := strings.CutPrefix(name, place.UserMark); mine {
		return oldUsersDir + "/" + user
	}
	return place.SpacesDir + "/" + name
}

// OldUploadGlobs: where a wiki in the old layout kept its uploads, as globs
// of folders relative to the wiki: what an import of an older archive tells
// its one repository to pack without deltas.
func OldUploadGlobs() []string {
	const space, user, private = place.SpacesDir + "/*/", oldUsersDir + "/*/", oldUsersDir + "/*/*/"
	const taskFiles = place.TaskFilesDir + "/*/" + oldUploadsName
	return []string{oldUploadsName, space + oldUploadsName, taskFiles, space + taskFiles,
		user + oldUploadsName, user + taskFiles, private + oldUploadsName, private + taskFiles}
}

// OldUserMarkPlaced: every "~" in the path rel (slash-separated, cleaned)
// is where the old layout kept the users' folders, spaces/~/<user>, the
// user's name neither empty nor starting with "_" or ".": which folders of
// an older archive an import counts pages in. By the names alone, so never
// asked for who may see what.
func OldUserMarkPlaced(rel string) bool {
	if !strings.Contains(rel, place.UserMark) {
		return true
	}
	dir, rest, _ := strings.Cut(rel, "/")
	mark, after, inside := strings.Cut(rest, "/")
	if !strings.EqualFold(dir, place.SpacesDir) || mark != place.UserMark || strings.Contains(after, place.UserMark) {
		return false
	}
	user, _, _ := strings.Cut(after, "/")
	return !inside || user != "" && !strings.HasPrefix(user, "_") && !strings.HasPrefix(user, ".")
}
