package store

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// putBackIn: while the landing in r that writes one of rels waits for a
// person's git, that git puts each of rels back at its text ("": takes it
// away), and holds the lock, always young, until undone is called.
func putBackIn(t *testing.T, r *repo, rels map[string]string) (step func(Step, Landing) error, undone func()) {
	t.Helper()
	lock := filepath.Join(r.dir(), ".git", "index.lock")
	stop, ended := make(chan bool), make(chan bool)
	held, over := false, false
	undone = func() {
		if held && !over {
			over = true
			close(stop)
			<-ended
			if err := os.Remove(lock); err != nil {
				t.Error(err)
			}
		}
	}
	t.Cleanup(undone)
	return func(step Step, l Landing) error {
		if held || step != StepCommit || !slices.ContainsFunc(l.Writes, func(w storage.Write) bool { _, ours := rels[w.Rel]; return ours }) {
			return nil
		}
		for rel, text := range rels {
			if text == "" {
				finishRestRemove(t, r, rel[len(r.key)+1:])
				continue
			}
			finishFirstPut(t, r, rel, text)
		}
		if err := os.WriteFile(lock, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		held = true
		go func() { // young however slow the machine is: it is waited for
			defer close(ended)
			for {
				select {
				case <-stop:
					return
				case <-time.After(20 * time.Millisecond):
					_ = os.Chtimes(lock, time.Now(), time.Now())
				}
			}
		}()
		return nil
	}, undone
}

// A move, of pages or of tasks, whose new files a person's git put back while
// their commit waited for it: no old copy is taken away, then or at a start
// that doesn't find the moved text in the new space. The record stays only
// where one of the new files may still lie there, and the start then finishes
// the move.
func TestSequenceFirstPartPutBackTakesNothingAway(t *testing.T) {
	for _, kind := range []string{SequenceMove, SequenceTasks} {
		for name, c := range map[string]struct {
			back map[string]string
			kept bool
		}{
			"one of two": {map[string]string{"dev/two.md": "dev's own\n"}, true},
			"both":       {map[string]string{"dev/one.md": "", "dev/two.md": "dev's own\n"}, false},
		} {
			t.Run(kind+", "+name, func(t *testing.T) {
				st, main, dev, l := takenBackMove(t, "dev's own\n", false)
				step, undone := putBackIn(t, dev, c.back)
				st.Steps = step
				s, err := st.LandSequence(t.Context(), l, sequenceSays(kind))
				undone()
				if !errors.Is(err, storage.ErrPutBack) || len(s.Parts) != 1 || s.InPart(err) ||
					pagefiles.WrittenAnyway(err) != c.kept || errors.Is(err, storage.ErrChanged) == c.kept {
					t.Errorf("%+v, %v; want the first part's ErrPutBack alone", s, err)
				}
				takenBackOld(t, "after the move", main)
				if !c.kept {
					if s := takenBackStates(t, st); s != nil {
						t.Errorf("states %q, want no intent", s)
					}
					finishStart(t, st)
					takenBackOld(t, "after the start", main)
					return
				}
				if s := takenBackStates(t, st); !slices.Equal(s, []string{partPending, partPending}) {
					t.Errorf("states %q, want both parts pending", s)
				}
				finishStart(t, st)
				takenBackMoved(t, st, main, dev)
			})
		}
	}
}

// The record such a move leaves, at a start that finds another text in the new
// space than the move put or found there: nothing is taken away.
func TestSequencePutBackThenAnotherTextKeepsTheOldCopies(t *testing.T) {
	st, main, dev, l := takenBackMove(t, "dev's own\n", false)
	l.Expect = []storage.Expect{{Rel: "dev/one.md"}, {Rel: "dev/two.md", At: sequenceIntentStamp(t, st, "dev/two.md")}}
	step, undone := putBackIn(t, dev, map[string]string{"dev/two.md": "dev's older\n"})
	st.Steps = step
	_, err := st.LandSequence(t.Context(), l, sequenceSays(SequenceMove))
	undone()
	if !errors.Is(err, storage.ErrPutBack) {
		t.Errorf("%v, want ErrPutBack", err)
	}
	finishStart(t, st)
	takenBackOld(t, "after the start", main)
	if got := sequenceFile(dev, "dev/two.md"); got != "dev's older\n" {
		t.Errorf("dev/two.md is %q, want it as the person's git left it", got)
	}
}

// A later part put back so, a gain or a loss, whole or in part, is left as one
// refused as changed: no old copy is taken away after a gain.
func TestSequenceLaterPartPutBackIsLeft(t *testing.T) {
	for name, c := range map[string]struct {
		loss bool
		back map[string]string
	}{
		"a gain, one of two": {false, map[string]string{"dev/two.md": "dev's own\n"}},
		"a gain, both":       {false, map[string]string{"dev/one.md": "", "dev/two.md": "dev's own\n"}},
		"a loss, one of two": {true, map[string]string{"main/two.md": "two\n"}},
		"a loss, both":       {true, map[string]string{"main/one.md": "one\n", "main/two.md": "two\n"}},
	} {
		t.Run(name, func(t *testing.T) {
			st, main, dev, l := takenBackMove(t, "dev's own\n", !c.loss)
			in, want, left := dev, []string{partLanded, partLeft, partLeft}, 0
			if c.loss {
				in, want, left = main, []string{partLanded, partLeft}, 1
			}
			step, undone := putBackIn(t, in, c.back)
			st.Steps = step
			s, err := st.LandSequence(t.Context(), l, sequenceSays(SequenceMove))
			undone()
			if !errors.Is(err, storage.ErrChanged) || errors.Is(err, storage.ErrPutBack) || errors.Is(err, storage.ErrNotCommitted) ||
				!s.InPart(err) || len(s.Left) != left || len(s.Pending) != 0 {
				t.Errorf("%+v, %v; want made in part, that part left", s, err)
			}
			for _, when := range []string{"after the move", "after the start"} {
				if s := takenBackStates(t, st); !slices.Equal(s, want) {
					t.Errorf("%s: states %q, want %q", when, s, want)
				}
				if !c.loss {
					takenBackOld(t, when, main)
				}
				finishStart(t, st)
			}
		})
	}
}

// A save alone whose text a person's git took away while its commit waited
// isn't said to be written: it is refused as changed meanwhile.
func TestLandWritesPutBackIsChangedNotWritten(t *testing.T) {
	st, _, dev, _ := takenBackMove(t, "dev's own\n", false)
	step, undone := putBackIn(t, dev, map[string]string{"dev/two.md": "dev's own\n"})
	st.Steps = step
	d, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Save", Writes: []storage.Write{routedText("dev/two.md", "new\n")}})
	undone()
	if !errors.Is(err, storage.ErrPutBack) || !errors.Is(err, storage.ErrChanged) || errors.Is(err, storage.ErrNotCommitted) ||
		pagefiles.WrittenAnyway(err) || len(d.Written) != 0 {
		t.Errorf("%+v, %v; want ErrPutBack, nothing written", d, err)
	}
}

// The same with no lock met: the new files are gone before the new space's
// commit first looks. The pages, or tasks, are still at their old place.
func TestSequencePutBackBeforeTheFirstTryTakesNothingAway(t *testing.T) {
	for _, kind := range []string{SequenceMove, SequenceTasks} {
		t.Run(kind, func(t *testing.T) {
			st, main, dev, l := takenBackMove(t, "", false)
			st.Steps = func(step Step, l Landing) error {
				if step == StepCommit && l.Writes[0].Rel == "dev/one.md" {
					finishRestRemove(t, dev, "one.md")
					finishRestRemove(t, dev, "two.md")
				}
				return nil
			}
			_, err := st.LandSequence(t.Context(), l, sequenceSays(kind))
			if !errors.Is(err, storage.ErrPutBack) || !errors.Is(err, storage.ErrChanged) || pagefiles.WrittenAnyway(err) {
				t.Errorf("%v; want ErrPutBack, nothing written", err)
			}
			takenBackOld(t, "after the move", main)
			finishStart(t, st)
			takenBackOld(t, "after the start", main)
			if _, err := st.LandSequence(t.Context(), l, sequenceSays(kind)); err != nil {
				t.Errorf("the move again: %v", err)
			}
			takenBackMoved(t, st, main, dev)
		})
	}
}
