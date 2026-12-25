package shared

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A change that couldn't be written isn't said kept when it is asked again
// and changes nothing any more: that try writes it, or says that it couldn't.
func TestAChangeOfWatchesNotWrittenIsWrittenWhenAskedAgain(t *testing.T) {
	sh := testShared(t, nil)
	watch := func(keys ...string) bool {
		return sh.ChangeWatches("alice", func(w *Watched) (changed bool) {
			for _, key := range keys {
				if _, has := w.Watch[key]; !has {
					w.Watch[key], changed = 1, true
				}
			}
			return changed
		})
	}
	if !watch("main/a") {
		t.Fatal("not kept")
	}
	path := sh.WatchPath("alice")
	blocks := filepath.Join(path, "x") // a folder in the file's place
	if err := errors.Join(os.Remove(path), os.MkdirAll(blocks, 0o755)); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if watch("main/a", "main/b") {
			t.Error("said kept while it can't be written")
		}
	}
	if err := errors.Join(os.Remove(blocks), os.Remove(path)); err != nil {
		t.Fatal(err)
	}
	if !watch("main/a", "main/b") {
		t.Error("not kept once it can be")
	}
	if w, err := ReadWatched(path); err != nil || len(w.Watch) != 2 {
		t.Errorf("the file has %+v, %v", w, err)
	}
}
