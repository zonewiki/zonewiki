package store

// A sequence's intent (intent.go) on two repositories, main and dev
// (routedStore): written before part 1 and gone after the last, its
// expects read first (refused, nothing written, where one changed or
// can't be read), a loss refused as changed left and one failing
// otherwise pending, a note that fails stopping before the next part;
// none with one store.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
)

// sequenceIntentStamp: the stamp of the wiki's rel as an operation
// reads it before it writes: a page's Stat (rel without ".md"), else
// the file's (Files' Stat).
func sequenceIntentStamp(t *testing.T, st *Store, rel string) storage.Stamp {
	t.Helper()
	pages, err := st.openPagesNow()
	if err != nil {
		t.Fatal(err)
	}
	if slug, ok := strings.CutSuffix(rel, ".md"); ok {
		pi, err := pages.Stat(t.Context(), slug)
		if err != nil {
			t.Fatal(err)
		}
		return pi.At
	}
	fi, err := pages.Files().Stat(t.Context(), rel)
	if err != nil {
		t.Fatal(err)
	}
	return fi.At
}

// sequenceIntentDirs: the folders of the open intents in st's .zone.
func sequenceIntentDirs(t *testing.T, st *Store) []string {
	t.Helper()
	es, err := os.ReadDir(st.StatePath(sequencesFolder))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	var dirs []string
	for _, e := range es {
		dirs = append(dirs, filepath.Join(st.StatePath(sequencesFolder), e.Name()))
	}
	return dirs
}

// sequenceIntentOf: the one open intent of st, its folder and
// intent.json; fails where there isn't exactly one.
func sequenceIntentOf(t *testing.T, st *Store) (string, intentFile) {
	t.Helper()
	dirs := sequenceIntentDirs(t, st)
	if len(dirs) != 1 {
		t.Fatalf("intents %v, want one", dirs)
	}
	var f intentFile
	b, err := os.ReadFile(filepath.Join(dirs[0], "intent.json"))
	if err == nil {
		err = json.Unmarshal(b, &f)
	}
	if err != nil {
		t.Fatal(err)
	}
	return dirs[0], f
}

// sequenceIntentStates: the state of each part of f, in order.
func sequenceIntentStates(f intentFile) []string {
	var states []string
	for _, p := range f.Parts {
		states = append(states, p.State)
	}
	return states
}

// sequenceIntentMove: main/index.md moved to dev/moved.md, each expect
// at the stamp read now: dev's gain is part 1, main's loss part 2.
func sequenceIntentMove(t *testing.T, st *Store) Landing {
	return Landing{User: "alice", Writes: []storage.Write{{Rel: "main/index.md"}, routedText("dev/moved.md", "# main\n")},
		Expect: []storage.Expect{{Rel: "main/index.md", At: sequenceIntentStamp(t, st, "main/index.md")}, {Rel: "dev/moved.md"}}}
}

// sequenceIntentMoveSays: sequenceSays of a move, with its pairing.
func sequenceIntentMoveSays() Sequence {
	seq := sequenceSays(SequenceMove)
	seq.Pairs = [][2]string{{"main/index.md", "dev/moved.md"}}
	return seq
}

// The intent is in .zone/sequences/<id>/ (0700) before part 1 lands:
// part-2.json (0600: main's loss, its text null, its expect's sha256 of
// the bytes read) and intent.json (the kind, the pairing, each store's
// head before, all pending), and part-1.json; after part 1 it is noted
// landed with dev's version; after the last the folder is gone.
func TestSequenceIntentBeforePartOneGoneAfter(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	heads := []string{strings.TrimSpace(dev.RunGit("rev-parse", "HEAD").Stdout), strings.TrimSpace(main.RunGit("rev-parse", "HEAD").Stdout)}
	var seen []Step
	st.Steps = func(step Step, l Landing) error {
		switch step {
		case StepIntent:
			seen = append(seen, step)
			dir, f := sequenceIntentOf(t, st)
			if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
				t.Errorf("intent folder %v, %v, want 0700", fi, err)
			}
			for _, name := range []string{"intent.json", "part-1.json", "part-2.json"} {
				if fi, err := os.Stat(filepath.Join(dir, name)); err != nil || fi.Mode().Perm() != 0o600 {
					t.Errorf("%s: %v, %v, want 0600", name, fi, err)
				}
			}
			want := []intentPart{{Store: "dev", Before: heads[0], State: partPending}, {Store: "main", Before: heads[1], State: partPending}}
			if f.Format != intentFormat || f.Kind != SequenceMove || f.User != "alice" || f.At == "" ||
				!slices.Equal(f.Pairs, [][2]string{{"main/index.md", "dev/moved.md"}}) || !slices.Equal(f.Parts, want) {
				t.Errorf("intent %+v, want parts %+v", f, want)
			}
			var p partFile
			b, err := os.ReadFile(filepath.Join(dir, "part-2.json"))
			if err == nil {
				err = json.Unmarshal(b, &p)
			}
			sum := sha256.Sum256([]byte("# main\n"))
			if err != nil || p.Store != "main" || p.User != "alice" || !strings.HasPrefix(p.Message, "main loses") ||
				len(p.Writes) != 1 || p.Writes[0].Rel != "main/index.md" || p.Writes[0].Text != nil ||
				!slices.Equal(p.Expect, []partExpect{{Rel: "main/index.md", SHA256: hex.EncodeToString(sum[:])}}) {
				t.Errorf("part-2.json %+v, %v", p, err)
			}
		case StepPart:
			seen = append(seen, step)
			if len(seen) == 2 {
				_, f := sequenceIntentOf(t, st)
				if v := strings.TrimSpace(dev.RunGit("rev-parse", "HEAD").Stdout); !slices.Equal(sequenceIntentStates(f), []string{partLanded, partPending}) || f.Parts[0].Version != v {
					t.Errorf("after part 1: %+v, want dev landed as %s", f.Parts, v)
				}
			}
		}
		return nil
	}
	s, err := st.LandSequence(t.Context(), sequenceIntentMove(t, st), sequenceIntentMoveSays())
	if err != nil || len(s.Parts) != 2 || len(s.Left)+len(s.Pending) > 0 {
		t.Fatalf("%+v, %v", s, err)
	}
	if !slices.Equal(seen, []Step{StepIntent, StepPart, StepPart}) {
		t.Errorf("steps %v, want intent, part, part", seen)
	}
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
		t.Errorf("intents %v after the last part, want none", dirs)
	}
	if sequenceFile(dev, "dev/moved.md") != "# main\n" || sequenceFile(main, "main/index.md") != "" {
		t.Error("not moved")
	}
}

// An Expect that doesn't hold (a stamp not the file's now), or that
// can't be read (a folder at its name), refuses the sequence before
// anything is written: no intent, both repositories as they were, the
// first ErrChanged, the second an error that isn't "unchanged".
func TestSequenceExpectChangedRefusesNothingWritten(t *testing.T) {
	t.Parallel()
	st, main, dev, heard := routedStore(t)
	if err := os.Mkdir(filepath.Join(dev.dir(), "odd.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	befores := []string{routedRepoState(t, main), routedRepoState(t, dev)}
	stale := sequenceIntentMove(t, st)
	stale.Expect[0].At = storage.MakeStamp(1, 2, 3)
	unreadable := sequenceIntentMove(t, st)
	unreadable.Writes = append(unreadable.Writes, routedText("dev/odd.md", "x\n"))
	unreadable.Expect = append(unreadable.Expect, storage.Expect{Rel: "dev/odd.md"})
	for name, l := range map[string]Landing{"stale": stale, "unreadable": unreadable} {
		s, err := st.LandSequence(t.Context(), l, sequenceIntentMoveSays())
		switch {
		case err == nil || len(s.Parts) != 0:
			t.Errorf("%s: %+v, %v, want refused", name, s, err)
		case name == "stale" && !errors.Is(err, storage.ErrChanged):
			t.Errorf("stale: %v, want ErrChanged", err)
		case name == "unreadable" && errors.Is(err, storage.ErrChanged):
			t.Errorf("unreadable: %v, want the read's error", err)
		}
	}
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
		t.Errorf("intents %v, want none", dirs)
	}
	if routedRepoState(t, main) != befores[0] || routedRepoState(t, dev) != befores[1] || len(heard()) != 0 {
		t.Error("a refused sequence wrote something")
	}
}

// An intent that can't be written (a file where its folder goes)
// refuses the sequence before its first part: nothing landed.
func TestSequenceIntentWriteFailedNothingLanded(t *testing.T) {
	t.Parallel()
	st, main, dev, heard := routedStore(t)
	if err := os.MkdirAll(filepath.Dir(st.StatePath(sequencesFolder)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(st.StatePath(sequencesFolder), []byte("in the way\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	befores := []string{routedRepoState(t, main), routedRepoState(t, dev)}
	if s, err := st.LandSequence(t.Context(), sequenceIntentMove(t, st), sequenceIntentMoveSays()); err == nil || len(s.Parts) != 0 {
		t.Errorf("%+v, %v, want refused", s, err)
	}
	if routedRepoState(t, main) != befores[0] || routedRepoState(t, dev) != befores[1] || len(heard()) != 0 {
		t.Error("a sequence whose intent wasn't written landed something")
	}
}

// main's index.md changed after dev's gain landed: main's loss is
// refused as changed, Left, the page in both stores (main's as edited),
// the intent kept with main's part left; the answer says the move is
// made (WrittenAnyway), ErrChanged to errors.Is.
func TestSequenceLossChangedLeavesBothAndLeft(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	st.Steps = func(step Step, _ Landing) error {
		if step == StepPart && sequenceFile(dev, "dev/moved.md") != "" && sequenceFile(main, "main/index.md") == "# main\n" {
			return os.WriteFile(filepath.Join(main.dir(), "index.md"), []byte("# edited meanwhile\n"), 0o644)
		}
		return nil
	}
	s, err := st.LandSequence(t.Context(), sequenceIntentMove(t, st), sequenceIntentMoveSays())
	if !errors.Is(err, storage.ErrChanged) || !pagefiles.WrittenAnyway(err) || !slices.Equal(s.Left, []storage.StoreKey{"main"}) || len(s.Pending) != 0 {
		t.Errorf("%+v, %v, want main left, written anyway", s, err)
	}
	if sequenceFile(dev, "dev/moved.md") != "# main\n" || sequenceFile(main, "main/index.md") != "# edited meanwhile\n" {
		t.Error("the page must be in both stores, main's as edited")
	}
	if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), []string{partLanded, partLeft}) {
		t.Errorf("intent %+v, want dev landed, main left", f.Parts)
	}
}

// In one store a sequence is LandWrites: no .zone/sequences
// folder is made.
func TestSequenceNoZoneDirUnderOneStore(t *testing.T) {
	t.Parallel()
	if openStore != nil {
		t.Skip("the wiki kept in another store")
	}
	st := gitStoreRepo(t)
	gitStoreWrite(t, st, "main/index.md", "# index\n")
	if _, err := st.Land(Landing{Message: "Add index", Paths: []string{filepath.Join(st.Cfg.Data, "main", "index.md")}}); err != nil {
		t.Fatal(err)
	}
	st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	text := "# moved\n"
	if _, err := st.LandSequence(t.Context(), Landing{User: "alice", Message: "Move", Writes: []storage.Write{
		{Rel: "main/moved.md", Text: &text}, {Rel: "main/index.md"},
	}}, sequenceIntentMoveSays()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(st.StatePath(sequencesFolder)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf(".zone/sequences: %v, want none", err)
	}
}

// sequenceIntentUploadMove: main's upload p.png added, then its move to
// dev whose put (MayFail) fails, with the steps stop: the sequence's
// answer.
func sequenceIntentUploadMove(t *testing.T, st *Store, stop func(Step, Landing) error) (SequenceLanded, error) {
	t.Helper()
	const from, to = "main/_uploads/p.png", "dev/_uploads/p.png"
	if _, err := st.LandWrites(t.Context(), Landing{Message: "Add p", Writes: []storage.Write{routedText(from, "png")}}); err != nil {
		t.Fatal(err)
	}
	put := storage.Write{Rel: to, Size: 3, MayFail: true, Body: func(w io.Writer) error { _, err := w.Write([]byte("png!")); return err }}
	st.Steps = stop
	return st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{{Rel: from}, put}}, sequenceSays(SequenceMove))
}

// A gain whose MayFail write failed is noted with the losses after it
// left, in the one write: a stop right after the note (a kill) leaves
// no loss pending that the start would land.
func TestSequenceFailedGainNotesLossesLeftAtOnce(t *testing.T) {
	t.Parallel()
	st, _, _, _ := routedStore(t)
	_, err := sequenceIntentUploadMove(t, st, sequenceStopAt(StepPart))
	if err == nil {
		t.Fatal("want the stop's error")
	}
	if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), []string{partLanded, partLeft}) {
		t.Errorf("intent %+v, want dev landed, main left", f.Parts)
	}
}

// A later gain refused as changed (dev/moved.md put there after main's
// gain) is noted left with the loss after it, in the one write: the
// intent never holds a loss pending after a gain that won't land.
func TestSequenceLaterGainChangedNotesItLeftWithItsLosses(t *testing.T) {
	t.Parallel()
	st, _, dev, _ := routedStore(t)
	st.Steps = func(step Step, _ Landing) error {
		if step == StepPart && sequenceFile(dev, "dev/moved.md") == "" {
			return os.WriteFile(filepath.Join(dev.dir(), "moved.md"), []byte("dev's\n"), 0o644)
		}
		return nil
	}
	_, err := st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{
		routedText("main/a.md", "a\n"), {Rel: "main/index.md"}, routedText("dev/moved.md", "# main\n"),
	}, Expect: []storage.Expect{{Rel: "dev/moved.md"}}}, sequenceSays(SequenceMove))
	if !errors.Is(err, storage.ErrChanged) || !pagefiles.WrittenAnyway(err) {
		t.Errorf("%v, want ErrChanged, made in part", err)
	}
	if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), []string{partLanded, partLeft, partLeft}) {
		t.Errorf("intent %+v, want main's gain landed, dev's gain and main's loss left", f.Parts)
	} else if f.Parts[2].Why != whyGainFailed || f.Parts[1].Why != "" {
		t.Errorf("intent %+v, want main's loss noted as maybe the only copy", f.Parts)
	}
}

// A part placed but not committed (a stop at commit) counts as made:
// noted written, the next part lands, the intent removed after it, the
// answer ErrNotCommitted.
func TestSequencePartNotCommittedCountsWritten(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	var states []string
	st.Steps = func(step Step, l Landing) error {
		switch {
		case step == StepCommit && strings.HasPrefix(string(l.Message), "dev gains"):
			return errors.New("stopped at commit")
		case step == StepPart && states == nil:
			_, f := sequenceIntentOf(t, st)
			states = sequenceIntentStates(f)
		}
		return nil
	}
	_, err := st.LandSequence(t.Context(), sequenceIntentMove(t, st), sequenceIntentMoveSays())
	if !errors.Is(err, storage.ErrNotCommitted) {
		t.Errorf("%v, want ErrNotCommitted", err)
	}
	if !slices.Equal(states, []string{partWritten, partPending}) {
		t.Errorf("after part 1: %v, want written, pending", states)
	}
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
		t.Errorf("intents %v, want none", dirs)
	}
	if sequenceFile(dev, "dev/moved.md") != "# main\n" || sequenceFile(main, "main/index.md") != "" {
		t.Error("not moved")
	}
}

// An Expect of an upload, at the stamp its Files' Stat gave, holds:
// the file is hashed through Files' Open and its stamp is the same.
func TestSequenceExpectOnAnUpload(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	const from, to = "main/_uploads/p.png", "dev/_uploads/p.png"
	if _, err := st.LandWrites(t.Context(), Landing{Message: "Add p", Writes: []storage.Write{routedText(from, "png")}}); err != nil {
		t.Fatal(err)
	}
	s, err := st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{{Rel: from}, sequenceUpload(to)},
		Expect: []storage.Expect{{Rel: from, At: sequenceIntentStamp(t, st, from)}, {Rel: to}}}, sequenceSays(SequenceMove))
	if err != nil || len(s.Parts) != 2 {
		t.Fatalf("%+v, %v", s, err)
	}
	if sequenceFile(main, from) != "" || sequenceFile(dev, to) != "png" {
		t.Error("not moved")
	}
}

// An upload's bytes in a part after the first can't be recorded: the
// part refused (bodyFirst keeps it from LandSequence).
func TestSequenceUploadAfterPartOneNotRecorded(t *testing.T) {
	t.Parallel()
	st, _, _, _ := routedStore(t)
	pages, err := st.openPagesNow()
	if err != nil {
		t.Fatal(err)
	}
	p := seqPart{SequencePart: SequencePart{Key: "dev", Puts: true}, l: Landing{User: "alice", Writes: []storage.Write{sequenceUpload("dev/_uploads/p.png")}}}
	if _, err := st.recordPart(t.Context(), pages, &p, false); err == nil {
		t.Error("an upload's bytes recorded after part 1")
	}
	if _, err := st.recordPart(t.Context(), pages, &p, true); err != nil {
		t.Errorf("part 1's upload: %v", err)
	}
}

// A stop right after the intent (a kill) leaves it with every part
// pending and nothing landed in either store.
func TestSequenceStopAfterIntentKeepsItPending(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	befores := []string{routedRepoState(t, main), routedRepoState(t, dev)}
	st.Steps = sequenceStopAt(StepIntent)
	if s, err := st.LandSequence(t.Context(), sequenceIntentMove(t, st), sequenceIntentMoveSays()); err == nil || len(s.Parts) != 0 {
		t.Errorf("%+v, %v, want the stop's error", s, err)
	}
	if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), []string{partPending, partPending}) {
		t.Errorf("intent %+v, want all pending", f.Parts)
	}
	if routedRepoState(t, main) != befores[0] || routedRepoState(t, dev) != befores[1] {
		t.Error("a part landed")
	}
}

// sequenceIntentCancelAt: a context, and Steps that end it at the n-th
// time step is reached (from 1): every landing after it is refused
// before anything is written (gitstore's landable), an error that isn't
// ErrChanged, as a disk's or git's failure would be.
func sequenceIntentCancelAt(t *testing.T, st *Store, step Step, n int) context.Context {
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	seen := 0
	st.Steps = func(s Step, _ Landing) error {
		if s == step {
			if seen++; seen == n {
				cancel()
			}
		}
		return nil
	}
	return ctx
}

// Part 1 failing ends the sequence with its error and removes the
// intent: nothing happened, neither store touched.
func TestSequencePartOneFailedRemovesIntent(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	befores := []string{routedRepoState(t, main), routedRepoState(t, dev)}
	ctx := sequenceIntentCancelAt(t, st, StepIntent, 1)
	s, err := st.LandSequence(ctx, sequenceIntentMove(t, st), sequenceIntentMoveSays())
	if !errors.Is(err, context.Canceled) || pagefiles.WrittenAnyway(err) || len(s.Parts) != 1 {
		t.Errorf("%+v, %v, want part 1's error, nothing made", s, err)
	}
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
		t.Errorf("intents %v, want none", dirs)
	}
	if routedRepoState(t, main) != befores[0] || routedRepoState(t, dev) != befores[1] {
		t.Error("a store changed")
	}
}

// A later gain failing otherwise than as changed ends the sequence made
// in part; it and main's loss stay pending, to be tried again, main's
// index.md in place.
func TestSequenceLaterGainFailedStaysPending(t *testing.T) {
	t.Parallel()
	st, main, _, _ := routedStore(t)
	ctx := sequenceIntentCancelAt(t, st, StepPart, 1)
	_, err := st.LandSequence(ctx, Landing{User: "alice", Writes: []storage.Write{
		routedText("main/a.md", "a\n"), {Rel: "main/index.md"}, routedText("dev/moved.md", "# main\n"),
	}}, sequenceSays(SequenceMove))
	if !errors.Is(err, context.Canceled) || errors.Is(err, storage.ErrChanged) || !pagefiles.WrittenAnyway(err) {
		t.Errorf("%v, want made in part, not ErrChanged", err)
	}
	if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), []string{partLanded, partPending, partPending}) {
		t.Errorf("intent %+v, want main's gain landed, the rest pending", f.Parts)
	}
	if sequenceFile(main, "main/index.md") != "# main\n" {
		t.Error("main's loss made")
	}
}

// main's loss failing otherwise than as changed after dev's gain
// landed: Pending, the page in both stores, the intent kept with main's
// part pending for the start; the move made (WrittenAnyway).
func TestSequenceLossFailedStaysPending(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	ctx := sequenceIntentCancelAt(t, st, StepPart, 1)
	s, err := st.LandSequence(ctx, sequenceIntentMove(t, st), sequenceIntentMoveSays())
	if !errors.Is(err, context.Canceled) || errors.Is(err, storage.ErrChanged) || !pagefiles.WrittenAnyway(err) || !slices.Equal(s.Pending, []storage.StoreKey{"main"}) || len(s.Left) != 0 {
		t.Errorf("%+v, %v, want main pending, written anyway", s, err)
	}
	if sequenceFile(dev, "dev/moved.md") != "# main\n" || sequenceFile(main, "main/index.md") != "# main\n" {
		t.Error("the page must be in both stores")
	}
	if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), []string{partLanded, partPending}) {
		t.Errorf("intent %+v, want dev landed, main pending", f.Parts)
	}
}

// A note of the intent that fails (a folder, not empty, put where
// intent.json is rewritten) stops the sequence before its next part:
// dev's gain landed, main's loss not: the intent doesn't read back, so
// what the start does with main's loss can't be told (Unknown).
func TestSequenceNoteFailedStopsBeforeNextPart(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	st.Steps = func(step Step, _ Landing) error {
		if step != StepIntent {
			return nil
		}
		dir, _ := sequenceIntentOf(t, st)
		in := filepath.Join(dir, "intent.json")
		if err := os.Remove(in); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Join(in, "x"), 0o700); err != nil {
			return err
		}
		return nil
	}
	s, err := st.LandSequence(t.Context(), sequenceIntentMove(t, st), sequenceIntentMoveSays())
	if err == nil || !pagefiles.WrittenAnyway(err) || len(s.Parts) != 1 || !slices.Equal(s.Unknown, []storage.StoreKey{"main"}) || len(s.Pending) != 0 {
		t.Errorf("%+v, %v, want stopped after part 1, main unknown", s, err)
	}
	if sequenceFile(dev, "dev/moved.md") != "# main\n" || sequenceFile(main, "main/index.md") != "# main\n" {
		t.Error("dev's gain must be landed, main's loss not")
	}
}

// A store whose head can't be read (its .git's HEAD broken) refuses the
// sequence before anything is written: the start couldn't tell.
func TestSequenceHeadUnreadableRefuses(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	l := sequenceIntentMove(t, st)
	before := routedRepoState(t, main)
	if err := os.WriteFile(filepath.Join(dev.dir(), ".git", "HEAD"), []byte("not a ref\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s, err := st.LandSequence(t.Context(), l, sequenceIntentMoveSays()); err == nil || !strings.Contains(err.Error(), "its head") || len(s.Parts) != 0 {
		t.Errorf("%+v, %v, want refused for dev's head", s, err)
	}
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
		t.Errorf("intents %v, want none", dirs)
	}
	if routedRepoState(t, main) != before || sequenceFile(dev, "dev/moved.md") != "" {
		t.Error("a refused sequence wrote something")
	}
}

// An upload whose source changed between its record and its put (other
// bytes of the same size): part 1 refuses it (the bytes put are the
// bytes recorded), nothing moves and the intent is removed.
func TestSequenceUploadChangedSinceRecordedRefused(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	reads := 0
	put := storage.Write{Rel: "dev/_uploads/p.png", Size: 3, Body: func(w io.Writer) error {
		reads++
		_, err := w.Write([]byte([]string{"png", "pnh"}[min(reads-1, 1)]))
		return err
	}}
	l := sequenceIntentMove(t, st)
	l.Writes = append(l.Writes, put)
	if _, err := st.LandSequence(t.Context(), l, sequenceIntentMoveSays()); !errors.Is(err, storage.ErrBodySize) {
		t.Errorf("err %v, want ErrBodySize", err)
	}
	if sequenceFile(main, "main/index.md") != "# main\n" || len(finishMoveTrailers(dev)) != 0 || len(sequenceIntentDirs(t, st)) != 0 {
		t.Error("moved, or the intent kept")
	}
}

// A sequence over a store that keeps no history is refused in
// beginSequence (SequenceHistoryRefused, the backstop for a caller that
// skips the move's checks), RefusedConflict in its words, before the
// intent is written: dev isn't set up (the start found no repository
// there), or the wiki keeps no history. Nothing is written.
func TestSequenceNoHistoryRefusedNothingWritten(t *testing.T) {
	t.Parallel()
	for name, keepNone := range map[string]func(*Store, *repo){
		"dev not set up": func(_ *Store, dev *repo) { dev.setUp.dir = "" },
		"history off":    func(st *Store, _ *repo) { st.Cfg.Caps.History = false },
	} {
		t.Run(name, func(t *testing.T) {
			st, main, dev, heard := routedStore(t)
			l := sequenceIntentMove(t, st)
			befores := []string{routedRepoState(t, main), routedRepoState(t, dev)}
			keepNone(st, dev)
			s, err := st.LandSequence(t.Context(), l, sequenceIntentMoveSays())
			if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedConflict || err.Error() != msgSequenceNoHistory.With().String() || len(s.Parts) != 0 {
				t.Errorf("%+v, %v, want refused as keeping no history", s, err)
			}
			if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
				t.Errorf("intents %v, want none", dirs)
			}
			if routedRepoState(t, main) != befores[0] || routedRepoState(t, dev) != befores[1] || len(heard()) != 0 {
				t.Error("a refused sequence wrote something")
			}
		})
	}
}

// A key that is none of the wiki's stores is refused in words of its
// own (not "keeps no history"), and no repository is made for it.
func TestSequenceHistoryRefusedNoSuchStore(t *testing.T) {
	t.Parallel()
	st, _, _, _ := routedStore(t)
	err := st.SequenceHistoryRefused("nowhere")
	if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedInvalid || err.Error() != MsgSequenceNoStore.With().String() {
		t.Errorf("%v, want refused as no such store", err)
	}
	if _, made := st.repos.by["nowhere"]; made {
		t.Error("a repository was made for a key that is no store")
	}
	if err := st.SequenceHistoryRefused("dev"); err != nil {
		t.Errorf("dev: %v, want nil", err)
	}
}
