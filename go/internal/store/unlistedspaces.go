// The spaces' folders on disk that the table of the wiki's stores lacks
// (storeListed: no file lists the space, or its user is gone), read for
// two questions: which names are a space's all the same (access's
// storeOrSpace), and whether such a folder holds tasks (leftOutTasks); and
// whether a space has its folder (SpaceFolderThere). Asked of the disk, as
// the router answers "not there" for a store it lacks. Nothing here is
// served to a reader, and nothing is written.

package store

import (
	"context"
	"fmt"
	"os"
	"slices"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// UnlistedSpaces: the made spaces' names among the folders at the wiki's
// top that no store of the table is kept in, A–Z: a space whose file is
// gone, a closed one, one whose folder somebody else made (answeringKeys). A link or a file there is none. Where one store that is no
// folder keeps the wiki (openStore), whose table lists no space, every
// made space's folder that holds something in it, one whose file is gone
// among them. An error where the table refuses or the top can't be listed, never read
// as none.
func (st *Store) UnlistedSpaces() ([]string, error) {
	if openStore != nil {
		return st.spacesInStore()
	}
	keys, err := st.answeringKeys()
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

// answeringKeys: the table's keys the router asks with the others
// (listedStores): no closed one, nor one whose folder somebody else made
// (noRepositoryFound), a key of the table that the wiki's top is listed
// without: its name is a space's all the same.
func (st *Store) answeringKeys() ([]storage.StoreKey, error) {
	ls, err := st.listedStores()
	if err != nil {
		return nil, err
	}
	var keys []storage.StoreKey
	for _, l := range ls {
		if !l.Closed {
			keys = append(keys, l.Key)
		}
	}
	return keys, nil
}

// SpaceFolderThere: the made space name has its folder: one of exactly that
// name at the wiki's top, whatever is in it and whether the table lists it
// (no link, no file), or, where one store that is no folder keeps the wiki
// (openStore), one that holds something in it. An error where the top can't
// be listed, never read as none.
func (st *Store) SpaceFolderThere(name string) (bool, error) {
	if openStore != nil {
		names, err := st.spacesInStore()
		return slices.Contains(names, name), err
	}
	top, err := os.ReadDir(st.dataDir())
	return err == nil && slices.ContainsFunc(top, func(e os.DirEntry) bool { return e.IsDir() && e.Name() == name }), err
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
	if openStore != nil || !place.IsStoreKey(string(key)) {
		return nil, fmt.Errorf("%q is no store of its own here", key)
	}
	keys, err := st.answeringKeys()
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
