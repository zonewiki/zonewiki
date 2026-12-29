// What Zonewiki's own folder keeps of a space beside the space's folder and
// its file, dropped when the space is deleted for good (spaceerase.go; the
// spaces' DropSpacePlaces calls it, and those of the packages above): the
// pairings of its moves and the notes of those cut off. They go by the key alone, as the space is gone by
// then, and the drop may run again. An error names no page of the space:
// neither do its paths (atomicfile.WithoutPath).

package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/storage"
)

// DropSpaceMoves: the pairings of the moves that took pages out of the
// space key or into it (MovePairing) deleted, and forgotten: a move whose
// pairing is missing is shown without its other name. So are the notes of
// moves cut off (OpenMove) that name a page or a task of the space, each
// whole, though it may name some of two other spaces too. One that can't be
// read, or names no store, is an error and stays, the others looked at all
// the same. The folders are synced even where nothing went: a run before may
// have failed at that. Called with the page lock held, under which a move's
// pairing is written.
func (st *Store) DropSpaceMoves(key storage.StoreKey) error {
	st.moves.Lock()
	defer st.moves.Unlock()
	return errors.Join(
		st.dropMoveFiles(st.StatePath(movesFolder), "pairing", func(id string) (bool, error) {
			var p MovePairing
			b, err := os.ReadFile(st.StatePath(movesFolder, id+".json"))
			if err == nil {
				err = json.Unmarshal(b, &p)
			}
			if err == nil && (p.From.Store == "" || p.To.Store == "") {
				err = errors.New("it names no store")
			}
			return p.From.Store == key || p.To.Store == key, err
		}),
		st.dropMoveFiles(st.StatePath(movesFolder, openMovesFolder), "note", func(id string) (bool, error) {
			o, err := st.readOpenMove(id)
			if errors.Is(err, fs.ErrNotExist) { // its move, of other spaces, has returned since
				return false, nil
			}
			return st.openMoveNames(o, key), err
		}))
}

// dropMoveFiles: DropSpaceMoves in dir, a folder of .zone whose files are each a
// move's what (its pairing, its note): those deleted that of says, by the
// move's id, are the space's. st.moves is held.
func (st *Store) dropMoveFiles(dir, what string, of func(id string) (bool, error)) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("the moves' %ss can't be listed: %w", what, atomicfile.WithoutPath(err))
	}
	var errs []error
	for _, e := range entries {
		id, isMove := strings.CutSuffix(e.Name(), ".json")
		if !isMove {
			continue
		}
		path := filepath.Join(dir, e.Name())
		drop, err := of(id)
		if err == nil && drop {
			err = os.Remove(path)
		}
		switch {
		case err != nil:
			rel, _ := filepath.Rel(st.Cfg.Data, path)
			errs = append(errs, fmt.Errorf("the move's %s %s can't be read or deleted: %w", what, rel, atomicfile.WithoutPath(err)))
		case drop:
			delete(st.moves.by, path)
		}
	}
	if err := atomicfile.SyncDirs(st.Cfg.Data, dir); err != nil {
		errs = append(errs, fmt.Errorf("the folder of the moves' %ss can't be synced: %w", what, atomicfile.WithoutPath(err)))
	}
	return errors.Join(errs...)
}
