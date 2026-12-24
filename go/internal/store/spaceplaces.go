// What Zonewiki's own folder keeps of a space beside the space's folder and
// its file, dropped when the space is deleted for good (spaceerase.go; the
// spaces' DropSpacePlaces calls all of them, and those of the packages
// above): the pairings of its moves, its rule in the redirect table and the
// folders an adopt of its key replaced. Each goes by the key alone, as the
// space is gone by then, and may run again. An error names no page of
// the space: neither do its paths (withoutPath).

package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// withoutPath: err without the path it is of, which may name a page.
func withoutPath(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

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
			errs = append(errs, fmt.Errorf("the move's pairing %s/%s can't be read or deleted: %w", movesFolder, e.Name(), withoutPath(err)))
			continue
		}
		delete(st.moves.by, path)
	}
	if err := atomicfile.SyncDirs(st.Cfg.Data, dir); err != nil {
		errs = append(errs, fmt.Errorf("the folder of the moves' pairings can't be synced: %w", withoutPath(err)))
	}
	return errors.Join(errs...)
}

// BlockSpaceRedirects: the rules of the redirect table that lead to the
// space key made blocking ones (place.BlockRedirects), the other lines as
// they are. A table that isn't one is an error and stays; the table in
// memory (MovedTo) blocks them whatever the file's write says, so an old
// address never leads into the next space of the name. Called with the
// page lock held: nothing else writes the table while the wiki runs.
func (st *Store) BlockSpaceRedirects(key storage.StoreKey) error {
	if table := st.redirects.Load(); table != nil {
		blocked := table.Blocked(string(key))
		st.redirects.Store(&blocked)
	}
	path := st.StatePath(place.RedirectsName)
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil {
		var changed bool
		if b, changed, err = place.BlockRedirects(b, string(key)); err == nil && changed {
			err = atomicfile.WriteDurable(path, string(b), 0)
		}
	}
	if err != nil {
		return fmt.Errorf("the redirect table (%s) can't be read or written: %w", place.RedirectsName, withoutPath(err))
	}
	return nil
}

// DropSpaceArchives: the folders 0.9.0's adopt of the space key replaced
// (archiveOf) deleted, each a folder in the archives' own, no link
// followed and nothing mounted emptied (mountBelow). left: the names that
// fit key but another space's key too (place.DashedKeyAnothers), or are no
// folder: whose they are can't be told, so they stay, for the caller to
// say. An error where one can't be deleted, the others deleted all the
// same. The folder is synced as DropSpaceMoves does.
func (st *Store) DropSpaceArchives(key storage.StoreKey) (left []string, err error) {
	dir := st.StatePath("archive", "adopted") // where 0.9.0 kept them
	for _, at := range []string{filepath.Dir(dir), dir} {
		switch fi, err := os.Lstat(at); {
		case errors.Is(err, fs.ErrNotExist):
			return nil, nil
		case err != nil:
			return nil, fmt.Errorf("the adopted spaces' archives can't be looked at: %w", err)
		case !fi.IsDir():
			return nil, fmt.Errorf("%s is no folder but a link or a file: nothing in it is deleted", at)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("the adopted spaces' archives can't be listed: %w", err)
	}
	var errs []error
	for _, e := range entries {
		if !archiveOf(key, e.Name()) {
			continue
		}
		if !e.IsDir() || place.DashedKeyAnothers(string(key)) {
			left = append(left, e.Name())
			continue
		}
		path := filepath.Join(dir, e.Name())
		if mountBelow(path) != nil {
			errs = append(errs, fmt.Errorf("the archive %s isn't deleted: not all of it can be read, or another disk or folder is mounted in it", path))
			continue
		}
		if err := os.RemoveAll(path); err != nil {
			errs = append(errs, fmt.Errorf("the archive %s can't be deleted: %w", path, withoutPath(err)))
		}
	}
	if err := atomicfile.SyncDirs(st.Cfg.Data, dir); err != nil {
		errs = append(errs, fmt.Errorf("the folder of the adopted spaces' archives can't be synced: %w", withoutPath(err)))
	}
	return left, errors.Join(errs...)
}
