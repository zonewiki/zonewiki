//go:build unix

package store

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"zonewiki/internal/storage"
)

// intentGoneBeside: read run while the intent in dir is removed (remove,
// as at the end of its sequence) in the middle of read's reading of it:
// its file name is a pipe, whose reader waits for the text until the
// removal is through, no sleeps.
func intentGoneBeside(t *testing.T, dir, name string, read func()) {
	t.Helper()
	path := filepath.Join(dir, name)
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skipf("no pipe: %v", err)
	}
	removed := make(chan error, 1)
	go func() {
		f, err := os.OpenFile(path, os.O_WRONLY, 0) // waits for the reader
		if err != nil {
			removed <- err
			return
		}
		_, err = f.Write(text)
		removed <- errors.Join(err, (&sequenceIntent{dir: dir}).remove(), f.Close())
	}()
	read()
	if f, err := os.OpenFile(path, os.O_RDWR, 0); err == nil { // never read: the writer let go
		defer f.Close()
		t.Errorf("%s was never read", name)
	}
	if err := <-removed; err != nil {
		t.Fatal(err)
	}
}

// An intent whose sequence ends while it is read (a space's between the
// reads of its kind and its fields, a part sequence's between those of
// its part files) is none to every reader of the folder: not listed as
// unreadable, no write refused. The readers don't hold the lock the
// sequence ends under: a task's write runs beside a page's or a space's
// move.
func TestIntentGoneWhileRead(t *testing.T) {
	intents := map[string]func(t *testing.T, st *Store) (dir, name string){
		"space": func(t *testing.T, st *Store) (string, string) {
			return st.StatePath(sequencesFolder, spaceIntentWrite(t, st, "dev", "~/alice/plans").ID), "intent.json"
		},
		"parts": func(t *testing.T, st *Store) (string, string) {
			return openSequenceWrite(t, st, "00000000000000aa", [2]string{partLanded, partLanded}), "part-1.json"
		},
	}
	reads := map[string]func(t *testing.T, st *Store) error{
		"OpenSequences": func(t *testing.T, st *Store) error {
			open, err := st.OpenSequences()
			if len(open) != 0 {
				t.Errorf("listed %+v, want none", open)
			}
			return err
		},
		"a write": func(t *testing.T, st *Store) error { return spaceIntentLand(t, st, "main/p.md") },
		"openLosses": func(_ *testing.T, st *Store) error {
			_, err := st.openLosses()
			return err
		},
		"SequencesNaming": func(_ *testing.T, st *Store) error { return st.SequencesNaming("dev") },
	}
	for kind, write := range intents {
		for name, read := range reads {
			t.Run(kind+"/"+name, func(t *testing.T) {
				st, _, _, _ := routedStore(t)
				dir, file := write(t, st)
				intentGoneBeside(t, dir, file, func() {
					if err := read(t, st); err != nil {
						t.Errorf("answers %v, want no intent", err)
					}
				})
			})
		}
	}
}

// An intent is removed intent.json first: one that can't go keeps its
// part files, so no reader (nor a start after a stop) finds an intent
// without them, which it would take for a damaged one.
func TestIntentRemovedBeforeItsParts(t *testing.T) {
	st, _, _, _ := routedStore(t)
	dir := openSequenceWrite(t, st, "00000000000000aa", [2]string{partLanded, partLanded})
	in := filepath.Join(dir, "intent.json")
	if err := os.Remove(in); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(in, "x"), 0o700); err != nil { // no os.Remove takes it away
		t.Fatal(err)
	}
	if err := (&sequenceIntent{dir: dir}).remove(); err == nil {
		t.Error("removed with an intent.json that can't go")
	}
	for name := range openSequencesStuckParts {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%s: %v, want it kept", name, err)
		}
	}
}

// An intent still there with a part file missing is damaged, not gone:
// listed unreadable, and what may touch it refused.
func TestIntentWithoutAPartStaysUnread(t *testing.T) {
	st, _, _, _ := routedStore(t)
	dir := openSequenceWrite(t, st, "00000000000000aa", [2]string{partLanded, partLanded})
	if err := os.Remove(filepath.Join(dir, "part-1.json")); err != nil {
		t.Fatal(err)
	}
	if open, err := st.OpenSequences(); err != nil || len(open) != 1 || !open[0].Unreadable {
		t.Errorf("listed %+v, %v, want it unreadable", open, err)
	}
	if _, err := st.openLosses(); !errors.Is(err, storage.ErrSequenceUnread) {
		t.Errorf("openLosses answers %v, want unread", err)
	}
	if err := st.SequencesNaming("dev"); !errors.Is(err, storage.ErrSequenceUnread) {
		t.Errorf("SequencesNaming answers %v, want unread", err)
	}
}
