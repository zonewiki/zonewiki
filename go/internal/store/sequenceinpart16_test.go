package store

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"zonewiki/internal/branchlocktest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// SequenceLanded.InPart, case by case: made in part where a later part
// ended the sequence or a loss is left or pending; not where nothing
// landed, every part landed, the error says nothing written, or every
// part is in place with one not committed.
func TestSequenceLandedInPart(t *testing.T) {
	t.Parallel()
	inPart := pagefiles.MadeInPart("a change across stores made in part", storage.ErrChanged)
	notCommitted := pagefiles.NotCommitted(storage.ErrNotCommitted)
	for _, c := range []struct {
		name string
		s    SequenceLanded
		err  error
		want bool
	}{
		{"nothing landed", SequenceLanded{}, inPart, false},
		{"every part landed", SequenceLanded{ID: "s"}, nil, false},
		{"refused, nothing written", SequenceLanded{ID: "s"}, storage.ErrChanged, false},
		{"a later part refused", SequenceLanded{ID: "s"}, inPart, true},
		{"in place, one part uncommitted", SequenceLanded{ID: "s"}, notCommitted, false},
		{"uncommitted, a loss pending", SequenceLanded{ID: "s", Pending: []storage.StoreKey{"main"}}, notCommitted, true},
		{"uncommitted, a loss left", SequenceLanded{ID: "s", Left: []storage.StoreKey{"main"}}, notCommitted, true},
		{"a loss left, said made", SequenceLanded{ID: "s", Left: []storage.StoreKey{"main"}}, inPart, true},
		{"a loss left, the error not written", SequenceLanded{ID: "s", Left: []storage.StoreKey{"main"}}, errors.New("failed"), false},
	} {
		if got := c.s.InPart(c.err); got != c.want {
			t.Errorf("%s: InPart %v, want %v", c.name, got, c.want)
		}
	}
}

// A sequence whose first part is in place without a commit and that then
// ends early says both: not committed, and made in part.
func TestSequenceEndedAfterAnUncommittedPartSaysBoth(t *testing.T) {
	t.Parallel()
	full := errors.New("no space left on device")
	for name, c := range map[string]struct {
		upload bool // a MayFail write of the first part fails, its loss not landed
		step   Step // where the later part or the note goes wrong
		fail   func(t *testing.T, st *Store) error
		is     error
	}{
		"a later gain fails":          {false, StepLand, func(*testing.T, *Store) error { return full }, full},
		"a later gain's file changed": {false, StepLand, func(*testing.T, *Store) error { return storage.ErrChanged }, storage.ErrChanged},
		"the note fails": {false, StepSync, func(t *testing.T, st *Store) error {
			dir, _ := sequenceIntentOf(t, st)
			in := filepath.Join(dir, "intent.json")
			return errors.Join(os.Remove(in), os.MkdirAll(filepath.Join(in, "x"), 0o700))
		}, nil},
		"a write beside it failed": {true, "", nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, main, dev, l := takenBackMove(t, "dev's own\n", true)
			first := main
			if c.upload {
				first = dev
				png := storage.Write{Rel: "dev/p.png", Size: 3, MayFail: true, Body: func(w io.Writer) error { _, err := w.Write([]byte("png!")); return err }}
				l.Writes = append([]storage.Write{png}, l.Writes[1:]...)
			}
			branchlocktest.Lock(t, first.dir())
			done := false
			st.Steps = func(step Step, _ Landing) error {
				if done || c.fail == nil || step != c.step {
					return nil
				}
				done = true
				return c.fail(t, st)
			}
			s, err := st.LandSequence(t.Context(), l, sequenceSays(SequenceMove))
			if !errors.Is(err, storage.ErrNotCommitted) || !pagefiles.WrittenAnyway(err) || !s.InPart(err) || c.is != nil && !errors.Is(err, c.is) {
				t.Errorf("%+v, %v; want not committed and made in part", s, err)
			}
			if s.Stopped != c.upload {
				t.Errorf("stopped %v, want %v", s.Stopped, c.upload)
			}
			takenBackOld(t, "after the move", main)
		})
	}
}
