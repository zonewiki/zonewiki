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
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// TakeFolder: the wiki's folder cfg names taken by the store: Cfg set,
// and the layout of its stores as its files say (folderLayout):
// SpaceStores, its table refusing every read and write until the
// settings are in effect and scanStores reads it (errNotScanned);
// OneStore, as before. Where the folder is refused, its error, and the
// table refuses with it: nothing of a folder taken before stays with
// the new Cfg. With SplitStores (a test's) the one setter of the layout.
// Cfg is set under both tables' locks (pageStore's first), the table
// refusing (errTaking) with gen bumped and the pages opened before
// dropped, in one step: a scan reads the folder and gen together (one of
// the folder before writes nothing), and no reader sees the new folder
// with the old table while its files are read.
func (st *Store) TakeFolder(cfg *Config) error {
	st.pageStore.Lock()
	st.repos.Lock()
	st.Cfg = cfg
	st.repos.refused = errTaking
	st.repos.gen++
	st.repos.Unlock()
	st.dropPagesLocked()
	st.pageStore.Unlock()
	layout, err := st.folderLayout()
	refused := err
	if err == nil && layout == place.SpaceStores {
		refused = errNotScanned
	}
	// found only in a store per space: a test's table set by hand over a
	// folder taken whole (NewIn's) is a test's, as SplitStores' is.
	st.setLayout(layout, nil, false, layout == place.SpaceStores, refused)
	return err
}

// errNotScanned: why a wiki kept in a store per space refuses every read
// and write between TakeFolder and its first scan (scanStores).
var errNotScanned = errors.New("the wiki's stores aren't read yet: they are read from its folders once its settings are in effect")

// errTaking: why the table refuses every read and write while TakeFolder
// reads the folder it takes.
var errTaking = errors.New("the wiki's folder is being taken: its stores aren't told yet")

// folderLayout: the layout of the stores in the wiki's folder: the other
// store's wiki there refused first (OtherStoreError), before anything is
// read; a format cut off in its switch, or format 3 beside the switch's
// archive (FormatCutOffIn), next, so no command takes such a folder and
// its words come before any check that would speak of the .git the
// switch moved away; then its format file: SpaceStores in ReposFormat (refused by a
// build whose store keeps a wiki whole), OneStore in an older format or
// none (a new wiki) where the folder shows no store per space
// (splitWikiError); a format file that can't be read, or a newer
// Zonewiki's format, refused, never read as one store.
func (st *Store) folderLayout() (place.StoreLayout, error) {
	if err := st.OtherStoreError(); err != nil {
		return place.OneStore, err
	}
	if err := FormatCutOffIn(st.Cfg.Data); err != nil {
		return place.OneStore, err
	}
	n, err := st.ReadWikiFormat()
	switch {
	case err != nil:
		return place.OneStore, fmt.Errorf("%s can't be read (%v), so how the wiki's files are kept is unknown: take it "+
			"back from the history or a backup", FormatFileName, err)
	case n > ReposFormat:
		return place.OneStore, fmt.Errorf("the wiki's files are in format %d (%s), which a newer Zonewiki wrote; this one "+
			"(%s) knows format %d and would misread them. Start the newer Zonewiki", n, FormatFileName, Version, ReposFormat)
	case n == ReposFormat && openStore != nil:
		return place.OneStore, fmt.Errorf("the wiki in %s is in format %d, a repository per space, which this build's "+
			"store doesn't keep (it keeps a wiki whole): start the build with the git store on it", st.Cfg.Data, n)
	case n == ReposFormat:
		return place.SpaceStores, nil
	case n == 0:
		return place.OneStore, st.splitWikiError()
	}
	return place.OneStore, nil
}

// splitWikiError: why a folder without a format file isn't taken as one
// store: it holds the users' folder of a store per space (~/) or a
// store's folder with its own repository (main/.git, a space's), as a
// wiki in ReposFormat whose format file went away does. Taken as one
// store, its spaces would read as not there and a start would make one
// repository of them all. An error too where a folder can't be looked at.
func (st *Store) splitWikiError() error {
	if at, err := storeRepoIn(st.Cfg.Data); at != "" || err != nil {
		return formatMissing(st.Cfg.Data, at, err)
	}
	return nil
}

// storeRepoIn: the first entry of the folder data that says it keeps a
// store per space: the users' folder of SpaceStores (~/), or a store's
// folder at its top with its own repository (main/.git, a space's); ""
// where none does. An error, with the entry, where one can't be looked
// at: never read as none.
func storeRepoIn(data string) (string, error) {
	users, _ := place.SpaceStores.UsersFolder()
	if _, err := os.Lstat(filepath.Join(data, filepath.FromSlash(users))); !errors.Is(err, fs.ErrNotExist) {
		return users, err
	}
	top, err := os.ReadDir(data)
	if err != nil {
		return ".", err
	}
	for _, f := range storeFoldersIn(top, "", "") {
		if git, err := history.HasGitDir(filepath.Join(data, filepath.FromSlash(f.key))); git || err != nil {
			return f.key, err
		}
	}
	return "", nil
}

// formatMissing: splitWikiError's words for the folder data whose entry
// at says it keeps a store per space (or couldn't be looked at: err).
func formatMissing(data, at string, err error) error {
	if err != nil {
		return fmt.Errorf("%s has no %s, and %s in it can't be looked at (%v), so whether it is a wiki kept in a "+
			"repository per space can't be told: make it readable", data, FormatFileName, at, err)
	}
	return fmt.Errorf("%s has no %s, but %s in it is a store of a wiki kept in a repository per space: put %s back "+
		"(git log in main/ has it; it says %d) rather than start the wiki as one store", data, FormatFileName, at, FormatFileName, ReposFormat)
}

// StartStores: s put in effect (StartSettings), then the wiki's stores
// read from its folders by them (scanStores), the one way both are done:
// the scan's error, and the folders holding a repository that no space
// or user in s has (noOnes, A–Z within each listing). A start leaves
// those as they are (the scan logs them); an export refuses them, as its
// archive would leave them out.
func (st *Store) StartStores(s *Settings) (noOnes []string, err error) {
	st.StartSettings(s)
	return st.scanStores()
}

// scanStores: the table of the wiki's stores read from its folders
// under SpaceStores (storesOnDisk), judged by the settings in effect
// (the registry), and the folders of repositories no one's (noOnes);
// nothing under any other layout, whose one store needs no scan. It runs once the settings are in effect, as the registry (the
// spaces' files: StartSettings) is read with them, and again after
// anything that makes or ends a store. A first scan that fails leaves
// the table refusing, with its why; a later one leaves the table as it
// was: never no stores. A table changed drops the pages opened on the
// one before (a store become unopenable reads and lands no more); a
// scan the folder was taken again during (gen) writes nothing.
func (st *Store) scanStores() (noOnes []string, err error) {
	gen, data := st.scanBegins()
	if data == "" {
		return nil, nil
	}
	keys, unopenable, noOnes, err := st.storesOnDisk(data, st.Settings())
	if err := st.scanPut(gen, keys, unopenable, err); err != nil {
		return nil, err
	}
	return noOnes, nil
}

// rescanStores: the wiki's stores read again from its folders by the
// settings now in effect (scanStores), after every change of them
// (tookSettings: a command from outside, a hand edit, a space ended, a
// user removed). A scan that fails is said in the log and the table
// kept as it was (scanPut): never no stores.
func (st *Store) rescanStores() {
	if _, err := st.scanStores(); err != nil {
		oplog.Logf("the wiki's stores can't be read again by the settings now in effect (%v): their table is kept as it was", err)
	}
}

// scanBegins: the table's gen and the folder a scan reads, together;
// "" where the layout needs no scan (not SpaceStores).
func (st *Store) scanBegins() (gen uint64, data string) {
	st.repos.Lock()
	defer st.repos.Unlock()
	if st.repos.layout != place.SpaceStores {
		return 0, ""
	}
	return st.repos.gen, st.Cfg.Data
}

// scanPut: what a scan begun at gen read (keys, unopenable; or its
// error, failed) put in the table, by scanStores' rules: nothing where
// the table changed since (gen); a failure kept as the why of a table
// that refuses, any other left as it was; the scan's error, or why it
// put nothing.
func (st *Store) scanPut(gen uint64, keys []storage.StoreKey, unopenable map[storage.StoreKey]error, failed error) error {
	err := failed
	st.pageStore.Lock()
	defer st.pageStore.Unlock()
	st.repos.Lock()
	changed := false
	switch {
	case st.repos.gen != gen:
		err = errors.New("the table of the wiki's stores changed while they were read (the folder taken again, " +
			"or a store found without its repository): what was read is put nowhere")
	case err != nil && st.repos.refused != nil:
		st.repos.refused = err
	case err == nil:
		changed = st.repos.refused != nil || !slices.Equal(keys, st.repos.keys) || !sameKeys(unopenable, st.repos.unopenable)
		st.repos.keys, st.repos.unopenable, st.repos.refused = keys, unopenable, nil
	}
	st.repos.Unlock()
	if changed {
		st.dropPagesLocked()
	}
	return err
}

// sameKeys: a and b name the same keys.
func sameKeys(a, b map[storage.StoreKey]error) bool {
	return maps.EqualFunc(a, b, func(x, y error) bool { return (x == nil) == (y == nil) })
}

// storesOnDisk: the stores whose folders lie at the wiki's top, in ~/
// and in each ~/<user>/ (one listing each), as section 3 of design-6e
// judges them: a folder listed in s (storeListed) is a key; one listed
// without a repository, git installed, a key that can't be opened (its
// why in unopenable); a repository no one's is logged, its folder in
// noOnes; anything else is no key. An error where a folder can't be listed or looked at, or the
// registry can't be read (registryError): never fewer stores.
func (st *Store) storesOnDisk(data string, s *Settings) (keys []storage.StoreKey, unopenable map[storage.StoreKey]error, noOnes []string, err error) {
	if err := registryError(s); err != nil {
		return nil, nil, nil, err
	}
	found, err := storeFolders(data)
	if err != nil {
		return nil, nil, nil, err
	}
	unopenable = map[storage.StoreKey]error{}
	for _, f := range found {
		dir := filepath.Join(data, filepath.FromSlash(place.StoreFolder(f.key)))
		if f.userNoFolder {
			keys = append(keys, userNoFolder(s, f, dir, unopenable)...)
			continue
		}
		key, noOne, err := st.storeOnDisk(s, f, dir, unopenable)
		switch {
		case err != nil:
			return nil, nil, nil, err
		case key:
			keys = append(keys, storage.StoreKey(f.key))
		case noOne:
			noOnes = append(noOnes, f.key)
		}
	}
	return keys, unopenable, noOnes, nil
}

// storeOnDisk: f, at dir, is a key (storesOnDisk's rules), its why in
// unopenable where it can't be opened, or a repository no one's (noOne);
// an error where it can't be told.
func (st *Store) storeOnDisk(s *Settings, f storeFolder, dir string, unopenable map[storage.StoreKey]error) (key, noOne bool, err error) {
	listed, err := storeListed(s, f)
	switch {
	case err != nil:
		return false, false, err
	case listed && !f.dir:
		return false, false, fmt.Errorf("%s, the folder of the store %q, is no folder: move it away", dir, f.key)
	case !f.dir:
		return false, false, nil
	}
	git, err := history.HasGitDir(dir)
	switch {
	case err != nil:
		return false, false, err
	case listed && !git && st.Cfg.Caps.History:
		unopenable[storage.StoreKey(f.key)] = noRepositoryErr(storage.StoreKey(f.key), dir)
		oplog.Logf("%v", unopenable[storage.StoreKey(f.key)])
	case !listed && git:
		oplog.Logf("%s is a repository of no space or user listed in the settings: no one's, left as it is", dir)
	}
	return listed, !listed && git, nil
}

// storeFolder: an entry of the wiki's folders whose name is a store's
// key (key), whether it is a folder, and in a user's folder the user's
// name and the entry's (user, name; "" at the wiki's top).
type storeFolder struct {
	key          string
	dir          bool
	user, name   string
	userNoFolder bool // the user's folder itself is no folder (a link, a file): key their personal space's
}

// storeFolders: the entries at the wiki's top (data), in its users'
// folder (UsersFolder: ~/) and in each user's there (PrivateStoresFolder)
// whose names are a store's key under SpaceStores (place.IsStoreKey), A–Z
// within each listing, and a user's there that is no folder (a link, a
// file: userNoFolder); an error where any of them can't be listed (a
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
		switch {
		case !ok || !place.UserNameRE.MatchString(u.Name()):
			if low := strings.ToLower(u.Name()); low != u.Name() && place.UserNameRE.MatchString(low) {
				oplog.Logf("%s differs from a user's folder (%s) in case alone: no store's, left as it is",
					path.Join(usersFolder, u.Name()), path.Join(usersFolder, low))
			}
			continue
		case !u.IsDir():
			found = append(found, storeFolder{key: place.SpaceStores.UserFolder(u.Name()), user: u.Name(), userNoFolder: true})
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
		if place.IsStoreKey(key) {
			out = append(out, storeFolder{key: key, dir: e.IsDir(), user: user, name: e.Name()})
		} else if low := strings.ToLower(e.Name()); low != e.Name() && place.IsStoreKey(path.Join(folder, low)) {
			oplog.Logf("%s differs from a store's folder (%s) in case alone: no store's, left as it is", key, path.Join(folder, low))
		}
	}
	return out
}

// userNoFolder: the keys of f's user, whose folder (dir's parent) is no
// folder: their personal space's and their private spaces' that s lists,
// each unopenable with why; none, logged, for a user s doesn't list.
func userNoFolder(s *Settings, f storeFolder, dir string, unopenable map[storage.StoreKey]error) []storage.StoreKey {
	folder := filepath.Dir(dir)
	if s.Users[f.user] == nil {
		oplog.Logf("%s is no folder, and of no user listed in the settings: left as it is", folder)
		return nil
	}
	keys := []storage.StoreKey{storage.StoreKey(f.key)}
	for _, name := range s.Spaces().PrivateNames(f.user) {
		if k, ok := place.SpaceStores.PrivateSpaceFolder(f.user, name); ok {
			keys = append(keys, storage.StoreKey(k))
		}
	}
	for _, k := range keys {
		unopenable[k] = fmt.Errorf("the store %q can't be opened: %s, the folder of %s's stores, is no folder "+
			"(a link or a file). Put the folder back", k, folder, f.user)
		oplog.Logf("%v", unopenable[k])
	}
	return keys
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

// noRepositoryErr: why the store key, listed, can't be opened: its
// folder dir has no repository.
func noRepositoryErr(key storage.StoreKey, dir string) error {
	return fmt.Errorf("the store %q has no repository in its folder %s. "+
		"Restore it from a backup, or move the folder away", key, dir)
}

// unopenableErr: why the store key can't be opened (scanStores: listed,
// its folder without a repository); nil for any other.
func (st *Store) unopenableErr(key storage.StoreKey) error {
	st.repos.Lock()
	defer st.repos.Unlock()
	return st.repos.unopenable[key]
}
