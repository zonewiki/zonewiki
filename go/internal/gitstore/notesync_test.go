package gitstore

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/plaintest"
)

// noteSyncOf: the sync of a repository's note that has a line, its folder in
// *root, where answer says how a sync of the note at path goes. Not for a
// test in parallel: it swaps atomicfile.SyncFile.
func noteSyncOf(t *testing.T, answer func(path string) error) (n *NoteSync, root *string) {
	t.Helper()
	plaintest.Alone(t)
	first := noteSyncFolder(t)
	n = &NoteSync{Dir: func() string { return *root }, Space: "dev", Unsure: new(atomic.Bool)}
	was := atomicfile.SyncFile
	t.Cleanup(func() { noteSyncEnds(t, n); atomicfile.SyncFile = was })
	atomicfile.SyncFile = func(f *os.File) error {
		if filepath.Base(f.Name()) != savedNoteName {
			return nil
		}
		return answer(f.Name())
	}
	return n, &first
}

// noteSyncFolder: a repository's folder with a saved note of one line.
func noteSyncFolder(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git", savedNoteName), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

// noteSyncRuns: whether a sync of n runs or is due.
func noteSyncRuns(n *NoteSync) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.running
}

// noteSyncEnds waits till no sync of n runs or is due.
func noteSyncEnds(t *testing.T, n *NoteSync) {
	t.Helper()
	for end := time.Now().Add(time.Minute); noteSyncRuns(n); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the note's sync goes on for a minute")
		}
	}
}

// Soon waits for no sync, and the lines closed while one runs cost one more,
// after it; one runs from the first Soon to the last sync's end.
func TestNoteSyncSoonWaitsForNone(t *testing.T) {
	began, release := make(chan bool, 100), make(chan bool)
	n, _ := noteSyncOf(t, func(string) error { began <- true; <-release; return nil })
	if noteSyncRuns(n) {
		t.Error("a sync runs before a line was closed")
	}
	asked := make(chan bool)
	go func() {
		defer close(asked)
		n.Soon()
		select {
		case <-began:
		case <-release: // given up below
			t.Error("no sync began")
			return
		}
		if !noteSyncRuns(n) {
			t.Error("no sync runs while one does")
		}
		for range 10 {
			n.Soon()
		}
	}()
	select {
	case <-asked:
	case <-time.After(10 * time.Second):
		t.Error("Soon waits for the sync")
	}
	time.Sleep(20 * time.Millisecond) // one started beside it would begin by then
	if more := len(began); more != 0 {
		t.Errorf("%d syncs beside the one that runs", more)
	}
	close(release)
	<-asked
	noteSyncEnds(t, n)
	if more := len(began); more != 1 {
		t.Errorf("ten lines closed during a sync cost %d more, want 1", more)
	}
}

// A failed sync is remembered in Unsure and logged, the first till one
// succeeds; a note that went away while it was looked at is neither a failure
// nor a success.
func TestNoteSyncFailureIsSaidOnce(t *testing.T) {
	broken, gone := errors.New("the disk refuses"), &fs.PathError{Op: "sync", Path: savedNoteName, Err: fs.ErrNotExist}
	var answer error
	n, _ := noteSyncOf(t, func(string) error { return answer })
	const line = `Zonewiki: git: the end of the last save in the space "dev" may not be on disk yet (the save itself is): the saved note not synced: the disk refuses` + "\n"
	for i, c := range []struct {
		answer error
		logged string
	}{{gone, ""}, {broken, line}, {broken, ""}, {gone, ""}, {broken, ""}, {nil, ""}, {broken, line}} {
		answer = c.answer
		n.Unsure.Store(false)
		said := plaintest.StderrOf(t, func() { n.Soon(); noteSyncEnds(t, n) })
		if unsure := n.Unsure.Load(); said != c.logged || unsure != (c.answer == broken) {
			t.Errorf("sync %d, %v: logged %q, want %q; unsure %v", i, c.answer, said, c.logged, unsure)
		}
	}
}

// The folder is asked before each sync, also one due while another runs: the
// wiki's may be another by then.
func TestNoteSyncAsksForTheFolderEachTime(t *testing.T) {
	then := noteSyncFolder(t)
	var synced []string
	var n *NoteSync
	var root *string
	n, root = noteSyncOf(t, func(path string) error {
		if synced = append(synced, path); len(synced) == 1 {
			*root = then
			n.Soon()
		}
		return nil
	})
	first := *root
	n.Soon()
	noteSyncEnds(t, n)
	want := []string{filepath.Join(first, ".git", savedNoteName), filepath.Join(then, ".git", savedNoteName)}
	if !slices.Equal(synced, want) {
		t.Errorf("synced %q, want %q", synced, want)
	}
}
