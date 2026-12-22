// The spaces' folders on disk that the table of the wiki's stores lacks
// (storeListed: no file lists the space, or its user is gone), read for
// one question: which lists' names no reader may be told (access's
// spaceListNames). Asked of the disk, as the router answers "not there"
// for a store it lacks, which would read as "no lists". Nothing here is
// served to a reader, and nothing is written.

package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// UnlistedSpaces: the made spaces' names among the folders at the wiki's
// top that no store of the table is kept in, A–Z: a space whose file is
// gone. A link or a file there is none. None where the wiki is kept whole
// in one store (its Folders name such a space); an error where the table
// refuses or the top can't be listed, never read as none.
func (st *Store) UnlistedSpaces() ([]string, error) {
	if openStore != nil || st.Layout() != place.SpaceStores {
		return nil, nil
	}
	keys, err := st.storeKeys()
	if err != nil {
		return nil, err
	}
	top, err := os.ReadDir(st.dataDir())
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range top {
		name := e.Name()
		if e.IsDir() && place.IsStoreKey(name) && place.SpaceName(name) && !slices.Contains(keys, storage.StoreKey(name)) {
			names = append(names, name)
		}
	}
	return names, nil
}

// UnlistedFiles: the files of the store key, a space's folder the table
// lacks, held to rules, their rels the store's own (_tasks/lists.json):
// opened by its folder alone, with nothing of it kept in the process
// (never repoOf, which would keep the key). storage.ErrNotExist where no
// folder is there; an error for a key the table has (its store answers,
// through the router), for a link or a file at the folder or on its way,
// and where it can't be looked at: never "not there".
func (st *Store) UnlistedFiles(key storage.StoreKey, rules storage.NameRules) (storage.Files, error) {
	if openStore != nil || st.Layout() != place.SpaceStores || !place.IsStoreKey(string(key)) {
		return nil, fmt.Errorf("%q is no store of its own here", key)
	}
	keys, err := st.storeKeys()
	switch {
	case err != nil:
		return nil, err
	case slices.Contains(keys, key):
		return nil, fmt.Errorf("the store %q is one of the wiki's: it is read through the router", key)
	}
	if err := st.storeWay(key); err != nil {
		return nil, err
	}
	dir := keyDir(st.dataDir(), key)
	there, err := folderThere(dir)
	switch {
	case err != nil:
		return nil, err
	case !there:
		return nil, fmt.Errorf("%s: %w", dir, storage.ErrNotExist)
	}
	s, err := gitstore.Open(dir, rules, gitstore.Options{})
	if err != nil {
		// %v, not %w: a folder gone since is no "nothing there" yet.
		return nil, fmt.Errorf("%s can't be opened: %v", dir, err)
	}
	return s.Files(), nil
}

// PrivateHolders: the users, in the settings or not, with a folder for a
// private space called name (~/<user>/<name>), A–Z; a link or a file
// there, or at the user's folder, is none. An error where ~/ can't be
// listed or a folder in it can't be looked at. Under SpaceStores on disk
// alone (an error else).
func (st *Store) PrivateHolders(name string) ([]string, error) {
	users, ok := place.SpaceStores.UsersFolder()
	if !ok || openStore != nil || st.Layout() != place.SpaceStores {
		return nil, errors.New("the users' folders are on disk under SpaceStores alone")
	}
	entries, err := os.ReadDir(filepath.Join(st.dataDir(), filepath.FromSlash(users)))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() || !place.UserNameRE.MatchString(e.Name()) {
			continue
		}
		there, _, err := st.HoldsPrivate(e.Name(), name)
		if err != nil {
			return nil, err
		}
		if there {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

// HoldsPrivate: user's folder for a private space called name, by the
// names alone, looked at on disk: there; blocked where a link or a file
// lies there or on its way, or no private space can have the name, so
// that none can be. An error where it can't be looked at. Under
// SpaceStores on disk, as PrivateHolders, which lists them.
func (st *Store) HoldsPrivate(user, name string) (there, blocked bool, err error) {
	key, ok := place.SpaceStores.PrivateSpaceFolder(user, name)
	if !ok {
		return false, true, nil
	}
	there, by, err := walkWay(st.dataDir(), storage.StoreKey(key))
	return there, by != "", err
}

// RepoFirstCommits: the first commit of each store's repository on the
// list of those made (.zone/repos), by the store's key ("" where git kept
// no history), whether or not the store is still the wiki's; an error
// where the list can't be read, never read as empty.
func (st *Store) RepoFirstCommits() (map[storage.StoreKey]string, error) {
	list, err := readReposList(st.dataDir())
	if err != nil {
		return nil, err
	}
	out := map[storage.StoreKey]string{}
	for key, r := range list {
		out[storage.StoreKey(key)] = r.Sha
	}
	return out, nil
}
