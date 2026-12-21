// The wiki's folder taken (TakeFolder): its config set, the folder
// checked as the start checks it, and the layout its format file says;
// then the table of its stores read from the folders, judged by the
// registry (scanStores, design-6e section 3). A store listed whose folder
// has no repository is a key that can't be opened (unopenableErr): never
// read as an empty history.

package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// TakeFolder: the wiki's folder cfg names taken by the store: Cfg set,
// the other store's wiki there refused (OtherStoreError) before anything
// is read, and the layout of its stores as its format file says:
// SpaceStores in ReposFormat, with no keys until the settings are in
// effect and scanStores reads them; OneStore in any other format, as
// before. A format file that can't be read is refused, never read as
// one store. With SplitStores (a test's) the one setter of the layout.
func (st *Store) TakeFolder(cfg *Config) error {
	st.Cfg = cfg
	if err := st.OtherStoreError(); err != nil {
		return err
	}
	n, err := st.ReadWikiFormat()
	if err != nil {
		return fmt.Errorf("%s can't be read (%v), so how the wiki's files are kept is unknown: take it back from "+
			"the history (git checkout -- %s)", FormatFileName, err, FormatFileName)
	}
	layout := place.OneStore
	if n == ReposFormat {
		if openStore != nil {
			return fmt.Errorf("the wiki in %s is in format %d, a repository per space, which this build's store "+
				"doesn't keep (it keeps a wiki whole): start the build with the git store on it", cfg.Data, n)
		}
		layout = place.SpaceStores
	}
	st.setLayout(layout, nil, false)
	return nil
}

// scanStores: the table of the wiki's stores read from its folders
// under SpaceStores (storesOnDisk), judged by the settings in effect
// (the registry); nothing under any other layout, whose one store needs
// no scan. It runs once the settings are in effect, as the registry (the
// spaces' files: StartSettings) is read with them, and again after
// anything that makes or ends a store. A failed scan is an error and
// leaves the table as it was: never no stores.
func (st *Store) scanStores() error {
	if st.Layout() != place.SpaceStores {
		return nil
	}
	keys, unopenable, err := st.storesOnDisk(st.Settings())
	if err != nil {
		return err
	}
	st.repos.Lock()
	defer st.repos.Unlock()
	st.repos.keys, st.repos.unopenable = keys, unopenable
	return nil
}

// storesOnDisk: the stores whose folders lie at the wiki's top, in ~/
// and in each ~/<user>/ (one listing each), as section 3 of design-6e
// judges them: a folder listed in s (storeListed) is a key; one listed
// without a repository, git installed, a key that can't be opened (its
// why in unopenable); a repository no one's is logged; anything else is
// no key. An error where a folder can't be listed or looked at, or the
// registry can't be read (registryError): never fewer stores.
func (st *Store) storesOnDisk(s *Settings) ([]storage.StoreKey, map[storage.StoreKey]error, error) {
	if err := registryError(s); err != nil {
		return nil, nil, err
	}
	found, err := storeFolders(st.Cfg.Data)
	if err != nil {
		return nil, nil, err
	}
	var keys []storage.StoreKey
	unopenable := map[storage.StoreKey]error{}
	for _, f := range found {
		dir := filepath.Join(st.Cfg.Data, filepath.FromSlash(place.StoreFolder(f.key)))
		listed, err := storeListed(s, f)
		switch {
		case err != nil:
			return nil, nil, err
		case listed && !f.dir:
			return nil, nil, fmt.Errorf("%s, the folder of the store %q, is no folder: move it away", dir, f.key)
		case !f.dir:
			continue
		}
		git, err := history.HasGitDir(dir)
		switch {
		case err != nil:
			return nil, nil, err
		case listed && !git && st.Cfg.Caps.History:
			unopenable[storage.StoreKey(f.key)] = fmt.Errorf("the store %q has no repository in its folder %s. "+
				"Restore it from a backup, or move the folder away", f.key, dir)
			oplog.Logf("%v", unopenable[storage.StoreKey(f.key)])
		case !listed && git:
			oplog.Logf("%s is a repository of no space or user listed in the settings: no one's, left as it is", dir)
			continue
		case !listed:
			continue
		}
		keys = append(keys, storage.StoreKey(f.key))
	}
	return keys, unopenable, nil
}

// storeFolder: an entry of the wiki's folders whose name is a store's
// key (key), whether it is a folder, and in a user's folder the user's
// name and the entry's (user, name; "" at the wiki's top).
type storeFolder struct {
	key        string
	dir        bool
	user, name string
}

// storeFolders: the entries at the wiki's top (data), in its users'
// folder (UsersFolder: ~/) and in each user's there (PrivateStoresFolder)
// whose names are a store's key under SpaceStores (storeKeyOf), A–Z
// within each listing; an error where any of them can't be listed (a
// users' folder not there: no user's stores).
func storeFolders(data string) ([]storeFolder, error) {
	top, err := os.ReadDir(data)
	if err != nil {
		return nil, err
	}
	found := storeFoldersIn(top, "", "")
	usersFolder, _ := place.SpaceStores.UsersFolder()
	users, err := os.ReadDir(filepath.Join(data, filepath.FromSlash(usersFolder)))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, u := range users {
		folder, ok := place.SpaceStores.PrivateStoresFolder(u.Name())
		if !u.IsDir() || !ok || !place.UserNameRE.MatchString(u.Name()) {
			continue
		}
		entries, err := os.ReadDir(filepath.Join(data, filepath.FromSlash(folder)))
		if err != nil {
			return nil, err
		}
		found = append(found, storeFoldersIn(entries, folder, u.Name())...)
	}
	return found, nil
}

// storeFoldersIn: those of entries, a listing of the folder ("" the
// wiki's top, or the user's PrivateStoresFolder), whose names there are
// a store's key.
func storeFoldersIn(entries []os.DirEntry, folder, user string) []storeFolder {
	var out []storeFolder
	for _, e := range entries {
		key := path.Join(folder, e.Name())
		if storeKeyOf(key) {
			out = append(out, storeFolder{key: key, dir: e.IsDir(), user: user, name: e.Name()})
		}
	}
	return out
}

// storeKeyOf: folder is a store's key under SpaceStores, as place.StoreOf
// reads a rel in it (the one mapping): main, a made space's name, a
// user's space's folder.
func storeKeyOf(folder string) bool {
	key, _, ok := place.StoreOf(place.SpaceStores, path.Join(folder, "x"))
	return ok && key == folder && place.StoreFolder(key) == folder
}

// storeListed: the store of f is listed in s, the registry: main always,
// a made space where the spaces' files keep its file, a user's personal
// space where the user is one of s's, a private space where the user is
// and their file of it is kept. A file kept that can't be read lists its
// space still: who may read it is access's question (no one). An error
// where the book can't say (PrivateUnread: the user's files can't be
// listed): never not listed.
func storeListed(s *Settings, f storeFolder) (bool, error) {
	book := s.Spaces()
	switch {
	case f.user == "":
		return f.key == place.MainSpaceName || book.Space(f.key) != nil, nil
	case s.Users[f.user] == nil:
		return false, nil
	case f.key == place.SpaceStores.UserFolder(f.user), book.PrivateKept(f.user, f.name) != nil:
		return true, nil
	}
	if _, unread := book.PrivateUnread(f.user, path.Join(f.name, "x")); unread {
		return false, fmt.Errorf("the spaces' files of %s can't be listed, so whether %s is a store can't be told: "+
			"make them readable", f.user, f.key)
	}
	return false, nil
}

// registryError: why the registry in s can't judge the stores: no
// settings, the spaces' files not read with them, or their folder that
// can't be listed (people's Unreadable names it: every made space would
// be no one's, so its store none). A space file that can't be read is no
// such reason (storeListed lists its space).
func registryError(s *Settings) error {
	if s == nil || s.Spaces() == nil {
		return errors.New("the spaces' files are not read, so which stores the wiki has can't be told")
	}
	dir := people.StateDirName + "/" + people.SpaceFilesDir
	if slices.Contains(s.Spaces().Unreadable(), dir) {
		return fmt.Errorf("%s can't be listed, so which stores the wiki has can't be told: make it readable", dir)
	}
	return nil
}

// unopenableErr: why the store key can't be opened (scanStores: listed,
// its folder without a repository); nil for any other.
func (st *Store) unopenableErr(key storage.StoreKey) error {
	st.repos.Lock()
	defer st.repos.Unlock()
	return st.repos.unopenable[key]
}
