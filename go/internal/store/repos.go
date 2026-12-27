// The wiki's git repositories, one per store (place.StoreOf): what is
// one repository's (repo: its drafts, its pack counters, its empty tree,
// whether it was set up) and the table of them (repoAt, repoOf). A
// wiki kept whole has the one repository "" at its folder; what the
// store says of "the wiki's repository" (NoRepository) is that one's,
// and what it does at a start (GitSetup, the Upkeep of
// gitSide) it does in each.
//
// Lock order (2.4 of the storage router's design): CommitMu first, then
// a repository's packing, then OpenPages' table (pageStore; the router's
// later), then the repositories' table (repos), a leaf. A table's lock
// guards the table alone: no git runs, no store is opened or asked and
// no hook is called while it is held. The one CommitMu is taken by a
// landing, the sync of the saved notes (syncSavedOf), ClearLeftLocks and a
// space's deletion, and by spacerepo, handed it as commits by packNow
// and pruneAtStart, which don't hold it: a pack, a join or a prune frees
// it after each repository, never holds it across a loop over them. A
// landing in one repository waits for another's prune, as it waits for a
// commit. A store being made (makeStore) holds its repository's making
// lock, below CommitMu and above the tables, over its git and the rename.
//
// The pages' router reads the table in every call (listedStores, and
// listedStore before each store it asks), under
// its lock for a copy: so the router is never called while that is held,
// and a key made, moved or ended changes the table alone, the pages held
// by a reader going on (router.ErrGone where a call loses a store). The
// router is closed only where its folder or stores go: TakeFolder,
// setStores, another folder (OpenPages) and, on a store that holds
// something open, ClosePages.

package store

import (
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/router"
	"zonewiki/internal/spacerepo"
	"zonewiki/internal/storage"
)

// repo: one git repository of the wiki, the store key's (its folder:
// dir), and what the process keeps of it. Made by repoOf, kept as long
// as the store, never copied.
type repo struct {
	st  *Store
	key storage.StoreKey
	// packing: its pack counters; the repository "" has the Store's own
	// (Store.Packing), which tests above wait on.
	packing *spacerepo.Packing
	// drafts: a file's rel inside the repository → the user whose save
	// last wrote it without a commit (the git store's gitstore.DraftMap,
	// noted by its Land): one per repository, as the map is keyed by the
	// rel inside it. In memory, as Zonewiki is one process; after a
	// restart an uncommitted file's author is unknown.
	drafts gitstore.DraftMap
	// keptUnsynced: gitstore's Options.KeptUnsynced, under CommitMu.
	keptUnsynced bool
	// noteSync: the background's sync of its saved note (syncNoteSoon).
	noteSync gitstore.NoteSync
	// noteUnsure: gitstore's Options.NoteUnsure.
	noteUnsure atomic.Bool
	// setUp: the folder GitSetup found the repository in ("":
	// none yet), for noRepository: in memory, as nothing on disk tells a
	// folder before its first start from one whose .git went away under
	// the running server; its own lock.
	setUp struct {
		sync.Mutex
		dir string
	}
	// refused: when backErr last refused the .git there (repoBack); nil:
	// not since it last had none.
	refused atomic.Pointer[time.Time]
	// making: held while the store is made (makeStore), so one makes it
	// and the others find it made.
	making sync.Mutex
}

// dir: the repository's folder, the wiki's folder (dataDir, as it is
// now) for the key "", else the key's folder in it (place.StoreFolder).
func (r *repo) dir() string {
	data := r.st.dataDir()
	if r.key == "" {
		return data
	}
	return filepath.Join(data, filepath.FromSlash(place.StoreFolder(string(r.key))))
}

// dataDir: the wiki's folder (Cfg.Data), read under the table's lock,
// where TakeFolder sets Cfg: no repository's folder is read half-set.
// Not called with the lock held (a leaf).
func (st *Store) dataDir() string {
	st.repos.Lock()
	defer st.repos.Unlock()
	return st.Cfg.Data
}

// wikiRel: the wiki rel of inner, a rel inside the repository.
func (r *repo) wikiRel(inner string) string {
	if r.key == "" {
		return inner
	}
	return place.StoreFolder(string(r.key)) + "/" + inner
}

// repoOf: the repository of the store key, made the first time it is
// asked for (no git runs: what is kept of it starts empty).
func (st *Store) repoOf(key storage.StoreKey) *repo {
	st.repos.Lock()
	defer st.repos.Unlock()
	if r := st.repos.by[key]; r != nil {
		return r
	}
	r := &repo{st: st, key: key, packing: &spacerepo.Packing{}}
	r.noteSync = gitstore.NoteSync{Dir: r.dir, Space: string(key), Unsure: &r.noteUnsure}
	if key == "" {
		r.packing = &st.Packing
	}
	if st.repos.by == nil {
		st.repos.by = map[storage.StoreKey]*repo{}
	}
	st.repos.by[key] = r
	return r
}

// SplitStores: the wiki kept from now on in the stores keys (each a
// repository at its folder): a test's wiki on sibling folders (Data/main,
// Data/dev), until a wiki is kept so from its start. The pages are opened again at the
// next call (OpenPages), the router before closed; a repository not
// there yet is the test's to make (MakeSpaceRepo). A message naming another store's rel
// than the one it lands in is refused from now on (otherStoresNamed), so
// every test on such a wiki checks Zonewiki's words.
//
//zone:door wikitest
func (st *Store) SplitStores(keys []storage.StoreKey) {
	st.setStores(keys, true, false, nil)
}

// setStores: the wiki kept from now on in the stores keys,
// none of them unopenable, a message naming another store's rel refused
// or not (namesRefused), its keys read from the wiki's folders or not
// (found), every read and write refused with why where
// refused isn't nil (tableErr); the pages opened again at the next call
// (OpenPages), in one step under pageStore's lock, so no OpenPages
// between opens them on the table before; the router before is closed
// first, so that pages held from before keep its keys and say they are
// closed, never read the new table's. New, SplitStores and TakeFolder alone call it.
func (st *Store) setStores(keys []storage.StoreKey, namesRefused, found bool, refused error) {
	st.pageStore.Lock()
	defer st.pageStore.Unlock()
	st.dropPagesLocked()
	st.repos.Lock()
	defer st.repos.Unlock()
	st.repos.namesRefused = namesRefused
	st.repos.unopenable, st.repos.closed, st.repos.refused, st.repos.found = nil, nil, refused, found
	st.putKeysLocked(slices.Clone(keys))
}

// putKeysLocked: keys the table's from now on, gen bumped: a key that
// stays keeps its mark, one that enters gets the new gen as its, so marks
// has the keys and no other (listedStore looks them up there); the one
// writer of the keys. repos' lock held.
func (st *Store) putKeysLocked(keys []storage.StoreKey) {
	st.repos.gen++
	marks := make(map[storage.StoreKey]uint64, len(keys))
	for _, k := range keys {
		marks[k] = st.repos.gen
		if slices.Contains(st.repos.keys, k) {
			marks[k] = st.repos.marks[k]
		}
	}
	st.repos.keys, st.repos.marks = keys, marks
}

// setUnopenableLocked: why the store key can't be opened from now on (nil:
// it can), in a map of its own, as a scan may hold the one before; repos'
// lock held.
func (st *Store) setUnopenableLocked(key storage.StoreKey, why error) {
	st.repos.unopenable = maps.Clone(st.repos.unopenable)
	if why == nil {
		delete(st.repos.unopenable, key)
		return
	}
	if st.repos.unopenable == nil {
		st.repos.unopenable = map[storage.StoreKey]error{}
	}
	st.repos.unopenable[key] = why
}

// dropPagesLocked: the router closed and the pages opened again at the
// next call (OpenPages); pageStore's lock held, repos' not (Close reads
// the table), and the table not yet changed.
func (st *Store) dropPagesLocked() {
	if st.pageStore.router != nil {
		closeRouter(st.pageStore.router)
	}
	st.pageStore.data, st.pageStore.pages, st.pageStore.router = "", nil, nil
}

// tableErr: why the table of stores refuses every read and write
// (repos.refused); nil where it answers.
func (st *Store) tableErr() error {
	st.repos.Lock()
	defer st.repos.Unlock()
	return st.repos.refused
}

// repoAt: the repository the wiki rel is kept in, told by StoreOf,
// and the rel inside it; false where it is no one's:
// in no store, or in one not among the wiki's (storeKeys), for which no
// repository is made, or where the table refuses (tableErr): its callers
// write nothing then, and Draft says the writer can't be told.
func (st *Store) repoAt(rel string) (*repo, string, bool) {
	key, inner, ok := st.StoreOf(rel)
	keys, err := st.storeKeys()
	if !ok || err != nil || !slices.Contains(keys, key) {
		return nil, "", false
	}
	return st.repoOf(key), inner, true
}

// allRepos: the wiki's repositories, in the order of their keys
// (storeKeys); the table's error where it refuses (tableErr), never
// none read as "nothing there".
func (st *Store) allRepos() ([]*repo, error) {
	keys, err := st.storeKeys()
	if err != nil {
		return nil, err
	}
	rs := make([]*repo, len(keys))
	for i, k := range keys {
		rs[i] = st.repoOf(k)
	}
	return rs, nil
}

// Repository: one of the wiki's git repositories as a command on the
// host sees it (zonewiki export): its store's key, its folder in the
// wiki's, slash-separated ("": the wiki's folder itself), and the folder.
// For the host's commands alone: a door that ran git in the folder would
// bypass the store's locks.
type Repository struct {
	Key    storage.StoreKey
	Folder string
	Dir    string
}

// Repositories: the wiki's repositories, in the order of their keys
// (storeKeys): the one at the wiki's folder of a wiki kept whole. An
// error where the table refuses (tableErr): never none.
// Open to main for the export, which clones them, to storetest for a
// test's.
//
//zone:door main storetest
func (st *Store) Repositories() ([]Repository, error) {
	rs, err := st.allRepos()
	if err != nil {
		return nil, err
	}
	var out []Repository
	for _, r := range rs {
		folder := ""
		if r.key != "" {
			folder = place.StoreFolder(string(r.key))
		}
		out = append(out, Repository{Key: r.key, Folder: folder, Dir: r.dir()})
	}
	return out, nil
}

// StoreOf: the store a wiki rel is kept in and the rel inside it;
// false where it is no one's:
// place.StoreOf (a store per space's folder, git's), or, where the
// build's store keeps a wiki whole (KeptWhole: SQLite), place.KeptWholeOf
// (the same paths, every rel in the one store ""). The paths and the
// stores are apart: the paths are the same either way, StoreOf says the
// store. The repositories (repoAt) and the router (newRouter) are both told it
// here, never each their own; so is every caller outside the store that
// asks which store holds a rel (a move across stores, a commit's words),
// never place.StoreOf, whose keys a wiki kept whole doesn't have.
func (st *Store) StoreOf(rel string) (storage.StoreKey, string, bool) {
	if st.Routed != nil {
		st.Routed(rel)
	}
	storeOf := place.StoreOf
	if st.KeptWhole() {
		storeOf = place.KeptWholeOf
	}
	key, inner, ok := storeOf(rel)
	return storage.StoreKey(key), inner, ok
}

// KeptWhole: one store, "", keeps every space of the wiki, and no space
// has a store or a folder of its own: the build's store (openStore:
// SQLite); git's never. It is the one question by which the code above
// the store tells the two apart. The build decides it, not the table of
// stores: it holds before the folder is taken and where the table
// refuses (tableErr), so a git wiki in trouble never reads as whole, as
// the one key "" of a router that can't tell its stores (Router.Keys)
// would have it. That the stores can be read it doesn't say: what then
// asks the store gets its error.
// Open to main, whose commands ask whether they may go on, to storetest
// for which store the tests run on.
//
//zone:door main storetest
func (st *Store) KeptWhole() bool { return openStore != nil }

// storeKeys: the wiki's stores, a copy: those a test set or the scan
// found (repos.keys), never "" (the wiki's top, which no store's
// repository is) but on a store that keeps a wiki whole (TakeFolder's on
// SQLite); none only where a scan found none; the table's error where it refuses
// (tableErr), so no caller reads that as no stores. With StoreOf, the
// one source of the repositories' table and the router's (listedStores).
func (st *Store) storeKeys() ([]storage.StoreKey, error) {
	st.repos.Lock()
	defer st.repos.Unlock()
	return st.storeKeysLocked()
}

// storeKeysLocked: storeKeys, repos' lock held.
func (st *Store) storeKeysLocked() ([]storage.StoreKey, error) {
	if st.repos.refused != nil {
		return nil, st.repos.refused
	}
	return slices.Clone(st.repos.keys), nil
}

// listedStores: the wiki's stores as they are now, as the pages' router
// asks them in each of its calls (router.Stores): storeKeys, each with
// its mark, and the closed ones, whose every call servedWay refuses, with
// the mark 0, which no key has, after them: read together. A key whose folder
// somebody else made (noRepositoryFound) is told as closed too, so that the
// stores together answer without it. The table's error
// where it refuses, which then fails the call, never none read as "no page there".
func (st *Store) listedStores() ([]router.Listed, error) {
	st.repos.Lock()
	defer st.repos.Unlock()
	keys, err := st.storeKeysLocked()
	if err != nil {
		return nil, err
	}
	ls := make([]router.Listed, len(keys))
	for i, k := range keys {
		ls[i] = st.keyListedLocked(k)
	}
	for _, k := range slices.Sorted(maps.Keys(st.repos.closed)) {
		ls = append(ls, router.Listed{Key: k, Closed: true})
	}
	return ls, nil
}

// listedStore: the store key as listedStores has it, told from the table
// without making the list (router.Stores' One): one of the keys first, as
// they are first there; false where it is neither a key nor closed.
func (st *Store) listedStore(key storage.StoreKey) (router.Listed, bool, error) {
	st.repos.Lock()
	defer st.repos.Unlock()
	if st.repos.refused != nil {
		return router.Listed{}, false, st.repos.refused
	}
	if _, ok := st.repos.marks[key]; ok {
		return st.keyListedLocked(key), true, nil
	}
	if _, ok := st.repos.closed[key]; ok {
		return router.Listed{Key: key, Closed: true}, true, nil
	}
	return router.Listed{}, false, nil
}

// keyListedLocked: key, one of the table's keys, as listedStores tells it;
// repos' lock held.
func (st *Store) keyListedLocked(key storage.StoreKey) router.Listed {
	if errors.Is(st.repos.unopenable[key], router.ErrNotOurs) {
		return router.Listed{Key: key, Closed: true}
	}
	return router.Listed{Key: key, Mark: st.repos.marks[key]}
}

// StoreFolders: the folders of the wiki's stores, slash-separated, the
// closed ones too (listedStores): the parts the wiki is listed by, where
// one that can't be read is said to be so. Not for git: Repositories. An
// error where the table refuses, never none.
func (st *Store) StoreFolders() ([]string, error) {
	ls, err := st.listedStores()
	if err != nil {
		return nil, err
	}
	folders := make([]string, len(ls))
	for i, l := range ls {
		if l.Key != "" {
			folders[i] = place.StoreFolder(string(l.Key))
		}
	}
	return folders, nil
}

// routerKeys: the wiki's stores as they are now (storeKeys; the closed
// ones, which listedStores has, not among them), as a router that lives for
// one question asks them (router.Stores: storeFor, contentSize's own); the
// table's error where it refuses, which then fails the question.
func (st *Store) routerKeys() router.Stores {
	return router.Stores{
		All: func() ([]router.Listed, error) {
			keys, err := st.storeKeys()
			if err != nil {
				return nil, err
			}
			return router.Fixed(keys...).All()
		},
		One: func(key storage.StoreKey) (router.Listed, bool, error) {
			st.repos.Lock()
			defer st.repos.Unlock()
			if st.repos.refused != nil {
				return router.Listed{}, false, st.repos.refused
			}
			_, ok := st.repos.marks[key]
			return router.Listed{Key: key}, ok, nil
		},
	}
}

// asideDir: where a Landing of any of the wiki's repositories sets its
// old files aside (gitstore.Options.Aside): the wiki's own .zone/aside,
// which the start's sweep clears.
func (st *Store) asideDir() string { return filepath.Join(st.dataDir(), people.StateDirName, "aside") }
