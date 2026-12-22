// The spaces' folders on disk that the table of the wiki's stores lacks
// (storeListed: no file lists the space, or its user is gone), read for
// one question: which lists' names no reader may be told (access's
// spaceListNames). Asked of the disk, as the router answers "not there"
// for a store it lacks, which would read as "no lists". Nothing here is
// served to a reader, and nothing is written.

package store

import (
	"context"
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
// gone. A link or a file there is none. Where one store that is no
// folder keeps the wiki (openStore), whose table lists no space, every
// made space's folder that holds something in it, one whose file is gone
// among them. None under a layout that keeps no space at the top; an
// error where the table refuses or the top can't be listed, never read
// as none.
func (st *Store) UnlistedSpaces() ([]string, error) {
	if st.Layout() != place.SpaceStores {
		return nil, nil
	}
	if openStore != nil {
		return st.spacesInStore()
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

// spacesInStore: the made spaces' names among the folders at the top of
// the store openStore names, A–Z.
func (st *Store) spacesInStore() ([]string, error) {
	s, done, err := st.openedStore()
	if err != nil || s == nil {
		return nil, err
	}
	defer done()
	folders, err := s.Folders(context.Background(), "")
	if err != nil {
		return nil, err
	}
	names := slices.DeleteFunc(folders, func(name string) bool { return !place.IsStoreKey(name) || !place.SpaceName(name) })
	slices.Sort(names)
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
// private space (~/<user>/<name>), by its name, A–Z; a link or a file
// there, or at the user's folder, is none. An error where ~/ or a user's
// folder in it can't be listed. Under SpaceStores on disk alone (an error
// else).
func (st *Store) PrivateHolders() (map[string][]string, error) {
	users, ok := place.SpaceStores.UsersFolder()
	if !ok || openStore != nil || st.Layout() != place.SpaceStores {
		return nil, errors.New("the users' folders are on disk under SpaceStores alone")
	}
	top := filepath.Join(st.dataDir(), filepath.FromSlash(users))
	entries, err := os.ReadDir(top)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	out := map[string][]string{}
	for _, e := range entries {
		user := e.Name()
		if !e.IsDir() || !place.UserNameRE.MatchString(user) {
			continue
		}
		spaces, err := os.ReadDir(filepath.Join(top, user))
		if err != nil {
			return nil, err
		}
		for _, sp := range spaces {
			if _, ok := place.SpaceStores.PrivateSpaceFolder(user, sp.Name()); ok && sp.IsDir() {
				out[sp.Name()] = append(out[sp.Name()], user)
			}
		}
	}
	return out, nil
}
