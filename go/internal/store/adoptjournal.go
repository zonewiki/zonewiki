// What the store knows of zonewiki space adopt beside its temp folder
// (adopttemp.go): its lock, the journal 0.9.0 left of one cut off
// (AdoptCutOffIn), and what is listed and lies at a key's place.

package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"zonewiki/internal/history"
	"zonewiki/internal/place"
)

// adoptJournalName: the journal in .zone of 0.9.0's adopt.
const adoptJournalName = "adopt.json"

// AdoptLockPath: adopt's lock of the wiki whose folder is data, which the
// command holds (LockFileNow) from its first check to its end, so that one
// adopt runs at a time and no one takes its temp folder away; the start takes it
// to finish a cut-off one (finishTemps), a format to run beside none.
//
//zone:door
func AdoptLockPath(data string) string { return filepath.Join(StateDirIn(data), "adopt.lock") }

// AdoptCutOffIn: why neither a start nor a command opens the wiki in dir
// where 0.9.0's journal of an adopt is there, whatever it says: that adopt
// was cut off, and its folder may lie whole in the archive alone, so
// nothing may be made, written or deleted at its key until it is finished.
// Nil where none is there; an error too where it can't be looked for,
// never "none" then.
//
//zone:door
func AdoptCutOffIn(dir string) error {
	path := filepath.Join(StateDirIn(dir), adoptJournalName)
	switch _, err := os.Lstat(path); {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("%s can't be looked for (%v), to see whether an adopt was cut off: make it readable", path, err)
	}
	return fmt.Errorf("an adopt by Zonewiki 0.9.0 was cut off (%s is there, its \"key\" names the space): nothing opens the wiki until it is finished. "+
		"The best way: with Zonewiki 0.9.0, run zonewiki space adopt again with that key, the entries (each with a +) and the title that file says, then start this one. "+
		"By hand: An adopt 0.9.0 left, in docs/spec/deployment.md", path)
}

// RepoListed: the store key's line on the list of the repositories Zonewiki
// made in the wiki's folder (ListRepos), and whether it has one; an error
// where the list can't be read, never "not listed" then.
// Open to main for the list an adopt goes on.
//
//zone:door main
func (st *Store) RepoListed(key string) (m RepoMade, listed bool, err error) {
	list, err := readReposList(st.dataDir())
	if err != nil {
		return RepoMade{}, false, err
	}
	m, listed = list[key]
	return m, listed, nil
}

// StoreRepoThere: the store key's folder in the wiki's folder holds a
// repository (history.HasGitDir); an error where its .git can't be
// looked at, never "none" then.
func (st *Store) StoreRepoThere(key string) (bool, error) {
	return history.HasGitDir(filepath.Join(st.dataDir(), filepath.FromSlash(place.StoreFolder(key))))
}
