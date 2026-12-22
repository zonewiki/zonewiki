// A space deleted for good in a store that keeps the wiki whole (SQLite;
// spaceerase.go): whose rows go is told from the boundaries the moves of
// spaces left (SpacePast), never from a name alone, as an earlier space's
// past may lie at the same key and a shared one's at another. Where the
// past can't be told exactly the deletion is refused before its intent,
// nothing written (spaceErasable); the intent keeps the past.

package store

import (
	"context"
	"fmt"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
)

// eraseSpaceEntries: EraseSpaceStore in a store that keeps the wiki
// whole: the entries and the past of the space of in deleted in one
// transaction, tried again while the store is busy: the past its intent
// keeps (spaceErasure, WriteSpaceIntent) at every run, never worked out
// again, as the first run deletes the boundaries that tell it from an
// earlier space's. Refused where the intent keeps none.
func (st *Store) eraseSpaceEntries(in *sequenceIntent) error {
	if _, err := st.eraseSpaceRows(in); err != nil {
		return err
	}
	return st.landStep(stepEraseFolder, Landing{})
}

// clearSpaceRows: EraseSpaceBytes in a store that keeps the wiki whole:
// the rows deleted once more, as a power cut may have lost that since the
// stage was noted, then what they held cleared out of the store's files.
func (st *Store) clearSpaceRows(in *sequenceIntent) error {
	m, err := st.eraseSpaceRows(in)
	if err != nil {
		return err
	}
	if err := m.ClearErased(context.Background()); err != nil { // it waits for a busy store itself
		return fmt.Errorf("what the deleted space %q held isn't all cleared, its deletion is kept open: %w", in.space.Erase.Past.Key, err)
	}
	return st.landStep(stepEraseBytes, Landing{})
}

// eraseSpaceRows: eraseSpaceEntries' transaction, and the store it ran in.
func (st *Store) eraseSpaceRows(in *sequenceIntent) (storage.SpaceMover, error) {
	if in.space.Erase.Past == nil {
		return nil, fmt.Errorf("the space's intent %s doesn't say which versions are the space's: nothing deleted", in.space.ID)
	}
	e := *in.space.Erase.Past
	e.Said = commitwords.OthersErased.Say()
	s, _ := st.pagesOpened()
	m, ok := storage.SpaceMoverOf(s)
	if !ok {
		return nil, fmt.Errorf("the pages' store isn't open: %q not deleted", e.Key)
	}
	_, err := landTried(func() (storage.Landed, error) { return storage.Landed{}, m.EraseSpace(context.Background(), e) })
	return m, err
}

// spaceErasure: what goes with the space at key, whose half (the made
// space Make private ended it from) is half, "" for none: its past
// (SpacePast), or, where a made space was left by its past (a half whose
// private space is nowhere any more), the past of the space it went to
// (halfPast). Refused where a boundary of it leaves the key the walk is
// at: a move back was lost, or the name was given again, and what lies
// before it may be another space's; and where half isn't the half
// (halfOf).
func (st *Store) spaceErasure(key, half storage.StoreKey) (*storage.SpaceErasure, error) {
	s, ok := st.pagesOpened()
	if !ok {
		return nil, fmt.Errorf("the pages' store isn't open, so the past of %q can't be told: not deleted", key)
	}
	head, err := s.Head(context.Background()) // before the boundaries: nothing landed after it goes
	if err != nil {
		return nil, err
	}
	past, err := st.SpacePast(key)
	if err == nil && past.Left != "" && !privateKey(key) {
		past, err = st.halfPast(key, past)
	}
	if err != nil {
		return nil, err
	}
	for i, b := range past.Passed {
		if b.New != past.Stretches[i].Key {
			return nil, fmt.Errorf("the past of the space %q can't be told from another's: the version %s moved it from %q to %q, "+
				"and none before the next move brought it back: not deleted, nothing written", key, b.Version, b.Old, b.New)
		}
	}
	if err := st.halfOf(key, half, past); err != nil {
		return nil, err
	}
	return &storage.SpaceErasure{Key: key, Head: head, Stretches: past.Stretches, Passed: past.Passed}, nil
}

// halfPast: the past of the half key, a made space whose newest boundary
// leaves it (left: SpacePast of key): the past of the private space it
// went to. Refused where that one is still a space (its file, or anything
// at its key) or went on to another key, and where anything was at key
// since: then it is no half, or a new space of the name.
func (st *Store) halfPast(key storage.StoreKey, left SpacePast) (SpacePast, error) {
	refused := func(why string) (SpacePast, error) {
		return SpacePast{}, fmt.Errorf("the space %q was moved to %q, %s: not deleted, nothing written", key, left.Left, why)
	}
	past, err := st.SpacePast(left.Left)
	if err != nil {
		return SpacePast{}, err
	}
	if len(past.Passed) == 0 || past.Passed[0].Old != key {
		return refused("which has moved on since")
	}
	if there, err := st.privateSpaceThere(left.Left); err != nil {
		return SpacePast{}, err
	} else if there {
		return refused("which is a space still: delete that one")
	}
	if used, err := st.spaceUsedSince(key, past.Passed[0].Version); err != nil {
		return SpacePast{}, err
	} else if used {
		return refused("and something was written there since, whose it is can't be told")
	}
	return past, nil
}

// privateSpaceThere: whether the private space of the store key key is
// one still: its space file is there, or it holds an entry. An error
// where either can't be told.
func (st *Store) privateSpaceThere(key storage.StoreKey) (bool, error) {
	there, err := people.PrivateSpaceFileThere(st.Cfg.Data, string(key))
	switch {
	case err != nil:
		return false, fmt.Errorf("whether %q is a space still can't be told: %w", key, err)
	case there:
		return true, nil
	}
	return st.SpaceHeld(key)
}

// halfOf: nil where half ("": none said) is the made space the space at
// key, whose past is past, was made private from by its newest move, and
// nothing was at half's key since; or where nothing ever was there (an
// empty one, or this deletion done before). Else refused: what lies there
// would stay, or is another space's.
func (st *Store) halfOf(key, half storage.StoreKey, past SpacePast) error {
	if half == "" {
		return nil
	}
	var since storage.Version
	if len(past.Passed) > 0 {
		since = past.Passed[0].Version
	}
	if past.Left != "" || since != "" && past.Passed[0].Old != half {
		return fmt.Errorf("the space %q wasn't made private from %q by its last move: not deleted, nothing written", key, half)
	}
	used, err := st.spaceUsedSince(half, since)
	if err == nil && used {
		err = fmt.Errorf("the space %q holds something, now or in its past, that no recorded move says is %q's: not deleted, nothing written", half, key)
	}
	return err
}

// spaceUsedSince: whether anything is at key now, or a version after
// since ("": any) changed anything there. An error where that can't be
// told.
func (st *Store) spaceUsedSince(key storage.StoreKey, since storage.Version) (bool, error) {
	if held, err := st.SpaceHeld(key); err != nil || held {
		return held, err
	}
	s, ok := st.pagesOpened()
	if !ok {
		return false, fmt.Errorf("the pages' store isn't open, so the past of %q can't be told", key)
	}
	used := false
	err := s.Log(context.Background(), storage.LogAsk{In: storage.Under(string(key)), After: since, Max: 1}, func(storage.Change) bool {
		used = true
		return false
	})
	return used, err
}

// SpaceHeld: whether the space of the store key key holds anything where
// the wiki keeps it: its folder on disk (folderThere), or, in a store
// that keeps the wiki whole, an entry under it. An error where that can't
// be told, wrapping syscall.ENOTDIR where something other than a folder
// is there: never read as nothing there.
func (st *Store) SpaceHeld(key storage.StoreKey) (bool, error) {
	if openStore == nil {
		return folderThere(keyDir(st.Cfg.Data, key))
	}
	es, err := st.spaceEntries(key)
	return len(es) > 0, err
}

// spaceEntries: every entry under the store key key in the store that
// keeps the wiki whole; an error where it isn't open or can't list them
// all, never fewer.
func (st *Store) spaceEntries(key storage.StoreKey) ([]storage.Entry, error) {
	s, ok := st.pagesOpened()
	if !ok {
		return nil, fmt.Errorf("the pages' store isn't open, so what %s holds can't be told", key)
	}
	var es []storage.Entry
	err := s.Files().Entries(context.Background(), storage.Under(string(key)), func(e storage.Entry) bool {
		es = append(es, e)
		return true
	})
	if err != nil {
		return nil, fmt.Errorf("what %s holds couldn't all be listed: %w", key, err)
	}
	return es, nil
}
