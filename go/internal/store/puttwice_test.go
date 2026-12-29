package store

import (
	"testing"
	"zonewiki/internal/storage"
)

// putTwice: a sequence of kind that puts main/r.md in its first part (new,
// or over the text there was) and writes it again in its last (its removal
// where last is ""), with dev/a.md between; steps: what stops it, nil for
// none; its answer.
func putTwice(t *testing.T, st *Store, kind, before, last string, steps func(Step, Landing) error) error {
	t.Helper()
	expect := []storage.Expect{{Rel: "main/r.md"}, {Rel: "main/q.md"}, {Rel: "dev/a.md"}}
	if before != "" {
		if _, err := st.LandWrites(t.Context(), Landing{Message: "Add r", Writes: []storage.Write{routedText("main/r.md", before)}}); err != nil {
			t.Fatal(err)
		}
		expect[0].At = sequenceIntentStamp(t, st, "main/r.md")
	}
	again := storage.Write{Rel: "main/r.md"}
	if last != "" {
		again.Text = &last
	}
	st.Steps = steps
	_, err := st.LandSequence(t.Context(), Landing{
		User:   "alice",
		Writes: []storage.Write{routedText("main/q.md", "q\n"), sequenceBarrier(routedText("main/r.md", "first\n")), sequenceBarrier(routedText("dev/a.md", "a\n")), again},
		Expect: expect,
	}, sequenceSays(kind))
	st.Steps = nil
	return err
}

// putTwiceAt: a stop of the n-th step at with err, do called before it.
func putTwiceAt(at Step, n int, err error, do func()) func(Step, Landing) error {
	return func(step Step, _ Landing) error {
		if step != at {
			return nil
		}
		if n--; n != 0 {
			return nil
		}
		do()
		return err
	}
}

// A file two parts of a sequence write, changed by hand between them: the last
// part doesn't write over it, a rewrite and a removal alike.
func TestAFilePutTwiceKeepsWhatChangedBetween(t *testing.T) {
	t.Parallel()
	for _, last := range []string{"last\n", ""} {
		st, main, _, _ := routedStore(t)
		edit := func() { finishFirstPut(t, main, "main/r.md", "by hand\n") }
		if err := putTwice(t, st, SequenceTasks, "", last, putTwiceAt(StepPart, 2, nil, edit)); err == nil {
			t.Errorf("last %q: answered as made", last)
		}
		if got := sequenceFile(main, "main/r.md"); got != "by hand\n" {
			t.Errorf("last %q: main/r.md is %q, the change by hand is lost", last, got)
		}
	}
}

// A sequence that puts a file twice, no file touched meanwhile, is made whole:
// what its last part finds there is never taken for a change.
func TestAFilePutTwiceUntouchedIsMade(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{SequenceMove, SequenceTasks} {
		for _, before := range []string{"", "before\n"} {
			for _, last := range []string{"last\n", ""} {
				st, main, dev, _ := routedStore(t)
				err := putTwice(t, st, kind, before, last, nil)
				if r, a := sequenceFile(main, "main/r.md"), sequenceFile(dev, "dev/a.md"); err != nil || r != last || a != "a\n" {
					t.Errorf("%s, before %q, last %q: r.md %q, a.md %q, %v", kind, before, last, r, a, err)
				}
			}
		}
	}
}
