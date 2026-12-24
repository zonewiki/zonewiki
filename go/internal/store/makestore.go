// A space's repository made together with the space. The server's one
// maker: after every change of the users or spaces that takes effect
// (PutInEffect's rest), after a deletion for good and at the start, it
// makes what the settings list and the table of stores lacks (MakeStores);
// who made one space or user waits for that one alone (MakeStore). How one
// is made is makeStore's (firstwrite.go). Only a process that serves the
// wiki makes them (KeepStoresMade): a command on the host never does, and
// neither does a scan.
//
// Locks: a caller may hold the page lock, never ReloadMu, the task files',
// the settings file's or CommitMu. The maker holds none over a round; of
// one store it holds, in this order, its making lock, the settings lock
// shared, then scanMu from before the list's line to the table (placeMade);
// placing is held around the last two.

package store

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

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
// a server alone, once what an earlier run left is finished.
func (st *Store) KeepStoresMade() {
	st.makes.Store(true)
	st.MakeStores()
}

// MakeStore: the store key made where the settings list it and the table
// lacks it, waiting for that one alone: once it returns the store is in
// the table, or the log has why not (the space or user stays, and the next
// change that takes effect tries again). Nothing before KeepStoresMade,
// nor where the table isn't the wiki's folders' (tableFound).
func (st *Store) MakeStore(key storage.StoreKey) {
	if _, ok := st.tableFound(); !ok || !st.makes.Load() {
		return
	}
	if err := st.makeStore(key, Landing{}); err != nil {
		oplog.Logf("the repository of %s isn't made: %v", key, err)
	}
}

// MakeStores: every store the settings list and the table lacks made
// (takeRound), up to makeSideBySide at once, not those another round is
// making already, so that nobody waits for the round of others. Each is
// tried once: one that fails is said in the log, holds no other back, and is
// tried again at the next change that takes effect and at the next start;
// makeFailures in a row end the round, the log saying how many it left. A
// space that ended meanwhile is passed over. Nothing before KeepStoresMade.
func (st *Store) MakeStores() {
	if !st.makes.Load() {
		return
	}
	keys := st.takeRound()
	defer st.endRound(keys)
	var mu sync.Mutex // over the two counts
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
				err := st.makeStore(key, Landing{})
				if errors.Is(err, errNotToMake) || errors.Is(err, storage.ErrSpaceErasing) {
					continue // ended meanwhile
				}
				mu.Lock()
				failed++
				if err == nil {
					failed = 0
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
