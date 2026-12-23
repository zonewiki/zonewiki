// How an import moves the wiki it made in its stage into the wiki's folder,
// so that one cut off anywhere is started over by the next, and nothing
// somebody else wrote there goes with it (How an import is made in
// docs/spec/deployment.md): a list of the names it moves, written before
// the first and gone only with the stage.

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/wikiarchive"
)

const (
	// moveListName: the list in the stage: the names in the wiki's folder
	// the import moves something to, as JSON.
	moveListName = "moving.json"
	// movedStageName: what the stage is called in .zone/ once all is in
	// place, for the moment until it is removed: left by a stop there, it
	// is nothing's.
	movedStageName = "import-moved"
)

// toMove: the names in the wiki's folder the wiki in the stage is moved
// to, in the order it is (moveOrder); its .zone, which is there already
// with the settings lock's file in it, entry by entry.
func (r *importRun) toMove() ([]string, error) {
	entries, err := os.ReadDir(r.wiki)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, name := range moveOrder(entries) {
		if name != people.StateDirName {
			names = append(names, name)
			continue
		}
		inner, err := os.ReadDir(filepath.Join(r.wiki, name))
		if err != nil {
			return nil, err
		}
		for _, e := range inner {
			names = append(names, name+"/"+e.Name())
		}
	}
	return names, nil
}

// syncMoved: names' folders in the wiki's folder data on disk, where the
// wiki syncs what it writes.
func (r *importRun) syncMoved(data string, names ...string) error {
	if !r.sync {
		return nil
	}
	paths := make([]string, len(names))
	for i, name := range names {
		paths[i] = filepath.Join(data, filepath.FromSlash(name))
	}
	return atomicfile.SyncDirs(data, paths...)
}

// beginMove: the wiki in the stage on disk whole, where the wiki syncs what
// it writes (its git doesn't sync), then the list of names written, on disk
// before anything is moved, and the import moving from here on: a failure or a stop keeps the stage.
func (r *importRun) beginMove(data string, names []string) error {
	b, err := json.Marshal(names)
	if err != nil {
		return err
	}
	if r.sync {
		if err := atomicfile.SyncTree(r.wiki); err != nil {
			return err
		}
	}
	path := filepath.Join(r.stage, moveListName)
	if err := atomicfile.WriteDurable(path, string(b)+"\n", 0o600); err != nil {
		return err
	}
	if err := atomicfile.SyncDirs(data, path); err != nil { // the stage's own name too
		return err
	}
	r.moving = true
	return nil
}

// moveSteps: what moves the wiki into its folder data, step by step: each
// of names, unless something is there by now (a rename puts one file in
// place of another without a word), then their names synced (syncMoved) and
// the stage emptied but for the
// list, then the stage with the list out of its place by one rename (so no
// stop leaves a stage without its list) and that synced: a power cut that
// brought the list back would have the next import take the wiki away, with
// what was saved in it since; where it can't be, the stage is put back, so
// that the next import may. Then what that left removed.
func (r *importRun) moveSteps(data string, names []string) []func() error {
	var steps []func() error
	for _, name := range names {
		steps = append(steps, func() error {
			to := filepath.Join(data, filepath.FromSlash(name))
			if _, err := os.Lstat(to); err == nil {
				return fmt.Errorf("something wrote %s into %s during the import. Move that away", name, data)
			} else if !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			return os.Rename(filepath.Join(r.wiki, filepath.FromSlash(name)), to)
		})
	}
	moved := filepath.Join(data, people.StateDirName, movedStageName)
	return append(steps,
		func() error {
			if err := r.syncMoved(data, names...); err != nil {
				return err
			}
			return emptyStage(r.stage)
		},
		func() error {
			if err := os.Rename(r.stage, moved); err != nil {
				return err
			}
			if err := r.syncMoved(data, people.StateDirName+"/"+movedStageName); err != nil {
				return errors.Join(err, os.Rename(moved, r.stage))
			}
			return nil
		},
		func() error {
			_ = os.RemoveAll(moved) // the wiki is whole without it
			return nil
		})
}

// emptyStage: all that is in the stage removed, but the list.
func emptyStage(stage string) error {
	entries, err := os.ReadDir(stage)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Name() == moveListName {
			continue
		}
		if err := os.RemoveAll(filepath.Join(stage, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// notMovedIn: those of others, what lies in the wiki's folder beside the
// stage, that aren't the import's that left the stage: each not on its list
// (moveListName), and each on it that the stage still holds, which lay in
// the move's way. All of them without a list (nothing was moved yet, or an
// older Zonewiki's import) or with one that can't be read. What was written
// after the move began at a name that had been moved, or inside what had,
// can't be told from the import's.
func notMovedIn(stage string, others []string) []string {
	b, err := os.ReadFile(filepath.Join(stage, moveListName))
	if err != nil {
		return others
	}
	var names []string
	if json.Unmarshal(b, &names) != nil {
		return others
	}
	return slices.DeleteFunc(slices.Clone(others), func(name string) bool {
		_, err := os.Lstat(filepath.Join(stage, wikiarchive.Top, filepath.FromSlash(name)))
		return slices.Contains(names, name) && errors.Is(err, fs.ErrNotExist)
	})
}

// startOver: what an import that didn't finish left in the wiki's folder
// data removed: others, what it moved there (notMovedIn), the last moved
// first, so that the format file goes after the spaces' folders; then the
// stage, its list before the rest, as from there on what lies beside it is
// somebody's.
func startOver(data string, others []string) error {
	for _, name := range slices.Backward(others) {
		if err := os.RemoveAll(filepath.Join(data, filepath.FromSlash(name))); err != nil {
			return err
		}
	}
	stage := filepath.Join(data, store.ImportDirName)
	if err := os.Remove(filepath.Join(stage, moveListName)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.RemoveAll(stage)
}
