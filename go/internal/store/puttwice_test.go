package store

import (
	"errors"
	"path/filepath"
	"slices"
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

// A file two parts of a sequence write, changed by hand after the first
// put it: the last part doesn't write over it, neither as it lands nor at
// the start after it failed; it is left for an admin, a rewrite and a
// removal alike.
func TestAFilePutTwiceKeepsWhatChangedBetween(t *testing.T) {
	t.Parallel()
	for _, last := range []string{"last\n", ""} {
		for _, failed := range []error{nil, errors.New("no space left on device")} {
			st, main, _, _ := routedStore(t)
			edit := func() { finishFirstPut(t, main, "main/r.md", "by hand\n") }
			during := edit
			if failed != nil {
				during = func() {}
			}
			if err := putTwice(t, st, SequenceTasks, "", last, putTwiceAt(StepLand, 2, failed, during)); err == nil {
				t.Errorf("last %q, failed %v: answered as made", last, failed)
			}
			if failed != nil {
				edit()
			}
			finishStart(t, st)
			finishStart(t, st)
			if got := sequenceFile(main, "main/r.md"); got != "by hand\n" {
				t.Errorf("last %q, failed %v: main/r.md is %q, the change by hand is lost", last, failed, got)
			}
			if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), []string{partLanded, partLanded, partLeft}) {
				t.Errorf("last %q, failed %v: parts %+v, want the last left", last, failed, f.Parts)
			}
		}
	}
}

// A sequence that puts a file twice, stopped anywhere with no file touched
// since, is finished by the start: what its last part is to find there is
// never taken for a change while the first hasn't put it. So is a record of
// a Zonewiki that wrote no such expect.
func TestAFilePutTwiceUntouchedIsFinished(t *testing.T) {
	t.Parallel()
	killed := errors.New("killed")
	for _, kind := range []string{SequenceMove, SequenceTasks} {
		for _, before := range []string{"", "before\n"} {
			for _, last := range []string{"last\n", ""} {
				for name, c := range map[string]struct {
					steps  func(Step, Landing) error
					placed map[string]string
					old    bool
				}{
					"first part half placed":  {steps: putTwiceAt(StepIntent, 1, killed, func() {}), placed: map[string]string{"main/q.md": "q\n"}},
					"first part placed":       {steps: putTwiceAt(StepIntent, 1, killed, func() {}), placed: map[string]string{"main/q.md": "q\n", "main/r.md": "first\n"}},
					"after the first part":    {steps: putTwiceAt(StepPart, 1, killed, func() {})},
					"after the second part":   {steps: putTwiceAt(StepPart, 2, killed, func() {})},
					"the last part failed":    {steps: putTwiceAt(StepLand, 2, killed, func() {})},
					"after the last part":     {steps: putTwiceAt(StepPart, 3, killed, func() {})},
					"an older record, failed": {steps: putTwiceAt(StepLand, 2, killed, func() {}), old: true},
					"not stopped":             {},
				} {
					st, main, dev, _ := routedStore(t)
					if err := putTwice(t, st, kind, before, last, c.steps); (err != nil) != (c.steps != nil) {
						t.Errorf("%s: %v", name, err)
					}
					for rel, text := range c.placed {
						finishFirstPut(t, main, rel, text)
					}
					if c.old {
						putTwiceOldRecord(t, st)
					}
					finishStart(t, st)
					if r, a := sequenceFile(main, "main/r.md"), sequenceFile(dev, "dev/a.md"); r != last || a != "a\n" {
						t.Errorf("%s %s, before %q, last %q: r.md %q, a.md %q", kind, name, before, last, r, a)
					}
					if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
						t.Errorf("%s %s, before %q, last %q: still open", kind, name, before, last)
					}
				}
			}
		}
	}
}

// putTwiceOldRecord: the open sequence's last part without its expects.
func putTwiceOldRecord(t *testing.T, st *Store) {
	t.Helper()
	dir, _ := sequenceIntentOf(t, st)
	f, err := readPartFile(dir, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Expect) != 1 {
		t.Errorf("the last part expects %+v, want what the first put", f.Expect)
	}
	f.Expect = nil
	if err := writeJSONDurable(filepath.Join(dir, "part-3.json"), f); err != nil {
		t.Fatal(err)
	}
}
