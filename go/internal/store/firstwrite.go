// A store's repository made on its first write (design-6e section 4):
// a landing whose rels lie in a store the table lacks makes it where the
// registry lists it (storesMadeFor), in a temp folder under .zone/tmp
// through MakeSpaceRepo, put on the list of the repositories Zonewiki made
// (.zone/repos), renamed into place, its parent synced, then the key into
// the table (makeStore; a stop between is finishTemps' to finish); a folder already at the place is judged
// as the scan judges it (storeOnDisk), never renamed over. A key the
// registry doesn't list keeps the refusal (storage.ErrBadName).

package store

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"syscall"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// stepMakeStore: a store's repository made in .zone/tmp on its first
// write, not yet listed (makeStore): a test's stop there (Steps) leaves
// no line and no folder at the place.
const stepMakeStore Step = "make-store"

// stepListStore: a store's repository on the list, not yet renamed into
// place (moveIn): what a stop there leaves the next start finishes
// (finishTemp).
const stepListStore Step = "list-store"

// stepSyncStore: a store's repository made on its first write renamed
// into place, its folders not yet synced and its key not in the table
// (moveIn): a test's stop or the fault point there leaves the folder
// at the place, which the next write takes as the scan would.
const stepSyncStore Step = "sync-store"

// firstWriteStores: the stores l's rels (its Writes', Expects', Paths'
// and Also's) lie in that the table lacks made (storesMadeFor), before
// its co-writers are read and it is routed (landWrites; one: only where
// they lie in one store) or cut by its stores (LandSequence); a landing
// whose files on disk (Paths) lie in a listed store not made yet refused
// first (pathsUnmade), nothing made; nothing more for a landing
// LandWrites answers for itself (files on disk alone, a path outside the
// wiki).
func (st *Store) firstWriteStores(l Landing, one bool) error {
	also, err := st.pathRels(l.Message, append(slices.Clip(l.Paths), l.Also...))
	if err != nil {
		return nil
	}
	if err := st.pathsUnmade(l.Message, also[:len(l.Paths)]); err != nil || !l.places() {
		return err
	}
	return st.storesMadeFor(l, storage.Landing{Writes: l.Writes, Expect: l.Expect, Also: also}, one)
}

// pathsUnmade: why a landing with message is refused whose files on disk
// (their rels) lie in a store the table lacks that the registry lists:
// they were written in its folder before the landing was handed over,
// where the repository made on a first write can't go (makeStore never
// renames over a folder), so the space's first write is a page's; nil
// where they lie in no such store (one not listed keeps its refusal). An
// error where the registry can't judge.
func (st *Store) pathsUnmade(message string, rels []string) error {
	missing := st.storesMissing(storage.Landing{Also: rels}, false)
	if len(missing) == 0 {
		return nil
	}
	s := st.Settings()
	if err := registryError(s); err != nil {
		return err
	}
	for _, key := range missing {
		if listed, err := storeListed(s, storeFolderOf(key, true)); err != nil || listed {
			return cmp.Or(err, fmt.Errorf("commit %q: the repository of %s isn't made yet, so files written in its folder "+
				"don't land there: write a page there first; nothing landed", message, key))
		}
	}
	return nil
}

// storesMadeFor: the stores the rels of sl (l as the store is handed it)
// lie in that the table lacks (storesMissing), each made (makeStore)
// where every one of them is listed in the registry (storeListed); else
// none, and the landing is refused as before. An error where the
// registry can't judge (registryError, storeListed) or a store can't be
// made: never read as not listed. None is made at a key an open space's
// deletion names (spaceNamed), nor for a landing across stores one of which
// keeps no history (acrossKeepsHistory).
func (st *Store) storesMadeFor(l Landing, sl storage.Landing, one bool) error {
	missing := st.storesMissing(sl, one)
	if len(missing) == 0 {
		return nil
	}
	s := st.Settings()
	if err := registryError(s); err != nil {
		return err
	}
	for _, key := range missing {
		listed, err := storeListed(s, storeFolderOf(key, true))
		if err != nil || !listed {
			return err
		}
	}
	if err := st.spaceNamed(missing); err != nil {
		return err
	}
	if err := st.acrossKeepsHistory(sl); err != nil {
		return err
	}
	for _, key := range missing {
		if err := st.makeStore(key, repoByWrite, l); err != nil {
			return err
		}
	}
	return nil
}

// acrossKeepsHistory: the refusal of a landing whose rels (sl) lie in
// more than one store where one of them keeps no history
// (SequenceHistoryRefused), asked before a store is made for it, as
// beginSequence would refuse it after; nil for one in a single store.
func (st *Store) acrossKeepsHistory(sl storage.Landing) error {
	var keys []storage.StoreKey
	for _, rel := range landingRels(sl) {
		if key, _, ok := st.StoreOf(rel); ok && !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	if len(keys) < 2 {
		return nil
	}
	for _, key := range keys {
		if err := st.SequenceHistoryRefused(key); err != nil {
			return err
		}
	}
	return nil
}

// madeOnFirstWrite: the store key, which the table lacks, is one a
// landing's first write in it makes (storesMadeFor): the table the
// wiki's folders give, and the registry lists it. An error where the
// registry can't judge.
func (st *Store) madeOnFirstWrite(key storage.StoreKey) (bool, error) {
	st.repos.Lock()
	table := st.repos.refused == nil && st.repos.found
	st.repos.Unlock()
	if !table {
		return false, nil
	}
	s := st.Settings()
	if err := registryError(s); err != nil {
		return false, err
	}
	return storeListed(s, storeFolderOf(key, true))
}

// unmadePath: the folder of the store key, which the table lacks, where
// its first write makes it (madeOnFirstWrite) and nothing is at its place
// yet: the wiki's folder resolved, then each part of the store's folder
// below it judged by an lstat (unmadeWay). The pages' router's PagePath
// gives a page's file there (router.Unmade), so the name of the first
// page of a space or a home passes the gate before anything is made; it
// makes nothing, and takes repos's lock only inside madeOnFirstWrite.
// storage.ErrNotExist where the registry doesn't list it or the table
// isn't the folders'; an error, never the folder, where the registry
// can't judge or something is on the way or at the place (unmadeSaid
// logs it).
func (st *Store) unmadePath(key storage.StoreKey) (string, error) {
	listed, err := st.madeOnFirstWrite(key)
	switch {
	case err != nil:
		scope := storeFolderOf(key, true).user
		if registryError(st.Settings()) != nil {
			scope = ""
		}
		st.unmadeSaid(key, err, &scope)
		return "", err
	case !listed:
		st.unmadeSaid(key, nil, nil)
		return "", fmt.Errorf("the store %q isn't listed: %w", key, storage.ErrNotExist)
	}
	root, err := st.unmadeWay(key)
	st.unmadeSaid(key, err, nil)
	return root, err
}

// unmadeWay: the folder of the store key below the wiki's folder (its
// links resolved, as a made git store's root is: gitstore.Open), each
// part of the way judged by an lstat (gitstore.WayTo): the folder where
// a part isn't there; an error where a part is a link or a file (a file's wraps
// syscall.ENOTDIR, a link's doesn't, as storeWay's), the last part is
// there already (a folder Zonewiki didn't make, or a make a stop cut off,
// which the start's scan finishes), or a part can't be looked at.
func (st *Store) unmadeWay(key storage.StoreKey) (string, error) {
	data, err := filepath.Abs(st.dataDir())
	if err == nil {
		data, err = filepath.EvalSymlinks(data)
	}
	if err != nil {
		// %v, not %w: a folder gone is no "nothing there" (unmadeRead).
		return "", fmt.Errorf("the wiki's folder can't be looked at, so the store %q can't be made: %v", key, err)
	}
	folder := filepath.Join(data, filepath.FromSlash(place.StoreFolder(string(key))))
	there, blocked, link, err := gitstore.WayTo(data, place.StoreFolder(string(key)))
	switch {
	case err != nil:
		return "", fmt.Errorf("the store %q isn't made, and its way can't be looked at: %w", key, err)
	case link:
		return "", fmt.Errorf("the store %q isn't made, and %s on its way is no folder but a link: move it away", key, blocked)
	case blocked != "":
		return "", fmt.Errorf("the store %q isn't made, and %s on its way is no folder but a file: move it away: %w",
			key, blocked, syscall.ENOTDIR)
	case there:
		return "", fmt.Errorf("the store %q isn't made, but %s is there: move it away, or start Zonewiki "+
			"again where a first write was cut off", key, folder)
	}
	return folder, nil
}

// storeWay: nil where the way to the store key's folder below the wiki's
// folder (Cfg.Data, a link itself or not) has no link or file on it, its
// parts there or not (one not there is unmadeWay's question, or the
// store's open's); an error where one has (no store is read through a
// link: the way a git store judges below its root, judged above it by
// gitstore.WayTo), or a part can't be looked at; never
// storage.ErrNotExist. A file's wraps syscall.ENOTDIR, as a file on a
// page's way below the root does (no page can be there:
// storage.NoPageFile); a link's doesn't: what it leads to may hold the
// pages. nil for "", a wiki kept whole (Data itself is resolved: config).
// It follows nothing.
func (st *Store) storeWay(key storage.StoreKey) error {
	if key == "" {
		return nil
	}
	_, blocked, link, err := gitstore.WayTo(st.dataDir(), place.StoreFolder(string(key)))
	switch {
	case err != nil:
		// %v, not %w: a part that can't be looked at is no "nothing there".
		return fmt.Errorf("the way to the store %q can't be looked at: %v", key, err)
	case link:
		return fmt.Errorf("%s is a link, no folder: Zonewiki reads no store through a link", blocked)
	case blocked != "":
		return fmt.Errorf("%s is a file, no folder: %w", blocked, syscall.ENOTDIR)
	}
	return nil
}

// unmadeSaid: err, why unmadePath refused the store key, logged where it
// differs from the last one logged in its slot (once per cause, not per
// request). A registry's error comes before the listing, so for any key
// a request names: its slot is its scope, not the key, "" where the
// spaces' files can't judge any store, the user where only theirs can't
// be listed (registryError, storeListed), so the slots stay as few as
// the users. A way's or a place's error, which only listed keys reach,
// is kept by key (registry nil). A nil forgets the key's slot and the
// scopes the registry has just answered for, "" and the key's user, so
// the same cause after a fix is logged anew.
func (st *Store) unmadeSaid(key storage.StoreKey, err error, registry *string) {
	said := &st.unmadeLog
	said.Lock()
	defer said.Unlock()
	if err == nil {
		delete(said.last, key)
		delete(said.registry, "")
		delete(said.registry, storage.StoreKey(storeFolderOf(key, true).user))
		return
	}
	slots, slot := &said.last, key
	if registry != nil {
		slots, slot = &said.registry, storage.StoreKey(*registry)
	}
	if (*slots)[slot] == err.Error() {
		return
	}
	if *slots == nil {
		*slots = map[storage.StoreKey]string{}
	}
	(*slots)[slot] = err.Error()
	oplog.Logf("a page's name in the store %q not made yet is refused: %v", key, err)
}

// storesMissing: the stores the rels of sl lie in that the table lacks,
// under a table the wiki's folders give (TakeFolder: found);
// none where a rel lies in no store's folder, or, one, where the rels lie
// in more than one store.
func (st *Store) storesMissing(sl storage.Landing, one bool) []storage.StoreKey {
	st.repos.Lock()
	table := st.repos.refused == nil && st.repos.found
	have := slices.Clone(st.repos.keys)
	st.repos.Unlock()
	if !table {
		return nil
	}
	var all, missing []storage.StoreKey
	for _, rel := range landingRels(sl) {
		key, _, ok := st.StoreOf(rel)
		switch {
		case !ok:
			return nil
		case !slices.Contains(all, key):
			all = append(all, key)
			if !slices.Contains(have, key) {
				missing = append(missing, key)
			}
		}
	}
	if one && len(all) > 1 {
		return nil
	}
	return missing
}

// landingRels: the rels of sl that say its store, as router.For reads
// them: each write's and where it moves from, each Expect's, Also.
func landingRels(sl storage.Landing) []string {
	var rels []string
	for _, w := range sl.Writes {
		rels = append(rels, w.Rel)
		if w.From != "" {
			rels = append(rels, w.From)
		}
	}
	for _, e := range sl.Expect {
		rels = append(rels, e.Rel)
	}
	return append(rels, sl.Also...)
}

// storeFolderOf: the storeFolder of the store key in a store per space, as
// storeFolders lists it (in a user's folder, PrivateStoresFolder, the
// user's name and the entry's), a folder or not (dir).
func storeFolderOf(key storage.StoreKey, dir bool) storeFolder {
	f := storeFolder{key: string(key), dir: dir}
	parent := path.Dir(f.key)
	if folder, ok := place.PrivateStoresFolder(path.Base(parent)); ok && folder == parent {
		f.user, f.name = path.Base(parent), path.Base(f.key)
	}
	return f
}

// makeStore: the store key, listed, made and into the table, under its
// repository's making lock (one make of a key at a time; another's done
// meanwhile is kept): a folder at its place judged as the scan judges it
// (storeThere), never renamed over; one on the list of those Zonewiki made
// whose folder isn't there never made anew, but a key that can't be opened
// (goneRepoErr), as a scan finds it; else its repository made in a temp
// folder (storeMadeIn), listed and put in place, how it came by how
// (placeMade), and the key into the table (keyMade). Listed before it is
// in place, so a scan in between finds the key gone, until keyMade.
func (st *Store) makeStore(key storage.StoreKey, how string, l Landing) error {
	r := st.repoOf(key)
	r.making.Lock()
	defer r.making.Unlock()
	if keys, err := st.storeKeys(); err != nil || slices.Contains(keys, key) {
		return err
	}
	dir := r.dir()
	if info, err := os.Lstat(dir); err == nil {
		return st.storeThere(key, dir, info.IsDir())
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if _, listed, err := st.RepoFirstCommit(key); err != nil {
		return err
	} else if listed { // made before, its folder gone since the last scan
		return st.keyMade(key, goneRepoErr(key, dir))
	}
	tmp, m, err := st.storeMadeIn(key, how, l)
	if err != nil {
		return err
	}
	if err := st.placeMade(m, tmp, l); err != nil {
		return err
	}
	if err := st.keyMade(key, nil); err != nil {
		return err
	}
	if st.Cfg.Caps.History {
		r.noteSetUp()
	}
	oplog.Logf("made the store %q at %s on its first write", key, dir)
	return nil
}

// storeMadeIn: the store key's repository made in a new temp folder tmp in
// .zone/tmp (storeTempRepo; refused where that is no folder, a symlink
// too: storeTempsThere), by Zonewiki now (MakeSpaceRepo: the folder alone
// without git), then its line of the list, m, how it came by how, beside
// it (markStoreTemp), then the test's stop asked (stepMakeStore). Where
// it fails, tmp is removed.
func (st *Store) storeMadeIn(key storage.StoreKey, how string, l Landing) (tmp string, m RepoMade, err error) {
	root := st.StatePath("tmp")
	if _, err := storeTempsThere(root); err != nil {
		return "", m, err
	}
	if err := os.MkdirAll(root, 0o777); err != nil {
		return "", m, err
	}
	if tmp, err = os.MkdirTemp(root, storeTempPrefix+"*"); err != nil {
		return "", m, err
	}
	made := filepath.Join(tmp, storeTempRepo)
	run := SpaceRepoRun{Sync: st.Cfg.Sync}
	if st.Cfg.Caps.History {
		run.Git = func(env []string, args ...string) GitResult {
			return gitrepo.Repo{Dir: made, Env: env, Sync: st.Cfg.Sync}.Run(context.Background(), gitrepo.Call{Timeout: history.GitTimeout}, args...)
		}
	}
	m = RepoMade{Key: string(key), How: how}
	m.Sha, err = MakeSpaceRepo(made, m.Key, time.Now().Unix(), run)
	if err == nil {
		err = st.markStoreTemp(tmp, m)
	}
	if err == nil {
		err = st.landStep(stepMakeStore, l)
	}
	if err != nil {
		_ = dropStoreTemp(tmp) // on no list: the next start clears what is left
	}
	return tmp, m, err
}

// placeMade: the store m made in tmp put in place (putInPlace) under the
// settings lock shared (ShareSettings: a settings command, a format or an
// adopt holds it exclusively meanwhile), once asked under it whether the
// settings list the key still (storeUnlisted) and no adopt's switch holds
// it (AdoptSwitchKey: its folder may lie in the archive, its repository
// not yet in place), as every maker of a space asks (design-8 S6, F2).
func (st *Store) placeMade(m RepoMade, tmp string, l Landing) error {
	unlock, err := st.ShareSettings()
	if err == nil {
		defer unlock()
		err = st.storeUnlisted(storage.StoreKey(m.Key))
	}
	if err == nil {
		var cut string
		if cut, err = st.AdoptSwitchKey(); err == nil && cut == m.Key {
			err = fmt.Errorf("the store %q can't be made: an adopt of it was cut off in its switch (zonewiki space adopt %s finishes it)", m.Key, m.Key)
		}
	}
	if err != nil {
		_ = dropStoreTemp(tmp) // on no list: the next start clears what is left
		return err
	}
	return st.putInPlace(m, tmp, l)
}

// The entries of a first write's temp folder: the repository, until it is
// renamed out, and its line of the list (markStoreTemp).
const (
	storeTempRepo = "store"
	storeTempLine = "key"
)

// markStoreTemp: the repository in the temp folder tmp synced whole
// (Config.Sync: what git init wrote isn't yet), then its line m written
// beside it, so that a temp folder with a line holds it whole, then tmp's
// own name synced: no line on the list outlives the folder it names.
func (st *Store) markStoreTemp(tmp string, m RepoMade) error {
	if st.Cfg.Sync {
		if err := atomicfile.SyncTree(filepath.Join(tmp, storeTempRepo)); err != nil {
			return fmt.Errorf("the store %q can't be made: its new repository not synced: %w", m.Key, err)
		}
	}
	if err := atomicfile.WriteDurable(filepath.Join(tmp, storeTempLine), m.line(), 0o600); err != nil || !st.Cfg.Sync {
		return err
	}
	return atomicfile.SyncDirs(st.Cfg.Data, tmp)
}

// dropStoreTemp: the temp folder tmp of a first write removed, its line
// first, so that one cut off half removed is never put in place.
func dropStoreTemp(tmp string) error {
	if err := os.Remove(filepath.Join(tmp, storeTempLine)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.RemoveAll(tmp)
}

// putInPlace: the store m made in the temp folder tmp (storeMadeIn) put on
// the list of the repositories Zonewiki made (listNewRepo), then renamed
// to its place (moveListed), then tmp removed. Refused where the place
// holds an entry or the key is on the list. The caller holds the settings
// lock, shared or not. tmp stays only where its line couldn't be taken
// off the list again: the next start finishes it (finishTemp).
func (st *Store) putInPlace(m RepoMade, tmp string, l Landing) error {
	tried, err := false, st.placeFree(m)
	if err == nil {
		tried, err = listNewRepo(st.Cfg.Data, m)
	}
	settled := true
	switch {
	case err == nil:
		_, settled, err = st.moveListed(m, tmp, l)
	case tried: // a write that failed may have put the line there
		if uerr := unlistRepo(st.Cfg.Data, m); uerr != nil {
			settled, err = false, errors.Join(err, uerr)
		}
	}
	if settled {
		_ = dropStoreTemp(tmp) // in place, or on no list: the next start clears what is left
	}
	return err
}

// moveListed: moveIn of m, on the list by its own line, that line taken
// off again where the rename didn't happen; settled where it is in place
// (placed) or off the list, so that tmp isn't needed any more, whatever
// err says.
func (st *Store) moveListed(m RepoMade, tmp string, l Landing) (placed, settled bool, err error) {
	if placed, err = st.moveIn(m, tmp, l); placed {
		return true, true, err
	}
	if uerr := unlistRepo(st.Cfg.Data, m); uerr != nil {
		return false, false, errors.Join(err, uerr)
	}
	return false, true, err
}

// moveIn: the repository in the temp folder tmp renamed to m's place, the
// user's folder made where needed, never through a link on the way
// (storeWay) nor over an entry there (placeFree;
// os.Rename itself replaces an empty folder at most, and unlike renameNew
// works on every file system), then synced up to the wiki's folder
// (Config.Sync), the test's stop asked before each (stepListStore,
// stepSyncStore); placed once the rename is done, whatever follows.
func (st *Store) moveIn(m RepoMade, tmp string, l Landing) (placed bool, err error) {
	if err := st.landStep(stepListStore, l); err != nil {
		return false, err
	}
	if err := st.storeWay(storage.StoreKey(m.Key)); err != nil {
		return false, err
	}
	dir := keyDir(st.Cfg.Data, storage.StoreKey(m.Key))
	if err := os.MkdirAll(filepath.Dir(dir), 0o777); err != nil {
		return false, err
	}
	if err := st.placeFree(m); err != nil {
		return false, err
	}
	if err := os.Rename(filepath.Join(tmp, storeTempRepo), dir); err != nil {
		return false, err
	}
	if err := st.landStep(stepSyncStore, l); err != nil || !st.Cfg.Sync {
		return true, err
	}
	return true, atomicfile.SyncDirs(st.Cfg.Data, dir)
}

// placeFree: nil where nothing is at the place of m's store.
func (st *Store) placeFree(m RepoMade) error {
	dir := keyDir(st.Cfg.Data, storage.StoreKey(m.Key))
	if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the store %q can't be made: %s came while it was made (%v); nothing renamed over it", m.Key, dir, err)
	}
	return nil
}

// storeUnlisted: nil where the settings in effect now list the store key
// (storeListed); else why it can't be made: a space or user removed while
// it was made, or the registry that can't tell (registryError).
func (st *Store) storeUnlisted(key storage.StoreKey) error {
	s := st.Settings()
	if err := registryError(s); err != nil {
		return err
	}
	listed, err := storeListed(s, storeFolderOf(key, true))
	if err == nil && !listed {
		err = fmt.Errorf("the store %q can't be made: no space or user lists it any more", key)
	}
	return err
}

// storeThere: the store key's place dir holds an entry already (a
// folder: dir), judged as the scan judges it (storeOnDisk): a key, one
// that can't be opened where it is a folder without a repository and
// git is installed (keyMade with why); an error where it is no folder,
// or no key: a repository not on the list of those Zonewiki made
// (foreignRepoErr), or a list that can't be read. Nothing at dir is
// renamed over or changed, and no git runs in another's repository.
func (st *Store) storeThere(key storage.StoreKey, dir string, isDir bool) error {
	made, err := readReposList(st.Cfg.Data)
	if err != nil {
		return err
	}
	unopenable := map[storage.StoreKey]error{}
	at := scanStart{history: st.Cfg.Caps.History}
	isKey, noOne, err := at.storeOnDisk(st.Settings(), made, storeFolderOf(key, isDir), dir, unopenable)
	switch {
	case err != nil:
		return err
	case noOne:
		return foreignRepoErr(string(key), dir)
	case !isKey:
		return fmt.Errorf("the store %q can't be made: %s is there and no store's", key, dir)
	}
	return st.keyMade(key, unopenable[key])
}

// keyMade: the store key into the table (its keys A–Z), with why it
// can't be opened (nil: it can, though a scan may have found it listed and
// not in place yet), under the table's lock and its
// generation bumped (putKeysLocked), where the settings in effect list it
// still (storeUnlisted, asked under it: a space removed before is
// refused, its key left out). The pages opened before have it from their
// next call on, so the landing that made the store lands in it (lander).
func (st *Store) keyMade(key storage.StoreKey, why error) error {
	st.repos.Lock()
	defer st.repos.Unlock()
	if err := st.storeUnlisted(key); err != nil {
		return err
	}
	keys := slices.Clone(st.repos.keys)
	if !slices.Contains(keys, key) {
		keys = append(keys, key)
		slices.Sort(keys)
	}
	st.putKeysLocked(keys)
	st.setUnopenableLocked(key, why)
	return nil
}
