//go:build unix

package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/storage"
)

// intentPipe: the intent's file path made a pipe, whose reader waits for
// the text it held until end is through, no sleeps. Where end fails the
// pipe is taken away, so that no later reader waits on it for good.
// ended, asked once the read is over, is end's error, and one where no
// one read the pipe, whose writer it lets go then (it would wait for a
// reader for good).
func intentPipe(t *testing.T, path string, end func() error) (ended func() error) {
	t.Helper()
	text, err := os.ReadFile(path)
	if err == nil {
		err = os.Remove(path)
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skipf("no pipe: %v", err)
	}
	wrote := make(chan error, 1)
	go func() {
		f, err := os.OpenFile(path, os.O_WRONLY, 0) // waits for the reader
		if err != nil {
			wrote <- err
			return
		}
		_, err = f.Write(text)
		if err = errors.Join(err, end()); err != nil {
			_ = os.Remove(path)
		}
		wrote <- errors.Join(err, f.Close())
	}()
	return func() error {
		f, err := os.OpenFile(path, os.O_RDWR, 0) // a pipe opened so has its reader: the writer is let go
		if err != nil {
			return <-wrote // read, and removed by end
		}
		defer f.Close()
		if fi, err := f.Stat(); err != nil || fi.Mode()&os.ModeNamedPipe != 0 {
			return errors.Join(<-wrote, err, fmt.Errorf("%s was never read", path))
		}
		return <-wrote // read, and written anew by end
	}
}

// intentGoneBeside: read run while the intent in dir is removed (remove,
// as at the end of its sequence) in the middle of read's reading of its
// file name (intentPipe).
func intentGoneBeside(t *testing.T, dir, name string, read func()) {
	t.Helper()
	path := filepath.Join(dir, name)
	removed := intentPipe(t, path, (&sequenceIntent{dir: dir}).remove)
	read()
	if err := removed(); err != nil {
		t.Fatal(err)
	}
}

// An intent whose sequence ends while it is read (a space's in the read
// of its intent.json, a part sequence's between those of its part
// files) is damaged to no reader of the folder: a space's is as it was
// read, still open, a part sequence's none. The readers don't hold the lock the
// sequence ends under: a task's write runs beside a page's or a space's
// move.
func TestIntentGoneWhileRead(t *testing.T) {
	t.Parallel()
	intents := map[string]func(t *testing.T, st *Store) (dir, name string){
		"space": func(t *testing.T, st *Store) (string, string) {
			return st.StatePath(sequencesFolder, spaceIntentOfDev(t, st).ID), "intent.json"
		},
		"parts": func(t *testing.T, st *Store) (string, string) {
			return openSequenceWrite(t, st, "00000000000000aa", [2]string{partLanded, partLanded}), "part-1.json"
		},
	}
	reads := map[string]func(t *testing.T, st *Store) error{
		"OpenSequences": func(t *testing.T, st *Store) error {
			open, err := st.OpenSequences()
			if len(open) > 1 || len(open) == 1 && (open[0].Unreadable || open[0].Kind != SequenceSpace) {
				t.Errorf("listed %+v, want none, or the space's as read", open)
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
					err := read(t, st)
					if kind == "space" && name == "SequencesNaming" && errors.Is(err, storage.ErrSpaceErasing) {
						err = nil // as read: still open, dev held back
					}
					if err != nil {
						t.Errorf("answers %v, want no damaged intent", err)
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
	t.Parallel()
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
	t.Parallel()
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

// An intent whose folder can't be searched can't be told from one that
// ended (its intent.json can't be looked at), so it is damaged, never
// gone: listed unreadable, a write and what names its stores refused,
// kept by the start.
func TestIntentFolderUnsearchableStaysUnread(t *testing.T) {
	t.Parallel()
	for kind, write := range map[string]func(t *testing.T, st *Store) string{
		"space": func(t *testing.T, st *Store) string {
			return st.StatePath(sequencesFolder, spaceIntentOfDev(t, st).ID)
		},
		"parts": func(t *testing.T, st *Store) string {
			return openSequenceWrite(t, st, "00000000000000aa", [2]string{partLanded, partPending})
		},
	} {
		t.Run(kind, func(t *testing.T) {
			st, _, _, _ := routedStore(t)
			dir := write(t, st)
			modetest.Unreadable(t, dir)
			if open, err := st.OpenSequences(); err != nil || len(open) != 1 || !open[0].Unreadable {
				t.Errorf("listed %+v, %v, want it unreadable", open, err)
			}
			if err := spaceIntentLand(t, st, "main/p.md"); !errors.Is(err, storage.ErrSequenceUnread) {
				t.Errorf("a write in main answers %v, want unread", err)
			}
			if _, err := st.openLosses(); !errors.Is(err, storage.ErrSequenceUnread) {
				t.Errorf("openLosses answers %v, want unread", err)
			}
			if err := st.SequencesNaming("plans"); !errors.Is(err, storage.ErrSequenceUnread) {
				t.Errorf("SequencesNaming answers %v, want unread", err)
			}
			if err := st.FinishSequences(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(dir, 0o700); err != nil {
				t.Fatalf("after the start: %v", err)
			}
			if _, err := os.Stat(filepath.Join(dir, "intent.json")); err != nil {
				t.Errorf("after the start: %v, want it kept", err)
			}
		})
	}
}

// An intent is judged by one read of its intent.json, its kind and its
// fields never by two: a space's put in its place in the middle of the
// read (intentPipe) doesn't make a part sequence's
// look damaged, nor would one just written, not there at a first read
// of two.
func TestIntentReadOnce(t *testing.T) {
	t.Parallel()
	st, _, _, _ := routedStore(t)
	dir := openSequenceWrite(t, st, "00000000000000aa", [2]string{partLanded, partLanded})
	path := filepath.Join(dir, "intent.json")
	put := intentPipe(t, path, func() error {
		return writeJSONDurable(path, spaceIntentFile{Kind: SequenceSpace})
	})
	open, err := st.OpenSequences()
	if err != nil || len(open) != 1 || open[0].Unreadable || open[0].Kind != SequenceTag {
		t.Errorf("listed %+v, %v, want the tag's as first read", open, err)
	}
	if err := put(); err != nil {
		t.Fatal(err)
	}
}

// A sequence's folder whose intent.json isn't written yet (or never
// was: a stop) is no intent to any reader: a write beside it is made,
// and the start removes it.
func TestIntentNotYetWrittenIsNone(t *testing.T) {
	t.Parallel()
	st, _, _, _ := routedStore(t)
	dir := st.StatePath(sequencesFolder, "00000000000000aa")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if open, err := st.OpenSequences(); err != nil || len(open) != 0 {
		t.Errorf("listed %+v, %v, want none", open, err)
	}
	if err := spaceIntentLand(t, st, "main/p.md"); err != nil {
		t.Errorf("a write beside it answers %v", err)
	}
	if err := st.SequencesNaming("dev"); err != nil {
		t.Errorf("SequencesNaming answers %v", err)
	}
	if err := st.FinishSequences(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("after the start: %v, want it removed", err)
	}
}

// A sequence that ends, a part of it left to land, while OpenSequences
// reads its record isn't listed as the record was before: whether it is
// landing is asked before the read, not after.
func TestIntentLandingAskedBeforeTheRead(t *testing.T) {
	t.Parallel()
	st, _, _, _ := routedStore(t)
	const id = "00000000000000aa"
	path := filepath.Join(openSequenceWrite(t, st, id, [2]string{partLanded, partPending}), "part-2.json")
	st.sequenceLanding(id, true)
	ended := intentPipe(t, path, func() error {
		st.sequenceLanding(id, false)
		return errors.Join(os.Remove(path), os.WriteFile(path, []byte(openSequencesStuckParts["part-2.json"]), 0o600))
	})
	if open, err := st.OpenSequences(); err != nil || len(open) != 0 {
		t.Errorf("listed %+v, %v, want none", open, err)
	}
	if err := ended(); err != nil {
		t.Fatal(err)
	}
}
