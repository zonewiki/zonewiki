// A space deleted for good in a store that keeps the wiki whole (SQLite;
// spaceerase.go): its rows are told by its key, which it had all its life:
// an earlier space's of the name went with that one's deletion. The intent
// keeps the version the deletion began at (eraseHead).

package store

import (
	"context"
	"fmt"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
)

// eraseSpaceEntries: EraseSpaceStore in a store that keeps the wiki
// whole: the entries and the history of the space of in deleted in one
// transaction, tried again while the store is busy. Refused where the
// intent doesn't say the version it began at.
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
	er, err := st.eraseSpaceRows(in)
	if err != nil {
		return err
	}
	if err := er.ClearErased(context.Background()); err != nil { // it waits for a busy store itself
		return fmt.Errorf("what the deleted space %q held isn't all cleared, its deletion is kept open: %w", in.space.Key, err)
	}
	return st.landStep(stepEraseBytes, Landing{})
}

// eraseSpaceRows: eraseSpaceEntries' transaction, and the store it ran in.
func (st *Store) eraseSpaceRows(in *sequenceIntent) (storage.SpaceEraser, error) {
	if in.space.Erase.Head == nil {
		return nil, fmt.Errorf("the space's intent %s doesn't say at which version it began: nothing deleted", in.space.ID)
	}
	e := storage.SpaceErasure{Key: in.space.Key, Head: *in.space.Erase.Head, Said: string(commitwords.OthersErased.Say())}
	s, _ := st.pagesOpened()
	er, ok := storage.SpaceEraserOf(s)
	if !ok {
		return nil, fmt.Errorf("the pages' store isn't open: %q not deleted", e.Key)
	}
	_, err := landTried(func() (storage.Landed, error) { return storage.Landed{}, er.EraseSpace(context.Background(), e) })
	if err != nil {
		err = fmt.Errorf("%w. Where that can't be mended, remove the folder %s/%s/%s and delete the space again; "+
			"past the stage %q its rows are gone, and what they held may then stay in %s",
			err, people.StateDirName, sequencesFolder, in.space.ID, SpaceStageStart, DBName)
	}
	return er, err
}

// eraseHead: the newest version as the deletion of the space at key begins.
func (st *Store) eraseHead(key storage.StoreKey) (storage.Version, error) {
	s, ok := st.pagesOpened()
	if !ok {
		return "", fmt.Errorf("the pages' store isn't open: %q not deleted, nothing written", key)
	}
	return s.Head(context.Background())
}
