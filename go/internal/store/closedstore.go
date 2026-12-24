// The stores the settings list that are none of the table's keys: closed
// where something Zonewiki didn't make lies at their place, or whether
// they ever had a repository can't be told (repos.closed, written by each
// scan beside the keys), else not made yet. No git runs for a closed one:
// it is in no answer of Repositories and allRepos. The pages' router lists
// it, so that every read of it fails with why (servedWay) and nothing of it
// reads as "not there".

package store

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"zonewiki/internal/oplog"
	"zonewiki/internal/router"
	"zonewiki/internal/storage"
)

// closedStores: the stores s lists that have a folder and that a scan of at
// that read the list made and read finds no key for, each with why it is
// closed: its folder failed (failures), a repository Zonewiki didn't make is
// there (noOnes: foreignRepoErr), anything else is there or on the way
// (unmadeWay), or the list lacks even main's line (listLacksMain), so it may
// have been on it. Those left out have nothing at their place and never had:
// not made yet. A folder of which s can't say whether it lists it is among
// them (failures). A why that at's table hadn't is said in the log, where the
// scan doesn't say it itself.
func (at scanStart) closedStores(s *Settings, made map[string]RepoMade, read scanRead, failures map[storage.StoreKey]error) map[storage.StoreKey]error {
	closed := map[storage.StoreKey]error{}
	for key, err := range failures {
		if awaited, unsure := storeAwaited(s, key); (awaited || unsure != nil) && !slices.Contains(read.keys, key) {
			closed[key] = err
		}
	}
	for _, key := range storesAwaited(s) {
		if slices.Contains(read.keys, key) || closed[key] != nil {
			continue
		}
		if slices.Contains(read.noOnes, string(key)) {
			closed[key] = foreignRepoErr(string(key), keyDir(at.data, key))
			continue
		}
		why := unmadeWay(at.data, key)
		if why == nil {
			why = listLacksMain(at.data, made, key)
		}
		if why == nil {
			continue
		}
		closed[key] = why
		if was := at.closed[key]; was == nil || was.Error() != why.Error() {
			oplog.Logf("%v", why)
		}
	}
	return closed
}

// closedFor: closedStores of a scan that couldn't tell any store (why: the
// list of the repositories or a folder of stores can't be read): each store
// s lists that is none of keys, those kept.
func (at scanStart) closedFor(s *Settings, keys []storage.StoreKey, why error) map[storage.StoreKey]error {
	closed := map[storage.StoreKey]error{}
	for _, key := range storesAwaited(s) {
		if !slices.Contains(keys, key) {
			closed[key] = fmt.Errorf("whether the store %q has a repository can't be told: %v", key, why)
		}
	}
	return closed
}

// closedErr: why the store key is closed; nil for any other.
func (st *Store) closedErr(key storage.StoreKey) error {
	st.repos.Lock()
	defer st.repos.Unlock()
	return st.repos.closed[key]
}

// absentErr: why the store key, no key of the table, isn't simply not there
// (router.Absent): the table's refusal, why it is closed, why the registry
// can't tell, or router.ErrNotMade where the settings list it and nothing
// was ever in it: its reads are "not there" then, its writes refused. nil
// where no space or user lists it, for a key of the table, and where the
// table isn't read from the wiki's folders. Never storage.ErrNotExist. No
// disk is read.
func (st *Store) absentErr(key storage.StoreKey) error {
	st.repos.Lock()
	refused, why, found := st.repos.refused, st.repos.closed[key], st.repos.found
	has := slices.Contains(st.repos.keys, key)
	st.repos.Unlock()
	switch {
	case refused != nil:
		return refused
	case why != nil:
		return why
	case !found || has:
		return nil
	}
	s := st.Settings()
	if err := registryError(s); err != nil {
		return err
	}
	awaited, err := storeAwaited(s, key)
	if err != nil || !awaited {
		return err
	}
	return fmt.Errorf("%w: %q (the server makes it at the next start or change of the spaces; where it can't, its log says why)", router.ErrNotMade, key)
}

// absentNow: absentErr for the pages' router, which reads by the answer:
// where the store isn't made yet its place is looked at too, and what came
// there since the last scan, or on the way, is the error (unmadeWay): a file
// put there by hand is never "not there" to an upload.
func (st *Store) absentNow(key storage.StoreKey) error {
	err := st.absentErr(key)
	if !errors.Is(err, router.ErrNotMade) {
		return err
	}
	return cmp.Or(unmadeWay(st.dataDir(), key), err)
}
