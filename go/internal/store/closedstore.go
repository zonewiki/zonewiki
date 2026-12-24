// The stores the settings list that are none of the table's keys: closed
// where something Zonewiki didn't make lies at their place, or whether
// they ever had a repository can't be told (repos.closed, written by each
// scan beside the keys), else not made yet. No git runs for a closed one:
// it is in no answer of Repositories and allRepos. The pages' router lists
// it as closed, so that every read of it fails with why (servedWay) and
// nothing of it reads as "not there", and what is asked of all the stores
// together goes on without it for who doesn't read it (router.Listed).

package store

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"zonewiki/internal/oplog"
	"zonewiki/internal/router"
	"zonewiki/internal/storage"
)

// closedStores: the stores s lists that have a folder and that a scan of at
// that read the list made and read finds no key for, each with why it is
// closed: nothing could be told of it or its folder failed (failures), a
// repository Zonewiki didn't make is there (noOnes: foreignRepoErr),
// anything else is there or on the way (unmadeWay), or the list lacks even
// main's line (listLacksMain), so it may have been on it. Those left out have
// nothing at their place and never had: not made yet. A folder of which s
// can't say whether it lists it is among them (failures). A why that at's
// table hadn't is said in the log, where the scan doesn't say it itself, and
// once of those closed anew what opens them again (saidClosed).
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
			closed[key] = at.neverOurs(made, key, foreignRepoErr(string(key), keyDir(at.data, key)))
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
	at.saidClosed(closed)
	return closed
}

// saidClosed: the stores of closed that at's table hadn't closed named in
// the log, with what opens them once their cause is mended: nothing looks at
// the disk for it by itself.
func (at scanStart) saidClosed(closed map[storage.StoreKey]error) {
	var names []string
	for _, key := range slices.Sorted(maps.Keys(closed)) {
		if at.closed[key] == nil {
			names = append(names, string(key))
		}
	}
	if len(names) > 0 {
		oplog.Logf("closed, so that every read and write there fails: %s. Once what is wrong there is mended, the next change of the "+
			"users or spaces, a zonewiki space adopt or a restart opens them", strings.Join(names, ", "))
	}
}

// neverOurs: why the store key is closed, something else lying at its place,
// marked router.ErrNotOurs where it never had a repository: it isn't on made,
// the list of those Zonewiki made, which can be believed (listLacksMain).
func (at scanStart) neverOurs(made map[string]RepoMade, key storage.StoreKey, why error) error {
	if made[string(key)] != (RepoMade{}) || listLacksMain(at.data, made, key) != nil {
		return why
	}
	return fmt.Errorf("%w (%w)", why, router.ErrNotOurs)
}

// unread: why nothing can be told of the stores in a folder, by the user
// whose folder it is; "": of any store (the list of the repositories, the
// wiki's top or ~ can't be read).
type unread map[string]error

// of: why nothing can be told of the store key; nil where it can.
func (u unread) of(key storage.StoreKey) error {
	return cmp.Or(u[""], u[keyFolder(key).user])
}

// errs: u's whys, by user.
func (u unread) errs() []error {
	var out []error
	for _, user := range slices.Sorted(maps.Keys(u)) {
		out = append(out, u[user])
	}
	return out
}

// failures: u's whys, each with its store, of those s lists.
func (u unread) failures(s *Settings) map[storage.StoreKey]error {
	out := map[storage.StoreKey]error{}
	for _, key := range storesAwaited(s) {
		if why := u.of(key); why != nil {
			out[key] = fmt.Errorf("whether the store %q has a repository can't be told: %v", key, why)
		}
	}
	return out
}

// awayErr: why a store isn't there to write to now, storage.ErrStoreAway to
// errors.Is, in its own words, which are the log's: a writer is told by
// awayRefused.
type awayErr struct{ error }

// away: why as an awayErr; nil for nil.
func away(why error) error {
	if why == nil {
		return nil
	}
	return awayErr{why}
}

// Is: storage.ErrStoreAway.
func (awayErr) Is(target error) bool { return target == storage.ErrStoreAway }

// Unwrap: the why itself.
func (e awayErr) Unwrap() error { return e.error }

// closedErr: why the store key is closed (away); nil for any other.
func (st *Store) closedErr(key storage.StoreKey) error {
	st.repos.Lock()
	defer st.repos.Unlock()
	return away(st.repos.closed[key])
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
		return away(why)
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
