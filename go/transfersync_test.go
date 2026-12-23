package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/store"
)

// transferSyncSeen swaps atomicfile.SyncFile till the test ends for seen,
// one call at a time.
func transferSyncSeen(t *testing.T, seen func(path string) error) {
	var mu sync.Mutex
	was := atomicfile.SyncFile
	atomicfile.SyncFile = func(f *os.File) error {
		mu.Lock()
		defer mu.Unlock()
		return seen(f.Name())
	}
	t.Cleanup(func() { atomicfile.SyncFile = was })
}

// An import has the wiki whole on disk in its stage, the repositories' own
// files too, before it moves anything, and the names it moved before the
// stage goes; one that can't be synced moves nothing. A stage whose going
// can't be synced is put back, so that the next import starts over. With
// ZONE_SYNC off only its list is synced.
func TestImportSyncsTheWikiBeforeItsMoved(t *testing.T) {
	file := transferSpacesExport(t, transferSpacesWiki(t, nil))
	prepared := func(on bool) (r *importRun, data string, names []string) {
		transferSyncSeen(t, func(string) error { return nil })
		data = filepath.Join(t.TempDir(), "w")
		r, wk := movePrepared(t, file, data)
		if r.sync != wk.Store.Cfg.Sync {
			t.Error("the import doesn't follow ZONE_SYNC")
		}
		r.sync = on
		names, err := r.toMove()
		if err != nil {
			t.Fatal(err)
		}
		return r, data, names
	}
	broken := errors.New("the disk refuses")

	r, data, names := prepared(true)
	var synced []string
	transferSyncSeen(t, func(path string) error { synced = append(synced, path); return nil })
	if err := r.beginMove(data, names); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"main/.git/HEAD", "main/.git/config", "main/.git/objects", "main/.git/refs/heads", "main", ".zone", "."} {
		if !slices.Contains(synced, filepath.Join(r.wiki, rel)) {
			t.Errorf("%s isn't synced before the move", rel)
		}
	}
	steps := r.moveSteps(data, names)
	for _, step := range steps[:len(names)] {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	synced = nil
	transferSyncSeen(t, func(path string) error {
		if _, err := os.Lstat(r.wiki); err != nil {
			t.Errorf("%s synced once the stage is emptied", path)
		}
		synced = append(synced, path)
		return nil
	})
	if err := steps[len(names)](); err != nil || !slices.Contains(synced, data) || !slices.Contains(synced, filepath.Join(data, ".zone")) {
		t.Errorf("%v, synced %q after the moves", err, synced)
	}
	transferSyncSeen(t, func(string) error { return broken })
	if err := steps[len(names)+1](); !errors.Is(err, broken) {
		t.Errorf("the stage's going unsynced: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(r.stage, moveListName)); err != nil {
		t.Errorf("the stage isn't put back: %v", err)
	}

	r, data, names = prepared(true)
	transferSyncSeen(t, func(path string) error {
		if strings.HasSuffix(path, "/main/.git/HEAD") {
			return broken
		}
		return nil
	})
	if err := r.beginMove(data, names); !errors.Is(err, broken) || r.moving {
		t.Errorf("unsynced: %v, moving %v", err, r.moving)
	}

	r, data, names = prepared(false)
	transferSyncSeen(t, func(path string) error {
		if strings.HasPrefix(path, filepath.Join(data, store.ImportDirName, "wiki")+"/") {
			t.Errorf("%s synced with ZONE_SYNC off", path)
		}
		return nil
	})
	if err := r.beginMove(data, names); err != nil {
		t.Error(err)
	}
}
