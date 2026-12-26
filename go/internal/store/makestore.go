// A space's repository made together with the space. The server's one
// maker: after every change of the users or spaces that takes effect
// (PutInEffect's rest), after a deletion for good and at the start, it
// makes what the settings list and the table of stores lacks (MakeStores);
// who made one space or user waits for that one alone (MakeStore). How one
// is made is makeStore's: in a temp folder under .zone/tmp, put on the list
// of the repositories Zonewiki made (.zone/repos), renamed into place, its
// parent synced, then its key into the table; a stop between is finishTemps'
// to finish. Only a process that serves the wiki makes them
// (KeepStoresMade): a command on the host never does, and neither does a
// scan nor a write: a landing in a store that isn't there is refused
// (storeFor, absentErr).
//
// Locks: a caller may hold the page lock, never ReloadMu, the task files',
// the settings file's or CommitMu. The maker holds none over a round; of
// one store it holds, in this order, its making lock, the settings lock
// shared, then scanMu from before the list's line to the table (placeMade);
// placing is held around the last two.

package store

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// stepMakeStore: a store's repository made in .zone/tmp, not yet listed (makeStore): a test's stop there (Steps) leaves
// no line and no folder at the place.
const stepMakeStore Step = "make-store"

// stepListStore: a store's repository on the list, not yet renamed into
// place (moveIn): what a stop there leaves the next start finishes
// (finishTemp).
const stepListStore Step = "list-store"

// stepSyncStore: a store's repository renamed into place, its folders not
// yet synced and its key not in the table (moveIn): a test's stop or the
// fault point there leaves the folder at the place, which the next scan
// takes.
const stepSyncStore Step = "sync-store"

// makeSideBySide: how many stores a round makes at once (MakeStores).
const makeSideBySide = 4

// makeFailures: after how many failures in a row, no store made between
// them, a round ends (MakeStores): a full disk or a git that hangs fails
// for every store, and each change of the users or spaces would wait for
// hundreds of tries.
const makeFailures = 10

// errNotToMake: why a store isn't made: the settings in effect list no
// space of the key that has a folder (storeToMake).
var errNotToMake = errors.New("no space or user that has a folder lists it any more")

// KeepStoresMade: from now on this process makes the stores the settings
// list (MakeStore, MakeStores), those missing now first. For the start of
// a server alone, once what an earlier run left is finished; HomesMade
// isn't called: the start does that itself, in its order (MakeReady).
// Open to storetest, which turns a test's wiki to what a start makes of
// it.
//
//zone:door storetest
func (st *Store) KeepStoresMade() {
	st.makes.Store(true)
	st.makeRound()
}

// MakeStore: the store key made where the settings list it and the table
// lacks it, waiting for that one alone: once it returns the store is in
// the table, or the log has why not (the space or user stays, and the next
// change that takes effect tries again). Nothing before KeepStoresMade,
// nor where the table isn't the wiki's folders' (tableFound). Where it is a
// home the table lacked, HomesMade is called, also where another round made
// it meanwhile: who waited here is answered with it done.
func (st *Store) MakeStore(key storage.StoreKey) {
	have, ok := st.tableFound()
	if !ok || !st.makes.Load() {
		return
	}
	if err := st.makeStore(key); err != nil {
		oplog.Logf("the repository of %s isn't made: %v", key, err)
		return
	}
	if isHome(key) && !slices.Contains(have, key) {
		st.HomesMade()
	}
}

// isHome: the store key is a user's home (place.UserFolder).
func isHome(key storage.StoreKey) bool {
	user := keyFolder(key).user
	return user != "" && string(key) == place.UserFolder(user)
}

// MakeStores: every store the settings list and the table lacks made
// (takeRound), up to makeSideBySide at once, not those another round is
// making already, so that nobody waits for the round of others. Each is
// tried once: one that fails is said in the log, holds no other back, and is
// tried again at the next change that takes effect and at the next start;
// makeFailures in a row end the round, the log saying how many it left. A
// space that ended meanwhile is passed over. HomesMade is called at its end
// where it made a home. Nothing before KeepStoresMade.
// Open to storetest, which turns a test's wiki to what a start makes of
// it.
//
//zone:door storetest
func (st *Store) MakeStores() {
	if st.makes.Load() && st.makeRound() {
		st.HomesMade()
	}
}

// makeRound: a round of MakeStores; home: it made a user's home.
func (st *Store) makeRound() (home bool) {
	keys := st.takeRound()
	defer st.endRound(keys)
	var mu sync.Mutex // over the two counts and home
	tried, failed := 0, 0
	next := func() (key storage.StoreKey, ok bool) {
		mu.Lock()
		defer mu.Unlock()
		if tried == len(keys) || failed >= makeFailures {
			return "", false
		}
		tried++
		return keys[tried-1], true
	}
	var wg sync.WaitGroup
	for range min(makeSideBySide, len(keys)) {
		wg.Go(func() {
			for key, ok := next(); ok; key, ok = next() {
				err := st.makeStore(key)
				if errors.Is(err, errNotToMake) || errors.Is(err, storage.ErrSpaceErasing) {
					continue // ended meanwhile
				}
				mu.Lock()
				failed++
				if err == nil {
					failed, home = 0, home || isHome(key)
				}
				mu.Unlock()
				if err != nil {
					oplog.Logf("the repository of %s isn't made; the next change of the users or spaces and the next start try again: %v", key, err)
				}
			}
		})
	}
	wg.Wait()
	if left := len(keys) - tried; left > 0 {
		oplog.Logf("%d repositories in a row couldn't be made, so %d more aren't tried now; the next change of the users or spaces "+
			"and the next start try them again", failed, left)
	}
	return home
}

// takeRound: the stores a round makes, noted as being made until endRound:
// those the settings list (storesToMake) that the table lacks, but those
// of another round, and the closed ones, which the scan that every change
// and start runs before has judged, saying why (repos.closed): they are
// never made over nor tried again each time. None where the registry can't
// judge or the table isn't the wiki's folders' or refuses. No disk is read.
func (st *Store) takeRound() []storage.StoreKey {
	have, ok := st.tableFound()
	s := st.Settings()
	if !ok || registryError(s) != nil {
		return nil
	}
	missing := slices.DeleteFunc(storesToMake(s), func(k storage.StoreKey) bool {
		return slices.Contains(have, k) || st.closedErr(k) != nil
	})
	st.round.Lock()
	defer st.round.Unlock()
	missing = slices.DeleteFunc(missing, func(k storage.StoreKey) bool { return st.round.keys[k] })
	for _, k := range missing {
		if st.round.keys == nil {
			st.round.keys = map[storage.StoreKey]bool{}
		}
		st.round.keys[k] = true
	}
	return missing
}

// endRound: the round that took keys (takeRound) is over.
func (st *Store) endRound(keys []storage.StoreKey) {
	st.round.Lock()
	defer st.round.Unlock()
	for _, k := range keys {
		delete(st.round.keys, k)
	}
}

// tableFound: the table's keys, a copy; false where it refuses or isn't
// the one the wiki's folders give (TakeFolder: found), as on a store that
// keeps a wiki whole.
func (st *Store) tableFound() ([]storage.StoreKey, bool) {
	st.repos.Lock()
	defer st.repos.Unlock()
	return slices.Clone(st.repos.keys), st.repos.refused == nil && st.repos.found
}

// storesToMake: the stores the settings s list that may be made
// (storeToMake); never main, which the start makes (StartFolder) or --init.
func storesToMake(s *Settings) []storage.StoreKey {
	return slices.DeleteFunc(storesAwaited(s), func(k storage.StoreKey) bool {
		ok, err := storeToMake(s, k)
		return k == mainStore || !ok || err != nil
	})
}

// storesAwaited: the stores that have a folder by the settings s
// (storeAwaited), main, then the made spaces before the users': homes and
// private spaces, closed and archived ones too.
func storesAwaited(s *Settings) []storage.StoreKey {
	keys := []storage.StoreKey{mainStore}
	for _, name := range s.Spaces().Names() {
		keys = append(keys, storage.StoreKey(name))
	}
	for user := range s.Users {
		keys = append(keys, storage.StoreKey(place.UserFolder(user)))
		for _, name := range s.Spaces().PrivateKeptNames(user) {
			if key, ok := place.PrivateSpaceFolder(user, name); ok {
				keys = append(keys, storage.StoreKey(key))
			}
		}
	}
	return slices.DeleteFunc(keys, func(k storage.StoreKey) bool {
		awaited, err := storeAwaited(s, k)
		return !awaited && err == nil
	})
}

// storeToMake: the store key may be made by the settings s: a space of
// theirs that has a folder (storeAwaited), whose file can be read (one that
// can't may be a tombstone's), and whose deletion for good isn't open. An
// error where s can't say: never "make it".
func storeToMake(s *Settings, key storage.StoreKey) (bool, error) {
	if ok, err := storeAwaited(s, key); !ok || err != nil {
		return false, err
	}
	f, book := keyFolder(key), s.Spaces()
	file := book.Space(f.key)
	if f.user != "" {
		file = book.PrivateKept(f.user, f.name) // nil for a home, which has no file
	}
	if file != nil && file.Broken != "" {
		return false, nil
	}
	if p, ok := place.SpaceAt(string(key)); ok {
		_, going := book.Going()[p]
		return !going, nil
	}
	return true, nil
}

// mayMake: nil where the store key may be made now, asked before anything
// is made and again under the settings lock, which a deletion for good
// holds alone: the settings in effect list it still (toMake), no open
// deletion names it (spaceNamed), and the list of the repositories Zonewiki
// made can be believed that it never had one (listLost). What can't be told
// is an error, never "make it".
func (st *Store) mayMake(key storage.StoreKey) error {
	if err := st.toMake(key); err != nil {
		return err
	}
	if err := st.spaceNamed([]storage.StoreKey{key}); err != nil {
		return err
	}
	return st.listLost(key)
}

// toMake: nil where the settings in effect now list the store key as one
// that may be made (storeToMake); else why not (errNotToMake: a space or
// user removed or deleted, meanwhile too), or why the registry can't tell
// (registryError).
func (st *Store) toMake(key storage.StoreKey) error {
	s := st.Settings()
	if err := registryError(s); err != nil {
		return err
	}
	ok, err := storeToMake(s, key)
	if err == nil && !ok {
		err = fmt.Errorf("the store %q can't be made: %w", key, errNotToMake)
	}
	return err
}

// unmadeWay: nil where a store may be made at the key's folder below the
// wiki's folder data (its links resolved), each part of the way judged by
// an lstat (gitstore.WayTo); an error where a part is a link or a file (a
// file's wraps syscall.ENOTDIR, a link's doesn't, as storeWay's), the last
// part is there already (a folder Zonewiki didn't make), or a part can't be
// looked at: never read as nothing there.
func unmadeWay(data string, key storage.StoreKey) error {
	data, err := filepath.Abs(data)
	if err == nil {
		data, err = filepath.EvalSymlinks(data)
	}
	if err != nil {
		// %v, not %w: a folder gone is no "nothing there".
		return fmt.Errorf("the wiki's folder can't be looked at, so the store %q can't be made: %v", key, err)
	}
	there, blocked, link, err := gitstore.WayTo(data, place.StoreFolder(string(key)))
	switch {
	case err != nil:
		return fmt.Errorf("the store %q isn't made, and its way can't be looked at: %w", key, err)
	case link:
		return fmt.Errorf("the store %q isn't made, and %s on its way is no folder but a link: move it away", key, blocked)
	case blocked != "":
		return fmt.Errorf("the store %q isn't made, and %s on its way is no folder but a file: move it away: %w",
			key, blocked, syscall.ENOTDIR)
	case there:
		return fmt.Errorf("the store %q isn't made, but %s is there: move it away, or start Zonewiki "+
			"again where its making was cut off", key, keyDir(data, key))
	}
	return nil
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

// makeStore: the store key made and into the table, under its repository's
// making lock (one make of a key at a time; another's done meanwhile is
// kept): a closed one is looked at again first and refused where it still
// is; where something is at its place or on the way (unmadeWay), or the
// list of the repositories Zonewiki made has it already, nothing is made
// and the stores are scanned again, which judges it (judgedAgain); else,
// where it may be made (mayMake), its repository made in a temp folder
// (storeMadeIn), then listed, put in place and into the table (placeMade).
func (st *Store) makeStore(key storage.StoreKey) error {
	r := st.repoOf(key)
	r.making.Lock()
	defer r.making.Unlock()
	if st.closedErr(key) != nil { // mended since, maybe
		_, _ = st.scanStores() // its failure closes the key again
		if why := st.closedErr(key); why != nil {
			return why
		}
	}
	if keys, err := st.storeKeys(); err != nil || slices.Contains(keys, key) {
		return err
	}
	_, listed, err := st.RepoFirstCommit(key)
	if err != nil {
		return err
	}
	if inTheWay := unmadeWay(st.dataDir(), key); listed || inTheWay != nil {
		return st.judgedAgain(key, inTheWay)
	}
	if err := st.mayMake(key); err != nil {
		return err
	}
	tmp, m, err := st.storeMadeIn(key, repoByWrite)
	if err != nil {
		return err
	}
	if err := st.placeMade(m, tmp); err != nil {
		return err
	}
	oplog.Logf("made the store %q at %s", key, r.dir())
	return nil
}

// judgedAgain: the stores scanned again for the key, which isn't in the
// table and has something at its place or on the way (inTheWay), or a line
// on the list: nil where the scan took it as a key, one that can't be
// opened too; else why it is none (closedErr: a repository Zonewiki didn't
// make). Nothing there is renamed over or changed.
func (st *Store) judgedAgain(key storage.StoreKey, inTheWay error) error {
	_, err := st.scanStores()
	if keys, _ := st.tableFound(); slices.Contains(keys, key) {
		return nil
	}
	return cmp.Or(st.closedErr(key), errors.Join(err, inTheWay), st.toMake(key),
		fmt.Errorf("the store %q is on the list of the repositories made and none of the wiki's: it isn't made anew", key))
}

// storeMadeIn: the store key's repository made in a new temp folder tmp in
// .zone/tmp (storeTempRepo; refused where that is no folder, a symlink
// too: storeTempsThere), by Zonewiki now (MakeSpaceRepo: the folder alone
// without git), then its line of the list, m, how it came by how, beside
// it (markStoreTemp), then the test's stop asked (stepMakeStore). Where
// it fails, tmp is removed.
func (st *Store) storeMadeIn(key storage.StoreKey, how string) (tmp string, m RepoMade, err error) {
	if tmp, err = st.newTemp(storeTempPrefix); err != nil {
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
		err = st.makeStep(stepMakeStore)
	}
	if err != nil {
		_ = dropStoreTemp(tmp) // on no list: the next start clears what is left
	}
	return tmp, m, err
}

// makeStep: landStep of a store's making, which is no landing: under the
// words of its first commit (MakeSpaceRepo).
func (st *Store) makeStep(step Step) error {
	return st.landStep(step, Landing{Message: commitwords.SpaceHistoryStarted.Say()})
}

// newTemp: a new folder of prefix in .zone/tmp, named as the start knows
// Zonewiki's own (tempName); refused where .zone/tmp is no folder.
func (st *Store) newTemp(prefix string) (string, error) {
	root := st.StatePath("tmp")
	if _, err := storeTempsThere(root); err != nil {
		return "", err
	}
	if err := os.MkdirAll(root, 0o777); err != nil {
		return "", err
	}
	return os.MkdirTemp(root, prefix+"*")
}

// placeMade: the store m made in tmp put in place (putInPlace) and into the
// table (keyMade) under one hold of the settings lock shared
// (ShareSettings) and of scanMu, once asked under them whether it may be
// made still (mayMake). One store at a time (placing, taken first): the
// shared holds of several would overlap for a whole round, and a change of
// the settings file, which wants the lock alone, wait for its end. A scan so sees the store wholly before, on no list,
// or wholly after, in the table: it neither says that one is lost nor that
// it found one, nor gives up as the table changed (scanTries). A deletion
// for good holds the settings lock alone, so it comes wholly before, and
// the store isn't placed, or wholly after, and finds the store in the
// table; a settings command, a format or an adopt waits as well. A key an
// adopt was cut off with is on the list, which putInPlace refuses.
func (st *Store) placeMade(m RepoMade, tmp string) error {
	key := storage.StoreKey(m.Key)
	st.placing.Lock()
	defer st.placing.Unlock()
	unlock, err := st.ShareSettings()
	if err == nil {
		defer unlock()
		st.scanMu.Lock() // no scan waits for the settings lock
		defer st.scanMu.Unlock()
		err = st.mayMake(key)
	}
	if err != nil {
		_ = dropStoreTemp(tmp) // on no list: the next start clears what is left
		return err
	}
	if err := st.putInPlace(m, tmp); err != nil {
		return err
	}
	if err := st.keyMade(key); err != nil {
		return err
	}
	if st.Cfg.Caps.History {
		st.repoOf(key).noteSetUp()
	}
	return nil
}

// The entries of the temp folder a store is made in: the repository, until it is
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

// dropStoreTemp: the temp folder tmp a store is made in removed, its line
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
func (st *Store) putInPlace(m RepoMade, tmp string) error {
	tried, err := false, st.placeFree(m)
	if err == nil {
		tried, err = listNewRepo(st.Cfg.Data, m)
	}
	settled := true
	switch {
	case err == nil:
		_, settled, err = st.moveListed(m, tmp)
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
func (st *Store) moveListed(m RepoMade, tmp string) (placed, settled bool, err error) {
	if placed, err = st.moveIn(m, tmp); placed {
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
func (st *Store) moveIn(m RepoMade, tmp string) (placed bool, err error) {
	if err := st.makeStep(stepListStore); err != nil {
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
	if err := st.makeStep(stepSyncStore); err != nil || !st.Cfg.Sync {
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

// keyMade: the store key into the table (its keys A–Z), where the settings
// in effect list it still (toMake, asked under the table's lock: a user removed before is
// refused, their key left out). The caller holds scanMu (placeMade). The
// pages opened before have it from their next call on.
func (st *Store) keyMade(key storage.StoreKey) error {
	st.repos.Lock()
	defer st.repos.Unlock()
	if err := st.toMake(key); err != nil {
		return err
	}
	keys := slices.Clone(st.repos.keys)
	if !slices.Contains(keys, key) {
		keys = append(keys, key)
		slices.Sort(keys)
	}
	st.putKeysLocked(keys)
	delete(st.repos.closed, key)
	return nil
}
