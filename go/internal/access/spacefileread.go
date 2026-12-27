// The spaces' files read for the layers above (spaces' operations): their
// names, whether one is there, a file's text, the spaces' log and the
// space book, each keeping "not there" apart from a read that failed. The
// writes are spacefile.go's, under each file's lock (LockSpaceFile).

package access

import (
	"errors"
	"fmt"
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
// has are none. noFile: those at whose name lies no file (a link, a folder;
// people.MsgSpaceNoFile), so whom the space's file names can't be told. None
// and no error where the folder isn't there; an error where it can't be
// listed (people.ListSpaceFiles).
func (ac *Access) SpaceFileNames() (names, noFile []string, err error) {
	entries, err := people.ListSpaceFiles(ac.StatePath(people.SpaceFilesDir))
	if err != nil {
		return nil, nil, err
	}
	for _, e := range entries {
		switch n := e.Name(); {
		case !place.SpaceName(n) && n != place.MainSpaceFile:
		case e.Type().IsRegular():
			names = append(names, n)
		default:
			noFile = append(noFile, n)
		}
	}
	return names, noFile, nil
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

// SpacesLog: .zone/spaces.log opened for reading, to be closed; an error
// where it can't be, fs.ErrNotExist only where none is there: a link that
// leads nowhere is a log that can't be read.
func (ac *Access) SpacesLog() (io.ReadSeekCloser, error) {
	path := ac.StatePath(people.SpacesLogName)
	f, err := os.Open(path)
	if err == nil {
		return f, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		if l, lerr := os.Lstat(path); lerr == nil && l.Mode()&fs.ModeSymlink != 0 { // a file: just made
			return nil, fmt.Errorf("%s is a link that leads nowhere", path)
		}
	}
	return nil, err
}

// spacesLogText: what the spaces' log (SpacesLog) says, "" where there is
// none; an error, which names it, where it can't be read.
func (ac *Access) spacesLogText() (string, error) {
	f, err := ac.SpacesLog()
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	var b []byte
	if err == nil {
		defer f.Close()
		b, err = io.ReadAll(f)
	}
	if err != nil {
		return "", fmt.Errorf("%s/%s can't be read (%w)", people.StateDirName, people.SpacesLogName, err)
	}
	return string(b), nil
}

// WithSpaceFiles: s with the spaces' files read into it (LoadSpaceBook),
// those unchanged since the settings in effect read them taken from
// those.
func (ac *Access) WithSpaceFiles(s *people.Settings) *people.Settings {
	return ac.WithSpacesOf(s, ac.Settings())
}
