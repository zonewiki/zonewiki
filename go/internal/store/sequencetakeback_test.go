package store

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// takenBackMove: st with main/one.md and main/two.md and the move of both
// to dev, where before is dev/two.md's text ("": not there), which the move
// writes over; laterGain: main/links.md is written first, so that dev's
// part is a later one.
func takenBackMove(t *testing.T, before string, laterGain bool) (st *Store, main, dev *repo, l Landing) {
	t.Helper()
	if openStore != nil {
		t.Skip("the wiki kept in another store")
	}
	st, main, dev, _ = routedStore(t)
	for _, ws := range [][]storage.Write{{routedText("main/one.md", "one\n"), routedText("main/two.md", "two\n")}, {routedText("dev/two.md", before)}} {
		if *ws[len(ws)-1].Text == "" {
			continue
		}
		if _, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Add", Writes: ws}); err != nil {
			t.Fatal(err)
		}
	}
	var ws []storage.Write
	if laterGain {
		ws = append(ws, routedText("main/links.md", "links\n"))
	}
	return st, main, dev, Landing{User: "alice", Writes: append(ws,
		routedText("dev/one.md", "one\n"), routedText("dev/two.md", "two\n"), storage.Write{Rel: "main/one.md"}, storage.Write{Rel: "main/two.md"})}
}

// takenBackIn: the landing in the store of r that writes rel answers as one
// taken back in part (storage.ErrTakeBack, in the git store's words), rel
// back at text and the others left as placed.
func takenBackIn(t *testing.T, r *repo, rel, text string) func(Step, Landing) error {
	return func(step Step, l Landing) error {
		if step != StepSync || !slices.ContainsFunc(l.Writes, func(w storage.Write) bool { return w.Rel == rel }) {
			return nil
		}
		finishFirstPut(t, r, rel, text)
		return fmt.Errorf("%w: the disk refused", storage.ErrTakeBack)
	}
}

// takenBackOld: fails where an old copy of the move isn't as it was.
func takenBackOld(t *testing.T, when string, main *repo) {
	t.Helper()
	if one, two := sequenceFile(main, "main/one.md"), sequenceFile(main, "main/two.md"); one != "one\n" || two != "two\n" {
		t.Errorf("%s: the old copies are %q and %q, want both kept", when, one, two)
	}
}

// A move whose first part is taken back in part: that error, nothing after
// it landed, no old copy taken away, then or at the next start.
func TestSequenceFirstPartTakenBackInPartTakesNothingAway(t *testing.T) {
	t.Parallel()
	st, main, dev, l := takenBackMove(t, "dev's own\n", false)
	st.Steps = takenBackIn(t, dev, "dev/two.md", "dev's own\n")
	s, err := st.LandSequence(t.Context(), l, sequenceSays(SequenceMove))
	if !errors.Is(err, storage.ErrTakeBack) || len(s.Parts) != 1 || !s.Stopped || s.Why != storage.LeftUncommitted {
		t.Errorf("%+v, %v; want the first part's ErrTakeBack alone", s, err)
	}
	takenBackOld(t, "after the move", main)
	finishStart(t, st)
	takenBackOld(t, "after the start", main)
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
		t.Errorf("intents %v, want none", dirs)
	}
}

// inPlace says of each answer of a part's landing whether all of it is
// in place, so that what loses may land after it: never of one taken back in
// part or put back by another's git, though each is an ErrNotCommitted too.
func TestInPlace(t *testing.T) {
	t.Parallel()
	notCommitted := pagefiles.NotCommitted(fmt.Errorf("%w: %w", storage.ErrNotCommitted, errors.New("hook")))
	takeBack := pagefiles.NotCommitted(fmt.Errorf("%w: %w: denied", storage.ErrNotCommitted, storage.ErrTakeBack))
	for _, c := range []struct {
		name string
		err  error
		want bool
	}{
		{"landed", nil, true},
		{"not committed", notCommitted, true},
		{"taken back in part", takeBack, false},
		{"put back", pagefiles.NotCommitted(fmt.Errorf("%w: %w", storage.ErrNotCommitted, storage.ErrPutBack)), false},
		{"not to be looked at", fmt.Errorf("%w: %w", notCommitted, storage.ErrUnsure), true},
		{"refused as changed", storage.ErrChanged, false},
		{"failed", errors.New("disk full"), false},
	} {
		if got := inPlace(c.err); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// takenBackMoved: the move whole.
func takenBackMoved(t *testing.T, main, dev *repo) {
	t.Helper()
	for rel, want := range map[string]string{"dev/one.md": "one\n", "dev/two.md": "two\n"} {
		if got := sequenceFile(dev, rel); got != want {
			t.Errorf("%s is %q, want %q", rel, got, want)
		}
	}
	for _, rel := range []string{"main/one.md", "main/two.md"} {
		if got := sequenceFile(main, rel); got != "" {
			t.Errorf("%s is %q, want it moved", rel, got)
		}
	}
}
