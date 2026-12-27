// What Zonewiki's own folder keeps of a space beside the space's folder and
// its file, dropped when the space is deleted for good (spaceerase.go; the
// spaces' DropSpacePlaces calls it, and those of the packages above): the
// pairings of its moves. They go by the key alone, as the space is gone by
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
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/storage"
)

// DropSpaceMoves: the pairings of the moves that took pages out of the
// space key or into it (MovePairing) deleted, and forgotten: a move whose
// pairing is missing is shown without its other name. One that can't be
// read, or names no store, is an error and stays, the others looked at all
// the same. The folder is synced even where nothing went: a run before may
// have failed at that. Called with the page lock held, under which a move
// is written.
func (st *Store) DropSpaceMoves(key storage.StoreKey) error {
	dir := st.StatePath(movesFolder)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("the moves' pairings can't be listed: %w", err)
	}
	st.moves.Lock()
	defer st.moves.Unlock()
	var errs []error
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".json" {
			continue
		}
		path := filepath.Join(dir, e.Name())
		var p MovePairing
		b, err := os.ReadFile(path)
		if err == nil {
			err = json.Unmarshal(b, &p)
		}
		if err == nil && (p.From.Store == "" || p.To.Store == "") {
			err = errors.New("it names no store")
		}
		if err == nil {
			if p.From.Store != key && p.To.Store != key {
				continue
			}
			err = os.Remove(path)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("the move's pairing %s/%s can't be read or deleted: %w", movesFolder, e.Name(), atomicfile.WithoutPath(err)))
			continue
		}
		delete(st.moves.by, path)
	}
	if err := atomicfile.SyncDirs(st.Cfg.Data, dir); err != nil {
		errs = append(errs, fmt.Errorf("the folder of the moves' pairings can't be synced: %w", atomicfile.WithoutPath(err)))
	}
	return errors.Join(errs...)
}
