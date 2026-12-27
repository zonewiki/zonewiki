// What the store knows of zonewiki space adopt beside its temp folder
// (adopttemp.go): its lock, and what is listed and lies at a key's place.

package store

import (
	"path/filepath"
	"zonewiki/internal/history"
	"zonewiki/internal/place"
)

// AdoptLockPath: adopt's lock of the wiki whose folder is data, which the
// command holds (LockFileNow) from its first check to its end, so that one
// adopt runs at a time and no one takes its temp folder away; the start takes it
// to finish a cut-off one (finishTemps), a format to run beside none.
//
//zone:door
func AdoptLockPath(data string) string { return filepath.Join(StateDirIn(data), "adopt.lock") }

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
