// The spaces' files read for the layers above (spaces' operations): their
// names, whether one is there, a file's text, the spaces' log and the
// space book, each keeping "not there" apart from a read that failed. The
// writes are spacefile.go's, under each file's lock (LockSpaceFile).

package access

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
)

// SpaceFileNames: the spaces' files in .zone/spaces/, A–Z: each made
// space's and the main space's; a temporary file, a lock, a name no space
// has are none. None and no error where the folder isn't there; an error
// where it can't be listed (people.ListSpaceFiles).
func (ac *Access) SpaceFileNames() ([]string, error) {
	entries, err := people.ListSpaceFiles(ac.StatePath(people.SpaceFilesDir))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if n := e.Name(); (place.SpaceName(n) || n == place.MainSpaceFile) && e.Type().IsRegular() {
			out = append(out, n)
		}
	}
	return out, nil
}

// HasPrivateSpaceFiles: the folder of the user name's private spaces' files,
// .zone/spaces/~<name>, is there, in any case and whatever is in it (a
// link or a file at its name too): a space made and never written to has
// no folder but its file, and is handed with it to whoever gets the name.
// An error where the spaces' files can't be listed (people.ListSpaceFiles).
func (ac *Access) HasPrivateSpaceFiles(name string) (bool, error) {
	entries, err := people.ListSpaceFiles(ac.StatePath(people.SpaceFilesDir))
	return slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return strings.EqualFold(e.Name(), place.UserMark+name) }), err
}

// SpaceFileThere: whether the space name's file (a made space's name, or
// a private one's ~user/name) is in .zone/spaces/, a link or anything else
// at its name too. Where it can't be looked at, true with the error: a
// caller asking only "there" stays closed (a name taken, a move refused).
func (ac *Access) SpaceFileThere(name string) (bool, error) {
	_, err := os.Lstat(ac.StatePath(people.SpaceFilesDir, name))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return true, err
}

// ReadSpaceFile: what the space name's file says, and whether it is
// there; an error where it can't be read (one that isn't there is none).
// Read without its lock: a caller that writes after takes LockSpaceFile
// first.
func (ac *Access) ReadSpaceFile(name string) (text string, there bool, err error) {
	b, err := os.ReadFile(ac.StatePath(people.SpaceFilesDir, name))
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return string(b), true, nil
}

// ReadSpace: the space name's file read as a space (people.ReadSpace):
// one that can't be read, or is empty, is Broken.
func (ac *Access) ReadSpace(name string) people.Space {
	return people.ReadSpace(ac.StatePath(people.SpaceFilesDir, name), name)
}

// privateFileOpen: user's private space name is open as its file on disk
// says now, by the holder of the settings lock.
func (ac *Access) privateFileOpen(user, name string) bool {
	sp := people.ReadPrivateSpace(ac.StatePath(people.SpaceFilesDir, privateFile(user, name)), user, name)
	return sp.Broken == "" && !sp.Ended
}

// SpacesLog: .zone/spaces.log opened for reading, to be closed; an error
// (fs.ErrNotExist among them) where it can't be.
func (ac *Access) SpacesLog() (io.ReadCloser, error) {
	return os.Open(ac.StatePath(people.SpacesLogName))
}

// WithSpaceFiles: s with the spaces' files read into it (LoadSpaceBook),
// those unchanged since the settings in effect (or the change waiting)
// read them taken from those.
func (ac *Access) WithSpaceFiles(s *people.Settings) *people.Settings {
	return s.WithSpaceBook(people.LoadSpaceBook(ac.StatePath(people.SpaceFilesDir), ac.LatestSettings().Spaces()))
}
