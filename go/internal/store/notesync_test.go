package store

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"zonewiki/internal/atomicfile"
)

// noteSyncStore: a wiki that syncs, its files' syncs none but closed's,
// which answers for the saved note's where its last line is closed: the
// background's alone, as long as no save runs beside it.
func noteSyncStore(t *testing.T, closed func() error) *Store {
	t.Helper()
	st := scannedStore(t, true)
	st.Cfg.Sync = true
	if err := st.makeStore("dev"); err != nil {
		t.Fatal(err)
	}
	var ended atomic.Int64 // read once idle: every sync's read of SyncFile is before it for the race detector
	setAlone(t, &atomicfile.SyncFile, func(f *os.File) error {
		defer ended.Add(1)
		if filepath.Base(f.Name()) != "zonewiki-saved" {
			return nil
		}
		b, err := os.ReadFile(f.Name())
		if lines := bytes.Split(bytes.TrimSpace(b), []byte("\n")); err != nil || !bytes.Contains(lines[len(lines)-1], []byte(`"made"`)) {
			return err
		}
		return closed()
	})
	t.Cleanup(func() { noteSyncIdle(t); ended.Load() }) // before SyncFile is put back
	return st
}

// noteSyncIdle waits till no sync of a note runs or is due: no goroutine of
// one is left, as the goroutines' stacks say.
func noteSyncIdle(t *testing.T) {
	t.Helper()
	buf := make([]byte, 4<<20)
	for end := time.Now().Add(time.Minute); ; time.Sleep(time.Millisecond) {
		if !bytes.Contains(buf[:runtime.Stack(buf, true)], []byte("gitstore.(*NoteSync).")) {
			return
		}
		if time.Now().After(end) {
			t.Fatal("the note's sync goes on for a minute")
		}
	}
}

// noteSyncSave: dev/p.md saved as a new version.
func noteSyncSave(t *testing.T, st *Store, text string) {
	t.Helper()
	if d, err := madeLand(t, st, "dev/p.md", text); err != nil || d.Version == "" {
		t.Errorf("%q: %+v, %v", text, d, err)
	}
}

// No save waits for the sync of the line that closed one, and the saves
// made while one runs cost one more, after them.
func TestNoteSyncDelaysNoSave(t *testing.T) {
	began, release := make(chan bool, 100), make(chan bool)
	st := noteSyncStore(t, func() error { began <- true; <-release; return nil })
	st.KeepNotesSynced()
	noteSyncSave(t, st, "first\n")
	select {
	case <-began:
	case <-time.After(time.Minute):
		close(release)
		t.Fatal("the closed line isn't synced")
	}
	saved := make(chan bool)
	go func() {
		defer close(saved)
		for i := range 10 {
			noteSyncSave(t, st, fmt.Sprintf("%d\n", i))
		}
	}()
	select {
	case <-saved:
	case <-time.After(time.Minute):
		t.Error("the saves wait for the sync")
	}
	if n := len(began); n != 0 {
		t.Errorf("%d syncs beside the one that runs", n)
	}
	close(release)
	<-saved
	noteSyncIdle(t)
	if n := len(began); n != 1 {
		t.Errorf("ten saves during a sync cost %d more, want 1", n)
	}
}

// A sync that fails fails no save, and is logged once, then again only
// after one that didn't.
func TestNoteSyncFailureIsLoggedOnce(t *testing.T) {
	var broken atomic.Bool
	st := noteSyncStore(t, func() error {
		if broken.Load() {
			return errors.New("the disk refuses")
		}
		return nil
	})
	st.KeepNotesSynced()
	for i, c := range []struct {
		broken bool
		logged int
	}{{true, 1}, {true, 0}, {true, 0}, {false, 0}, {true, 1}, {true, 0}} {
		broken.Store(c.broken)
		log := finishStderr(t, func() {
			noteSyncSave(t, st, fmt.Sprintf("%d\n", i))
			noteSyncIdle(t)
		})
		if n := strings.Count(log, "the disk refuses"); n != c.logged || c.logged == 1 && !strings.Contains(log, `"dev"`) {
			t.Errorf("save %d, broken %v: logged %d times, want %d: %s", i, c.broken, n, c.logged, log)
		}
	}
}

// A note that isn't there, or goes while it is looked at (renamed to .old,
// or its space deleted), is no failure.
func TestNoteSyncOfAMissingNoteIsSilent(t *testing.T) {
	st := noteSyncStore(t, func() error { return &fs.PathError{Op: "open", Path: "zonewiki-saved", Err: fs.ErrNotExist} })
	st.KeepNotesSynced()
	log := finishStderr(t, func() {
		noteSyncSave(t, st, "gone while looked at\n")
		noteSyncIdle(t)
		if err := os.Remove(filepath.Join(st.repoOf("dev").dir(), ".git", "zonewiki-saved")); err != nil {
			t.Error(err)
		}
		st.repoOf("dev").syncNoteSoon()
		noteSyncIdle(t)
	})
	if log != "" {
		t.Errorf("logged: %s", log)
	}
}

// Nothing is synced in the background before the server turns it on, nor
// with ZONE_SYNC off.
func TestNoteSyncIsOffTillTurnedOn(t *testing.T) {
	var synced atomic.Int32
	st := noteSyncStore(t, func() error { synced.Add(1); return nil })
	for i, c := range []struct {
		do   func()
		want int32
	}{{func() {}, 0}, {st.KeepNotesSynced, 1}, {func() { st.Cfg.Sync = false }, 0}} {
		c.do()
		noteSyncSave(t, st, fmt.Sprintf("%d\n", i))
		noteSyncIdle(t)
		if n := synced.Swap(0); n != c.want {
			t.Errorf("save %d: %d syncs, want %d", i, n, c.want)
		}
	}
}

// After a failed sync in the background a save rests on no line it can't tell is
// on disk: it has the note written anew.
func TestNoteSyncThatMayHaveFailedIsMadeGood(t *testing.T) {
	var closed atomic.Pointer[func() error]
	st := noteSyncStore(t, func() error { return (*closed.Load())() })
	st.KeepNotesSynced()
	path := filepath.Join(st.repoOf("dev").dir(), ".git", "zonewiki-saved")
	file := func() os.FileInfo {
		t.Helper()
		fi, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		return fi
	}
	good, broken := func() error { return nil }, func() error { return errors.New("the disk refuses") }
	closed.Store(&broken)
	finishStderr(t, func() { noteSyncSave(t, st, "failed\n"); noteSyncIdle(t) })
	closed.Store(&good)
	was := file()
	noteSyncSave(t, st, "after\n")
	if os.SameFile(was, file()) {
		t.Error("after a failed sync a save trusts the note")
	}
	noteSyncIdle(t)
}
