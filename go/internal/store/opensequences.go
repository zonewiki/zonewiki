// The records open in .zone/sequences, for the admin page's notice and what
// asks whether one holds a space back: a space's deletion for good, and one
// that can't be read; and the changes across stores running now, which are
// known in memory alone (sequenceLanding).

package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"zonewiki/internal/storage"
)

// OpenSequence: a record in .zone/sequences: its id (its folder's
// name), when it was made, and of the space being deleted for good its key
// (Erase) and the stage reached; Unreadable where it can't be read whole as
// one: nothing of it is known but its id. KeyTaken: something is at that key
// beside or after the
// folder being deleted, which Zonewiki never touches, so the
// deletion waits (eraseKeyTaken; also where it can't be told). Lost: its
// intent.json is gone and a deleted space's folder is still in it
// (LostErasures alone gives one): no start finishes it.
// Open to the doors as a type they are handed or fill.
//
//zone:door
type OpenSequence struct {
	ID, At       string
	Unreadable   bool
	Erase, Stage string
	KeyTaken     bool
	Lost         bool
}

// LostErasures: the folders of .zone/sequences without an intent.json that
// still hold the folder of a space deleted for good, by id: what
// OpenSequences passes over, for the admin page to show.
func (st *Store) LostErasures() (lost []OpenSequence, err error) {
	entries, err := st.sequenceEntries()
	if err != nil {
		return nil, err
	}
	for e := range entries {
		if !errors.Is(e.err, errNoIntent) {
			continue
		}
		if _, err := os.Lstat(filepath.Join(e.in.dir, erasedSpaceDir)); err == nil {
			lost = append(lost, OpenSequence{ID: e.id, Lost: true})
		}
	}
	return lost, nil
}

// OpenSequences: the records in .zone/sequences in the order of their
// ids, but folders without intent.json (errNoIntent: the start
// removes them); none where the folder isn't there. An error wrapping
// storage.ErrSequenceUnread where it is there and can't be listed: never
// read as "none".
func (st *Store) OpenSequences() ([]OpenSequence, error) {
	entries, err := st.sequenceEntries()
	if err != nil {
		return nil, fmt.Errorf("the open sequences in %s can't be listed: %w: %w", st.StatePath(sequencesFolder), err, storage.ErrSequenceUnread)
	}
	var open []OpenSequence
	for e := range entries {
		switch {
		case errors.Is(e.err, errNoIntent):
		case e.err != nil:
			open = append(open, OpenSequence{ID: e.id, Unreadable: true})
		default:
			open = append(open, st.openSpace(e.in))
		}
	}
	return open, nil
}

// openSpace: the space's intent in as OpenSequences lists it: the key
// deleted for good and whether something is there.
func (st *Store) openSpace(in *sequenceIntent) OpenSequence {
	f := in.space
	taken, err := st.eraseKeyTaken(in)
	return OpenSequence{ID: f.ID, At: f.At, Stage: f.Stage, Erase: string(f.Key), KeyTaken: taken || err != nil}
}

// liveSequences: the stores of each change across stores landing now, by its
// id; none named: which can't be told, so it may be any. Its own lock.
type liveSequences struct {
	mu     sync.Mutex
	stores map[string][]storage.StoreKey
}

// sequenceLanding: the sequence id noted as landing in stores now; the func
// notes it done.
func (st *Store) sequenceLanding(id string, stores []storage.StoreKey) (done func()) {
	st.live.mu.Lock()
	defer st.live.mu.Unlock()
	if st.live.stores == nil {
		st.live.stores = map[string][]storage.StoreKey{}
	}
	st.live.stores[id] = stores
	return func() {
		st.live.mu.Lock()
		defer st.live.mu.Unlock()
		delete(st.live.stores, id)
	}
}

// sequenceStores: the stores l's rels lie in, for sequenceLanding; none where
// one can't be told.
func (st *Store) sequenceStores(l Landing) []storage.StoreKey {
	also, err := st.pathRels(l.Message, append(slices.Clip(l.Paths), l.Also...))
	if err != nil {
		return nil
	}
	keys, err := st.spacesOf(landingRels(storage.Landing{Writes: l.Writes, Expect: l.Expect, Also: also}))
	if err != nil {
		return nil
	}
	return keys
}

// SequenceRunning: whether a change across stores that touches the store key,
// or may, is landing now, in this process: no command runs one beside it.
func (st *Store) SequenceRunning(key storage.StoreKey) bool {
	st.live.mu.Lock()
	defer st.live.mu.Unlock()
	for _, stores := range st.live.stores {
		if len(stores) == 0 || slices.Contains(stores, key) {
			return true
		}
	}
	return false
}

// sequenceLive: whether the change across stores id is landing now, in this
// process.
func (st *Store) sequenceLive(id string) bool {
	st.live.mu.Lock()
	defer st.live.mu.Unlock()
	_, live := st.live.stores[id]
	return live
}
