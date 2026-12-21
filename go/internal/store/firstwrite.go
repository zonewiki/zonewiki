// A store's repository made on its first write (design-6e section 4):
// a landing whose rels lie in a store the table lacks makes it where the
// registry lists it (storesMadeFor), in a temp folder under .zone/tmp
// through MakeSpaceRepo, renamed into place, its parent synced, then the
// key into the table (makeStore); a folder already at the place is judged
// as the scan judges it (storeOnDisk), never renamed over. A key the
// registry doesn't list keeps the refusal (storage.ErrBadName).

package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// stepMakeStore: a store's repository made in .zone/tmp on its first
// write, not yet renamed into place (makeStore): a test's stop there
// (Steps) leaves no folder at the place.
const stepMakeStore Step = "make-store"

// firstWriteStores: the stores l's rels (its Writes', Expects', Paths'
// and Also's) lie in that the table lacks made (storesMadeFor), before
// its co-writers are read and it is routed (landWrites; one: only where
// they lie in one store) or cut by its stores (LandSequence); nothing
// for a landing LandWrites answers for itself (files on disk alone, a
// path outside the wiki).
func (st *Store) firstWriteStores(l Landing, one bool) error {
	if !l.places() {
		return nil
	}
	also, err := st.pathRels(l.Message, append(slices.Clip(l.Paths), l.Also...))
	if err != nil {
		return nil
	}
	return st.storesMadeFor(l, storage.Landing{Writes: l.Writes, Expect: l.Expect, Also: also}, one)
}

// storesMadeFor: the stores the rels of sl (l as the store is handed it)
// lie in that the table lacks (storesMissing), each made (makeStore)
// where every one of them is listed in the registry (storeListed); else
// none, and the landing is refused as before. An error where the
// registry can't judge (registryError, storeListed) or a store can't be
// made: never read as not listed.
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
	for _, key := range missing {
		if err := st.makeStore(key, l); err != nil {
			return err
		}
	}
	return nil
}

// storesMissing: the stores the rels of sl lie in that the table lacks,
// under a table the wiki's folders give (TakeFolder: SpaceStores, found);
// none where a rel lies in no store's folder, or, one, where the rels lie
// in more than one store.
func (st *Store) storesMissing(sl storage.Landing, one bool) []storage.StoreKey {
	st.repos.Lock()
	table := st.repos.refused == nil && st.repos.found && st.repos.layout == place.SpaceStores
	have := slices.Clone(st.repos.keys)
	st.repos.Unlock()
	if !table {
		return nil
	}
	var all, missing []storage.StoreKey
	for _, rel := range landingRels(sl) {
		key, _, ok := st.layoutOf(rel)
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

// storeFolderOf: the storeFolder of the store key under SpaceStores, as
// storeFolders lists it (in a user's folder, PrivateStoresFolder, the
// user's name and the entry's), a folder or not (dir).
func storeFolderOf(key storage.StoreKey, dir bool) storeFolder {
	f := storeFolder{key: string(key), dir: dir}
	parent := path.Dir(f.key)
	if folder, ok := place.SpaceStores.PrivateStoresFolder(path.Base(parent)); ok && folder == parent {
		f.user, f.name = path.Base(parent), path.Base(f.key)
	}
	return f
}

// makeStore: the store key, listed, made and into the table, under its
// repository's making lock (one make of a key at a time; another's done
// meanwhile is kept): a folder at its place judged as the scan judges it
// (storeThere), never renamed over; else its repository made in a temp
// folder (storeMadeIn), put in place (placeStore) and the key into the
// table (keyMade).
func (st *Store) makeStore(key storage.StoreKey, l Landing) error {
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
	tmp, err := st.storeMadeIn(key, l)
	if err == nil {
		err = st.placeStore(key, tmp, dir)
	}
	if err != nil {
		os.RemoveAll(tmp) //nolint:errcheck // a temp folder left is the start's to clear (.zone/tmp)
		return err
	}
	if st.Cfg.Caps.History {
		r.noteSetUp()
	}
	oplog.Logf("made the store %q at %s on its first write", key, dir)
	st.keyMade(key, nil)
	return nil
}

// storeMadeIn: the store key's repository made in a new temp folder in
// .zone/tmp (MakeSpaceRepo: by Zonewiki now; the folder alone without
// git), then the test's stop asked (stepMakeStore); the folder, to be
// removed where err isn't nil ("" where none was made).
func (st *Store) storeMadeIn(key storage.StoreKey, l Landing) (string, error) {
	root := st.StatePath("tmp")
	if err := os.MkdirAll(root, 0o777); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(root, "store-")
	if err != nil {
		return "", err
	}
	run := SpaceRepoRun{}
	if st.Cfg.Caps.History {
		run.Git = func(env []string, args ...string) GitResult {
			return gitrepo.Repo{Dir: tmp, Env: env, Sync: st.Cfg.Sync}.Run(context.Background(), gitrepo.Call{Timeout: history.GitTimeout}, args...)
		}
	}
	if _, err := MakeSpaceRepo(tmp, string(key), time.Now().Unix(), run); err != nil {
		return tmp, err
	}
	return tmp, st.landStep(stepMakeStore, l)
}

// placeStore: the made folder tmp renamed to the store key's place dir,
// the user's folder made where needed, never over an entry there (one
// that came meanwhile refuses), then synced up to the wiki's folder
// (Config.Sync).
func (st *Store) placeStore(key storage.StoreKey, tmp, dir string) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0o777); err != nil {
		return err
	}
	if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the store %q can't be made: %s came while it was made (%v); nothing renamed over it", key, dir, err)
	}
	if err := os.Rename(tmp, dir); err != nil {
		return err
	}
	if !st.Cfg.Sync {
		return nil
	}
	return atomicfile.SyncDirs(st.Cfg.Data, dir)
}

// storeThere: the store key's place dir holds an entry already (a
// folder: dir), judged as the scan judges it (storeOnDisk): a key, one
// that can't be opened where it is a folder without a repository and
// git is installed (keyMade with why); an error where it is no folder,
// or no key. Nothing at dir is renamed over or changed.
func (st *Store) storeThere(key storage.StoreKey, dir string, isDir bool) error {
	unopenable := map[storage.StoreKey]error{}
	isKey, _, err := st.storeOnDisk(st.Settings(), storeFolderOf(key, isDir), dir, unopenable)
	switch {
	case err != nil:
		return err
	case !isKey:
		return fmt.Errorf("the store %q can't be made: %s is there and no store's", key, dir)
	}
	st.keyMade(key, unopenable[key])
	return nil
}

// keyMade: the store key into the table (its keys A–Z), with why it
// can't be opened (nil: it can), under both tables' locks (pageStore's
// first), as setLayout; the pages opened before dropped and opened
// again on their rules, so the landing that made the store lands in it
// (lander); where they can't be, the next OpenPages tries again.
func (st *Store) keyMade(key storage.StoreKey, why error) {
	st.pageStore.Lock()
	defer st.pageStore.Unlock()
	data, old := st.pageStore.data, st.pageStore.router
	st.repos.Lock()
	if !slices.Contains(st.repos.keys, key) {
		st.repos.keys = append(slices.Clone(st.repos.keys), key)
		slices.Sort(st.repos.keys)
	}
	if why != nil {
		st.repos.unopenable = maps.Clone(st.repos.unopenable)
		if st.repos.unopenable == nil {
			st.repos.unopenable = map[storage.StoreKey]error{}
		}
		st.repos.unopenable[key] = why
	}
	st.repos.Unlock()
	st.dropPagesLocked()
	if old != nil && data == st.Cfg.Data {
		st.openPagesLocked(old.Rules()) //nolint:errcheck // not opened: the next OpenPages tries again, the landing is refused
	}
}
