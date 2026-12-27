package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"zonewiki/internal/modetest"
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
	if !errors.Is(err, storage.ErrTakeBack) || len(s.Parts) != 1 || s.InPart(err) {
		t.Errorf("%+v, %v; want the first part's ErrTakeBack alone", s, err)
	}
	takenBackOld(t, "after the move", main)
	finishStart(t, st)
	takenBackOld(t, "after the start", main)
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
		t.Errorf("intents %v, want none", dirs)
	}
}

// A later part taken back in part, a gain or a loss, is left as one refused
// as changed is, and said so (storage.ErrChanged, never ErrTakeBack or
// ErrNotCommitted: the callers tell "left" from "finished at the next start"
// by it); after a gain no old copy is taken away, then or at the next start.
func TestSequenceLaterPartTakenBackInPartIsLeft(t *testing.T) {
	t.Parallel()
	for name, loss := range map[string]bool{"a gain": false, "a loss": true} {
		t.Run(name, func(t *testing.T) { takenBackLaterPart(t, loss) })
	}
}

// takenBackLaterPart: TestSequenceLaterPartTakenBackInPartIsLeft of a gain,
// or of a loss.
func takenBackLaterPart(t *testing.T, loss bool) {
	st, main, dev, l := takenBackMove(t, "dev's own\n", !loss)
	want, left := []string{partLanded, partLeft, partLeft}, 0
	st.Steps = takenBackIn(t, dev, "dev/two.md", "dev's own\n")
	if loss {
		want, left = []string{partLanded, partLeft}, 1
		st.Steps = takenBackIn(t, main, "main/two.md", "two\n")
	}
	s, err := st.LandSequence(t.Context(), l, sequenceSays(SequenceMove))
	if !errors.Is(err, storage.ErrChanged) || errors.Is(err, storage.ErrTakeBack) || errors.Is(err, storage.ErrNotCommitted) ||
		!pagefiles.WrittenAnyway(err) || !s.InPart(err) || len(s.Left) != left || len(s.Pending) != 0 {
		t.Errorf("loss %v: %+v, %v; want made in part, that part left", loss, s, err)
	}
	for _, when := range []string{"after the move", "after the start"} {
		if dirs := sequenceIntentDirs(t, st); len(dirs) != 1 {
			t.Fatalf("loss %v, %s: intents %v, want one", loss, when, dirs)
		}
		if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), want) {
			t.Errorf("loss %v, %s: states %q, want %q", loss, when, sequenceIntentStates(f), want)
		}
		if _, f := sequenceIntentOf(t, st); f.Parts[1].Why != whyTakenBack {
			t.Errorf("loss %v, %s: why %q, want %q", loss, when, f.Parts[1].Why, whyTakenBack)
		}
		takenBackRefusal(t, st, when, storage.LeftCopyError{Rel: "main/two.md", NotWhole: !loss, TakenBack: loss})
		if !loss {
			takenBackOld(t, when, main)
		} else if got := sequenceFile(main, "main/two.md") + sequenceFile(dev, "dev/two.md"); got != "two\ntwo\n" {
			t.Errorf("%s: two.md is %q in both spaces, want it in each", when, got)
		}
		finishStart(t, st)
	}
}

// takenBackRefusal: a rename of the old copy main/two.md is refused, want
// saying why it was left.
func takenBackRefusal(t *testing.T, st *Store, when string, want storage.LeftCopyError) {
	t.Helper()
	_, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Rename", Writes: []storage.Write{{Rel: "main/three.md", From: "main/two.md"}}})
	if left := (*storage.LeftCopyError)(nil); !errors.As(err, &left) || *left != want {
		t.Errorf("%s: the old copy's rename answers %v, want %+v", when, err, want)
	}
}

// A loss whose files a person's git put back in part is left as changed
// meanwhile, which is what happened: no other reason noted.
func TestSequenceLossPutBackInPartIsLeftAsChanged(t *testing.T) {
	t.Parallel()
	st, main, _, l := takenBackMove(t, "", false)
	st.Steps = func(step Step, l Landing) error {
		if step != StepSync || !slices.ContainsFunc(l.Writes, storage.Write.Removes) {
			return nil
		}
		finishFirstPut(t, main, "main/two.md", "two\n")
		return fmt.Errorf("%w: %w", storage.ErrTakeBack, storage.ErrPutBack)
	}
	if s, err := st.LandSequence(t.Context(), l, sequenceSays(SequenceMove)); err == nil || len(s.Left) != 1 {
		t.Fatalf("%+v, %v; want the loss left", s, err)
	}
	if _, f := sequenceIntentOf(t, st); f.Parts[1].State != partLeft || f.Parts[1].Why != "" {
		t.Errorf("the loss is %+v, want it left as changed", f.Parts[1])
	}
	takenBackRefusal(t, st, "put back", storage.LeftCopyError{Rel: "main/two.md"})
}

// A loss taken back in part and cleared, its old copy removed by hand, says
// no failed write any more where another loss keeps the intent open.
func TestALossTakenBackAndClearedKeepsNoReason(t *testing.T) {
	t.Parallel()
	st, _, _, _ := routedStore(t)
	text := "# n\n"
	sequenceWaitsIntent(t, st, []intentPart{{Store: "dev", State: partLanded, Version: "v"}, {Store: "main", State: partLeft, Why: whyTakenBack}, {Store: "main", State: partLeft}},
		[]partFile{{Store: "dev", Writes: []partWrite{{Rel: "dev/index.md", Text: &text}}}, {Store: "main", Writes: []partWrite{{Rel: "main/removed.md"}}}, {Store: "main", Writes: []partWrite{{Rel: "main/index.md"}}}})
	finishStart(t, st)
	if _, f := sequenceIntentOf(t, st); f.Parts[1].State != partLanded || f.Parts[1].Why != "" || f.Parts[2].State != partLeft {
		t.Errorf("parts %+v, want the first loss landed with no reason, the other left", f.Parts)
	}
}

// A later gain landed at the start and taken back in part there, over a
// file that was there before: its part stays pending and no old copy is
// taken away, the log saying why; the next start finishes the move.
func TestFinishPartTakenBackInPartStaysPending(t *testing.T) {
	st, main, dev, l := takenBackMove(t, "dev's own\n", true)
	st.Steps = putTwiceAt(StepLand, 1, errors.New("no space left on device"), func() {})
	if _, err := st.LandSequence(t.Context(), l, sequenceSays(SequenceMove)); err == nil {
		t.Fatal("a move stopped before its second part answered as made")
	}
	st.Steps = takenBackIn(t, dev, "dev/two.md", "dev's own\n")
	finishSays(t, "the start", finishStderr(t, func() {
		if err := st.FinishSequences(t.Context()); err != nil {
			t.Error(err)
		}
	}), `its part in the store "dev" didn't land`, storage.ErrTakeBack.Error(), "the disk refused")
	takenBackOld(t, "after the start", main)
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 1 {
		t.Fatalf("intents %v, want the move's", dirs)
	}
	if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), []string{partLanded, partPending, partPending}) {
		t.Errorf("states %q, want dev's part and the loss pending", sequenceIntentStates(f))
	}
	finishStart(t, st)
	if one, two := sequenceFile(dev, "dev/one.md"), sequenceFile(dev, "dev/two.md"); one != "one\n" || two != "two\n" {
		t.Errorf("after the next start dev has %q and %q, want both moved", one, two)
	}
	if one, two := sequenceFile(main, "main/one.md"), sequenceFile(main, "main/two.md"); one != "" || two != "" || len(sequenceIntentDirs(t, st)) != 0 {
		t.Errorf("after the next start main has %q and %q, intents %v; want the move finished", one, two, sequenceIntentDirs(t, st))
	}
}

// partInPlace says of each answer of a part's landing whether all of it is
// in place, so that what loses may land after it: never of one taken back in
// part, though that is an ErrNotCommitted too.
func TestPartInPlace(t *testing.T) {
	t.Parallel()
	notCommitted := pagefiles.NotCommitted(fmt.Errorf("%w: %w", storage.ErrNotCommitted, errors.New("hook")))
	takeBack := pagefiles.NotCommitted(fmt.Errorf("%w: %w: denied", storage.ErrNotCommitted, storage.ErrTakeBack))
	for _, c := range []struct {
		name string
		err  error
		want string
	}{
		{"landed", nil, partLanded},
		{"not committed", notCommitted, partWritten},
		{"taken back in part", takeBack, ""},
		{"not to be looked at", fmt.Errorf("%w: %w", notCommitted, storage.ErrUnseen), ""},
		{"refused as changed", storage.ErrChanged, ""},
		{"failed", errors.New("disk full"), ""},
	} {
		if got := partInPlace(c.err); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A later gain landed at the start whose one write failed (MayFail) and
// whose rest wasn't committed: pending, not noted in place, so that the next
// start lands what failed.
func TestFinishPartNotCommittedWithAFailedWriteStaysPending(t *testing.T) {
	t.Parallel()
	st, main, dev, l := takenBackMove(t, "", true)
	l.Writes[2].Rel, l.Writes[2].MayFail = "dev/sub/two.md", true
	st.Steps = putTwiceAt(StepLand, 1, errors.New("no space left on device"), func() {})
	if _, err := st.LandSequence(t.Context(), l, sequenceSays(SequenceMove)); err == nil {
		t.Fatal("a move stopped before its second part answered as made")
	}
	sub := filepath.Join(dev.dir(), "sub")
	if err := os.Mkdir(sub, 0o555); err != nil {
		t.Fatal(err)
	}
	if !modetest.FolderModeHolds(t) {
		t.Skip("this process writes into a folder it may not")
	}
	st.Steps = putTwiceAt(StepSync, 1, errors.New("no space left on device"), func() {})
	if err := st.FinishSequences(t.Context()); err != nil {
		t.Fatal(err)
	}
	takenBackOld(t, "after the start", main)
	if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), []string{partLanded, partPending, partPending}) {
		t.Errorf("states %q, want dev's part and the loss pending", sequenceIntentStates(f))
	}
	if err := os.Chmod(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	finishStart(t, st)
	if got := sequenceFile(dev, "dev/sub/two.md"); got != "two\n" || len(sequenceIntentDirs(t, st)) != 0 {
		t.Errorf("after the next start dev/sub/two.md is %q, intents %v; want the move finished", got, sequenceIntentDirs(t, st))
	}
}

// takenBackStates: the open intent's states, nil where none is open.
func takenBackStates(t *testing.T, st *Store) []string {
	t.Helper()
	if len(sequenceIntentDirs(t, st)) == 0 {
		return nil
	}
	_, f := sequenceIntentOf(t, st)
	return sequenceIntentStates(f)
}

// takenBackMoved: the move whole, no intent left.
func takenBackMoved(t *testing.T, st *Store, main, dev *repo) {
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
	if s := takenBackStates(t, st); s != nil {
		t.Errorf("states %q, want no intent", s)
	}
}

// The start's first part, half placed by a kill, is taken back in part: it
// stays pending with every old copy, and the next start finishes the move.
func TestFinishFirstPartTakenBackInPartStaysPending(t *testing.T) {
	t.Parallel()
	st, main, dev, l := takenBackMove(t, "dev's own\n", false)
	st.Steps = func(s Step, _ Landing) error {
		if s == StepIntent {
			return errors.New("killed")
		}
		return nil
	}
	if _, err := st.LandSequence(t.Context(), l, sequenceSays(SequenceMove)); err == nil {
		t.Fatal("a move stopped answered as made")
	}
	finishFirstPut(t, dev, "dev/one.md", "one\n")
	st.Steps = takenBackIn(t, dev, "dev/two.md", "dev's own\n")
	if err := st.FinishSequences(t.Context()); err != nil {
		t.Fatal(err)
	}
	takenBackOld(t, "after the start", main)
	if s := takenBackStates(t, st); !slices.Equal(s, []string{partPending, partPending}) {
		t.Errorf("states %q", s)
	}
	finishStart(t, st)
	takenBackMoved(t, st, main, dev)
}

// The start's loss is taken back in part: pending, the next start ends it.
func TestFinishLossTakenBackInPartStaysPending(t *testing.T) {
	t.Parallel()
	st, main, dev, l := takenBackMove(t, "dev's own\n", false)
	st.Steps = putTwiceAt(StepLand, 1, errors.New("no space left on device"), func() {})
	if _, err := st.LandSequence(t.Context(), l, sequenceSays(SequenceMove)); err == nil {
		t.Fatal("a move stopped answered as made")
	}
	st.Steps = takenBackIn(t, main, "main/two.md", "two\n")
	if err := st.FinishSequences(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s := takenBackStates(t, st); !slices.Equal(s, []string{partLanded, partPending}) {
		t.Errorf("states %q", s)
	}
	if got := sequenceFile(main, "main/two.md"); got != "two\n" {
		t.Errorf("main/two.md %q", got)
	}
	finishStart(t, st)
	takenBackMoved(t, st, main, dev)
}

// A person edits the file taken back, or the one left placed, before the
// next start: the edit stays, no old copy goes.
func TestFinishPartTakenBackInPartKeepsAnEditMadeSince(t *testing.T) {
	t.Parallel()
	for _, rel := range []string{"dev/one.md", "dev/two.md"} {
		t.Run(rel, func(t *testing.T) {
			st, main, dev, l := takenBackMove(t, "dev's own\n", true)
			l.Expect = takenBackExpects(t, st, l.Writes)
			st.Steps = putTwiceAt(StepLand, 1, errors.New("no space left on device"), func() {})
			if _, err := st.LandSequence(t.Context(), l, sequenceSays(SequenceMove)); err == nil {
				t.Fatal("a move stopped answered as made")
			}
			st.Steps = takenBackIn(t, dev, "dev/two.md", "dev's own\n")
			if err := st.FinishSequences(t.Context()); err != nil {
				t.Fatal(err)
			}
			finishFirstPut(t, dev, rel, "a newer text\n")
			finishStart(t, st)
			finishStart(t, st)
			takenBackOld(t, "after the starts", main)
			if got := sequenceFile(dev, rel); got != "a newer text\n" {
				t.Errorf("%s %q, want the edit", rel, got)
			}
			if s := takenBackStates(t, st); !slices.Equal(s, []string{partLanded, partLeft, partLeft}) {
				t.Errorf("states %q", s)
			}
		})
	}
}

// takenBackExpects: each write's file expected as it is now.
func takenBackExpects(t *testing.T, st *Store, ws []storage.Write) (out []storage.Expect) {
	t.Helper()
	pages, err := st.openPagesNow()
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range ws {
		now, err := sequenceRead(t.Context(), pages, w.Rel)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, storage.Expect{Rel: w.Rel, At: now.at})
	}
	return out
}
