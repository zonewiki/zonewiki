package gitstore

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"zonewiki/internal/atomicfile"
)

// unsureNote: a synced store whose note has a save's lines, and its Options'
// NoteUnsure. The syncs of the note, and of a temp file of it, answer by
// fails and are otherwise left out, as is every other.
func unsureNote(t *testing.T, fails func(name string) error) (*Store, string) {
	t.Helper()
	st, _, path := savedNoteStore(t)
	st.opts.NoteUnsure = new(atomic.Bool)
	if _, err := syncNamesLand(st, "# Before\n"); err != nil {
		t.Fatal(err)
	}
	was := atomicfile.SyncFile
	t.Cleanup(func() { atomicfile.SyncFile = was })
	atomicfile.SyncFile = func(f *os.File) error {
		if name := filepath.Base(f.Name()); strings.Contains(name, savedNoteName) {
			return fails(name)
		}
		return nil
	}
	return st, path
}

func unsureNoteFile(t *testing.T, path string) os.FileInfo {
	t.Helper()
	st, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// Once a sync of the note failed, whoever's, a later one of the same file
// may succeed with a line on no disk: the next save, or a sequence, writes
// the note anew, once; where that fails it is refused, the note as it was,
// and the one after it does.
func TestNoteWhoseSyncFailedIsWrittenAnew(t *testing.T) {
	broken := errors.New("the disk refuses")
	save := func(st *Store) error { _, err := syncNamesLand(st, "# After\n"); return err }
	mend := func(st *Store) error { return MendSaved(st.root, st.opts.NoteUnsure) }
	failed := map[string]func(st *Store) error{
		"the background's": func(st *Store) error { return SyncSaved(st.root, st.opts.NoteUnsure) },
		"a save's":         func(st *Store) error { _, err := syncNamesLand(st, "# Refused\n"); return err },
		"a sequence's":     mend,
	}
	for who, fail := range failed {
		for next, do := range map[string]func(st *Store) error{"a save": save, "a sequence": mend} {
			t.Run(who+", then "+next, func(t *testing.T) {
				var fails func(name string) bool
				st, path := unsureNote(t, func(name string) error {
					if fails != nil && fails(name) {
						return broken
					}
					return nil
				})
				lines, old := savedNoteBytes(t, path), unsureNoteFile(t, path)

				fails = func(name string) bool { return name == savedNoteName }
				if err := fail(st); !errors.Is(err, broken) {
					t.Fatalf("the failing sync: %v", err)
				}
				fails = func(name string) bool { return name != savedNoteName } // the temp file's alone
				if err := do(st); !errors.Is(err, broken) {
					t.Errorf("not written anew: %v, want it refused", err)
				}
				if got := savedNoteBytes(t, path); got != lines {
					t.Errorf("refused, the note is %q, was %q", got, lines)
				}
				fails = nil
				if err := do(st); err != nil {
					t.Fatal(err)
				}
				anew := unsureNoteFile(t, path)
				if os.SameFile(old, anew) || anew.Mode() != 0o600 || !strings.HasPrefix(savedNoteBytes(t, path), lines) {
					t.Errorf("the file whose sync failed: %v; %v, %q", os.SameFile(old, anew), anew.Mode(), savedNoteBytes(t, path))
				}
				if err := do(st); err != nil || !os.SameFile(anew, unsureNoteFile(t, path)) {
					t.Errorf("written anew once more, %v", err)
				}
			})
		}
	}
}

// Unsure of a note that isn't there: nothing to write anew.
func TestNoteUnsureWithoutANote(t *testing.T) {
	st, path := unsureNote(t, func(string) error { return nil })
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	st.opts.NoteUnsure.Store(true)
	if err := MendSaved(st.root, st.opts.NoteUnsure); err != nil || savedNoteBytes(t, path) != "" {
		t.Errorf("%v, %q", err, savedNoteBytes(t, path))
	}
	st.opts.NoteUnsure.Store(true)
	if _, err := syncNamesLand(st, "# After\n"); err != nil || len(savedNoteLines(t, st)) != 1 {
		t.Errorf("a save: %v, %+v", err, savedNoteLines(t, st))
	}
}

// A save syncs its line by the open file that wrote it: the system tells
// each open file of an error since it was opened, one opened later nothing
// of an error the background's sync was told of meanwhile.
func TestNoteIsSyncedByTheFileThatWroteTheLine(t *testing.T) {
	st, path := unsureNote(t, func(string) error { return nil })
	stub, syncs := atomicfile.SyncFile, 0
	atomicfile.SyncFile = func(f *os.File) error {
		if f.Name() == path {
			syncs++
			size := unsureNoteFile(t, path).Size()
			if at, err := f.Seek(0, io.SeekCurrent); err != nil || at != size {
				t.Errorf("synced by a file at %d of %d, %v: it didn't write the line", at, size, err)
			}
		}
		return stub(f)
	}
	if _, err := syncNamesLand(st, "# After\n"); err != nil || syncs != 1 {
		t.Errorf("%v, the note synced %d times", err, syncs)
	}
}

// The note written anew counts once its name is on disk too: its folder is
// synced after the rename, and where that sync fails the save or sequence is
// refused and the next writes it anew.
func TestNoteWrittenAnewIsOnDiskByItsName(t *testing.T) {
	st, path := unsureNote(t, func(string) error { return nil })
	broken := errors.New("the disk refuses")
	for next, do := range map[string]func() error{
		"a save":     func() error { _, err := syncNamesLand(st, "# After\n"); return err },
		"a sequence": func() error { return MendSaved(st.root, st.opts.NoteUnsure) },
	} {
		st.opts.NoteUnsure.Store(true)
		old := unsureNoteFile(t, path)
		var folder error
		var after atomic.Int32 // a save syncs side by side
		atomicfile.SyncFile = func(f *os.File) error {
			if f.Name() != filepath.Dir(path) {
				return nil
			}
			if now, err := os.Lstat(path); err == nil && !os.SameFile(old, now) {
				after.Add(1)
			}
			return folder
		}
		folder = broken
		if err := do(); !errors.Is(err, broken) || !st.opts.NoteUnsure.Load() {
			t.Errorf("%s, .git not synced: %v, unsure %v; want it refused and still unsure", next, err, st.opts.NoteUnsure.Load())
		}
		folder = nil
		after.Store(0)
		if err := do(); err != nil || after.Load() == 0 || st.opts.NoteUnsure.Load() {
			t.Errorf("%s: %v, .git synced %d times after the rename, unsure %v", next, err, after.Load(), st.opts.NoteUnsure.Load())
		}
	}
}

// A .git that became a file has no note to write anew: no sequence is
// refused for it.
func TestNoteUnsureWhereGitIsAFile(t *testing.T) {
	root, unsure := t.TempDir(), new(atomic.Bool)
	if err := os.WriteFile(filepath.Join(root, ".git"), []byte("gitdir: elsewhere\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	unsure.Store(true)
	if err := MendSaved(root, unsure); err != nil {
		t.Error(err)
	}
}

// A rewrite a crash cut off leaves its temp file in .git: it goes with the
// note, a start's.
func TestDropSavedTakesACutRewriteAlong(t *testing.T) {
	_, path := unsureNote(t, func(string) error { return nil })
	temp := filepath.Join(filepath.Dir(path), "."+savedNoteName+".tmp-7")
	if err := os.WriteFile(temp, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := DropSaved(filepath.Dir(filepath.Dir(path))); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(temp); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the temp file stays: %v", err)
	}
}
