package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// sequenceWaitsMove: main/<from>.md moved to dev/<to>.md, as
// sequenceIntentMove, its pairing in its Sequence.
func sequenceWaitsMove(t *testing.T, st *Store, from, to string) (Landing, Sequence) {
	l := Landing{User: "alice", Writes: []storage.Write{{Rel: "main/" + from + ".md"}, routedText("dev/"+to+".md", "# main\n")},
		Expect: []storage.Expect{{Rel: "main/" + from + ".md", At: sequenceIntentStamp(t, st, "main/"+from+".md")}, {Rel: "dev/" + to + ".md"}}}
	seq := sequenceSays(SequenceMove)
	seq.Pairs = [][2]string{{"main/" + from + ".md", "dev/" + to + ".md"}}
	return l, seq
}

// sequenceWaitsRefused: a move of main/index.md into dev/again.md is
// refused as want says, nothing written in either store, the intents
// as they were.
func sequenceWaitsRefused(t *testing.T, st *Store, main, dev *repo, want error) {
	t.Helper()
	befores := []string{routedRepoState(t, main), routedRepoState(t, dev)}
	intents, _ := os.ReadDir(st.StatePath(sequencesFolder)) // none where it can't be listed
	l, seq := sequenceWaitsMove(t, st, "index", "again")
	if _, err := st.LandSequence(t.Context(), l, seq); !errors.Is(err, want) {
		t.Errorf("a move out of main answers %v, want %v", err, want)
	}
	if routedRepoState(t, main) != befores[0] || routedRepoState(t, dev) != befores[1] {
		t.Error("the refused move wrote something")
	}
	if got, _ := os.ReadDir(st.StatePath(sequencesFolder)); len(got) != len(intents) {
		t.Errorf("intents %v, want %v", got, intents)
	}
}

// A move out of main while main's loss of an earlier move is pending
// (failed after dev's gain, for the start) is refused before anything
// is written: moved now, the page would land in dev twice. A move into
// main (main gains only) isn't held back; after the start a move out of
// main lands, main/index.md taken away once.
func TestSequenceWaitsForAPendingLoss(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	if _, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Add other", Writes: []storage.Write{routedText("main/other.md", "# other\n")}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Add d", Writes: []storage.Write{routedText("dev/d.md", "# d\n")}}); err != nil {
		t.Fatal(err)
	}
	ctx := sequenceIntentCancelAt(t, st, StepPart, 1)
	if _, err := st.LandSequence(ctx, sequenceIntentMove(t, st), sequenceIntentMoveSays()); !errors.Is(err, context.Canceled) {
		t.Fatalf("the first move answers %v, want main's loss pending", err)
	}
	st.Steps = nil
	sequenceWaitsRefused(t, st, main, dev, storage.ErrSequencePending)
	in := Landing{User: "alice", Writes: []storage.Write{{Rel: "dev/d.md"}, routedText("main/d.md", "# d\n")},
		Expect: []storage.Expect{{Rel: "dev/d.md", At: sequenceIntentStamp(t, st, "dev/d.md")}, {Rel: "main/d.md"}}}
	if _, err := st.LandSequence(t.Context(), in, sequenceSays(SequenceMove)); err != nil {
		t.Errorf("a move into main answers %v", err)
	}
	if err := st.FinishSequences(t.Context()); err != nil {
		t.Fatal(err)
	}
	if sequenceFile(main, "main/index.md") != "" {
		t.Error("the start left main/index.md")
	}
	l, seq := sequenceWaitsMove(t, st, "other", "other")
	if _, err := st.LandSequence(t.Context(), l, seq); err != nil || sequenceFile(dev, "dev/other.md") != "# main\n" || sequenceFile(main, "main/other.md") != "" {
		t.Errorf("a move out of main after the start: %v", err)
	}
}

// Open sequences that can't be read refuse a move out of a store,
// nothing written, never read as none: .zone/sequences a file, and an
// intent.json made a folder.
func TestSequenceWaitsUnreadRefuses(t *testing.T) {
	t.Run("folder", func(t *testing.T) {
		st, main, dev, _ := routedStore(t)
		top := st.StatePath(sequencesFolder)
		if err := os.MkdirAll(filepath.Dir(top), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(top, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		sequenceWaitsRefused(t, st, main, dev, storage.ErrSequenceUnread)
	})
	t.Run("intent", func(t *testing.T) {
		st, main, dev, _ := routedStore(t)
		if err := os.MkdirAll(st.StatePath(sequencesFolder, "0123456789abcdef", "intent.json"), 0o700); err != nil {
			t.Fatal(err)
		}
		sequenceWaitsRefused(t, st, main, dev, storage.ErrSequenceUnread)
	})
}

// sequenceWaitsIntent: an open intent written by hand in st's .zone:
// its parts' stores and states, and each part's file with writes.
func sequenceWaitsIntent(t *testing.T, st *Store, parts []intentPart, files []partFile) {
	t.Helper()
	dir := st.StatePath(sequencesFolder, "00000000000000aa")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for i, f := range files {
		if err := writeJSONDurable(filepath.Join(dir, fmt.Sprintf("part-%d.json", i+1)), f); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeJSONDurable(filepath.Join(dir, "intent.json"), intentFile{Format: intentFormat, ID: "00000000000000aa", Kind: SequenceMove, Parts: parts}); err != nil {
		t.Fatal(err)
	}
}

// A loss left in main (refused as changed meanwhile: its copy kept, the
// intent for an admin) refuses a move of its old copy out of main as
// left, nothing written, while a move of another page out of main goes;
// the start keeps it while the old copy is there and clears it (the
// intent removed, logged) once that copy is removed by hand.
func TestSequenceWaitsForALeftLossOfItsOwnCopies(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	if _, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Add other", Writes: []storage.Write{routedText("main/other.md", "# other\n")}}); err != nil {
		t.Fatal(err)
	}
	st.Steps = func(step Step, _ Landing) error {
		if step == StepPart {
			st.Steps = nil
			return os.WriteFile(filepath.Join(main.dir(), "index.md"), []byte("# edited meanwhile\n"), 0o644)
		}
		return nil
	}
	if s, _ := st.LandSequence(t.Context(), sequenceIntentMove(t, st), sequenceIntentMoveSays()); len(s.Left) != 1 {
		t.Fatalf("%+v, want main's loss left", s)
	}
	if _, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Commit the edit", Also: []string{filepath.Join(main.dir(), "index.md")}}); err != nil {
		t.Fatal(err)
	}
	sequenceWaitsRefused(t, st, main, dev, storage.ErrSequenceLeft)
	l, seq := sequenceWaitsMove(t, st, "other", "other")
	if _, err := st.LandSequence(t.Context(), l, seq); err != nil || sequenceFile(dev, "dev/other.md") == "" {
		t.Errorf("a move of another page out of main: %v", err)
	}
	if log := finishStderr(t, func() { finishStart(t, st) }); !strings.Contains(log, "left") {
		t.Errorf("the start's log %q, want the loss still left", log)
	}
	sequenceIntentOf(t, st)
	at := sequenceIntentStamp(t, st, "main/index.md")
	if _, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Delete", Writes: []storage.Write{{Rel: "main/index.md"}}, Expect: []storage.Expect{{Rel: "main/index.md", At: at}}}); err != nil {
		t.Fatal(err)
	}
	if log := finishStderr(t, func() { finishStart(t, st) }); !strings.Contains(log, "cleared") {
		t.Errorf("the start's log %q, want the left loss cleared", log)
	}
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
		t.Errorf("intents %v after the old copy's removal and a start, want none", dirs)
	}
}

// A loss pending in dev of two old copies (stopped before it), one of
// them deleted before the start: the start counts that one placed and
// takes the other away, the intent closed.
func TestSequenceWaitsLossFinishedWithOneCopyDeleted(t *testing.T) {
	st, _, dev, _ := routedStore(t)
	if _, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Add f", Writes: []storage.Write{routedText("dev/f/a.md", "# a\n"), routedText("dev/f/b.md", "# b\n")}}); err != nil {
		t.Fatal(err)
	}
	stamp := func(rel string) storage.Expect { return storage.Expect{Rel: rel, At: sequenceIntentStamp(t, st, rel)} }
	l := Landing{User: "alice", Writes: []storage.Write{{Rel: "dev/f/a.md"}, {Rel: "dev/f/b.md"}, routedText("main/f/a.md", "# a\n"), routedText("main/f/b.md", "# b\n")},
		Expect: []storage.Expect{stamp("dev/f/a.md"), stamp("dev/f/b.md"), {Rel: "main/f/a.md"}, {Rel: "main/f/b.md"}}}
	ctx := sequenceIntentCancelAt(t, st, StepPart, 1)
	if _, err := st.LandSequence(ctx, l, sequenceSays(SequenceMove)); !errors.Is(err, context.Canceled) {
		t.Fatalf("the move answers %v, want dev's loss pending", err)
	}
	st.Steps = nil
	if sequenceFile(dev, "dev/f/b.md") == "" {
		t.Fatal("dev/f/b.md taken away before the start, want dev's loss pending")
	}
	if _, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Delete a", Writes: []storage.Write{{Rel: "dev/f/a.md"}}, Expect: []storage.Expect{stamp("dev/f/a.md")}}); err != nil {
		t.Fatal(err)
	}
	finishStart(t, st)
	if sequenceFile(dev, "dev/f/b.md") != "" {
		t.Error("the start left dev/f/b.md")
	}
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
		t.Errorf("intents %v, want none", dirs)
	}
}

// An open intent of a format not known, or with a part of a state not
// known, refuses a move out of a store as unread, never read as none.
func TestSequenceWaitsUnknownIntentRefuses(t *testing.T) {
	for name, f := range map[string]intentFile{
		"format": {Format: intentFormat + 1, ID: "00000000000000aa", Parts: []intentPart{{Store: "main", State: partPending}}},
		"state":  {Format: intentFormat, ID: "00000000000000aa", Parts: []intentPart{{Store: "main", State: "half"}}},
	} {
		t.Run(name, func(t *testing.T) {
			st, main, dev, _ := routedStore(t)
			sequenceWaitsIntent(t, st, []intentPart{{Store: "main", State: partPending}}, []partFile{{Store: "main", Writes: []partWrite{{Rel: "main/gone.md"}}}})
			if err := writeJSONDurable(st.StatePath(sequencesFolder, "00000000000000aa", "intent.json"), f); err != nil {
				t.Fatal(err)
			}
			sequenceWaitsRefused(t, st, main, dev, storage.ErrSequenceUnread)
		})
	}
}

// A gain after part 1 whose upload isn't there (its bytes can't be
// landed again) is left at the start with the loss after it, so a
// move of that loss's old copy is refused as left, not as pending.
func TestSequenceWaitsGainWithoutItsUploadLeft(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	text := "# n\n"
	sum := strings.Repeat("ab", 32)
	sequenceWaitsIntent(t, st, []intentPart{{Store: "dev", State: partLanded, Version: "v"}, {Store: "dev", State: partPending}, {Store: "main", State: partPending}},
		[]partFile{{Store: "dev", Writes: []partWrite{{Rel: "dev/n.md", Text: &text}}}, {Store: "dev", Writes: []partWrite{{Rel: "dev/_uploads/p.png", Upload: sum}}},
			{Store: "main", Writes: []partWrite{{Rel: "main/index.md"}}}})
	finishStderr(t, func() { finishStart(t, st) })
	if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), []string{partLanded, partLeft, partLeft}) {
		t.Errorf("states %v, want the gain and the loss after it left", sequenceIntentStates(f))
	}
	sequenceWaitsRefused(t, st, main, dev, storage.ErrSequenceLeft)
}

// A gain pending in main (no old copies there) doesn't hold back a move
// out of main; a loss pending in dev doesn't either (not a store the
// move takes from).
func TestSequenceWaitsNotForAPendingGain(t *testing.T) {
	st, main, _, _ := routedStore(t)
	text := "# g\n"
	sequenceWaitsIntent(t, st, []intentPart{{Store: "main", State: partPending}, {Store: "dev", State: partPending}},
		[]partFile{{Store: "main", Writes: []partWrite{{Rel: "main/g.md", Text: &text}}}, {Store: "dev", Writes: []partWrite{{Rel: "dev/g.md"}}}})
	l, seq := sequenceWaitsMove(t, st, "index", "again")
	if _, err := st.LandSequence(t.Context(), l, seq); err != nil || sequenceFile(main, "main/index.md") != "" {
		t.Errorf("a move out of main beside a pending gain there: %v", err)
	}
}

// Inside main, while its loss of main/index.md is pending: a rename of
// it (From), or one whose text changes (taken away beside a put), is
// refused, nothing written, so the page can't stay in both stores; its
// removal alone lands (the start finds it gone).
func TestSequenceWaitsRefusesARenameOfAnOldCopy(t *testing.T) {
	st, main, _, _ := routedStore(t)
	ctx := sequenceIntentCancelAt(t, st, StepPart, 1)
	if _, err := st.LandSequence(ctx, sequenceIntentMove(t, st), sequenceIntentMoveSays()); !errors.Is(err, context.Canceled) {
		t.Fatalf("the first move answers %v, want main's loss pending", err)
	}
	st.Steps = nil
	at := sequenceIntentStamp(t, st, "main/index.md")
	text := "# main\n"
	for _, l := range []Landing{
		{User: "alice", Message: "Rename", Writes: []storage.Write{{Rel: "main/renamed.md", From: "main/index.md"}}, Expect: []storage.Expect{{Rel: "main/index.md", At: at}, {Rel: "main/renamed.md"}}},
		{User: "alice", Message: "Rename", Writes: []storage.Write{{Rel: "main/index.md"}, {Rel: "main/renamed.md", Text: &text}}, Expect: []storage.Expect{{Rel: "main/index.md", At: at}, {Rel: "main/renamed.md"}}},
	} {
		before := routedRepoState(t, main)
		if _, err := st.LandWrites(t.Context(), l); !errors.Is(err, storage.ErrSequencePending) || routedRepoState(t, main) != before {
			t.Errorf("a rename of the old copy answers %v, want refused, nothing written", err)
		}
	}
	if _, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Delete", Writes: []storage.Write{{Rel: "main/index.md"}}, Expect: []storage.Expect{{Rel: "main/index.md", At: at}}}); err != nil {
		t.Errorf("the old copy's removal: %v", err)
	}
}

// unnoted, the note after part 1 failed with main's loss not landed:
// Pending where the intent reads back with it pending, the change made;
// Unknown where it doesn't read (made in part); Stopped where a MayFail
// write failed and it reads back (the start keeps the old copy), else
// Unknown; with a gain after the note, the loss Pending all the
// same and the change made in part.
func TestSequenceWaitsUnnotedReadsTheIntentBack(t *testing.T) {
	gain, loss := seqPart{SequencePart: SequencePart{Key: "dev", Puts: true}}, seqPart{SequencePart: SequencePart{Key: "main", Removes: true}}
	noted := errors.New("note failed")
	in := func(f any) *sequenceIntent {
		dir := t.TempDir()
		if f != nil {
			if err := writeJSONDurable(filepath.Join(dir, "intent.json"), f); err != nil {
				t.Fatal(err)
			}
		}
		return &sequenceIntent{dir: dir}
	}
	pending := intentFile{Parts: []intentPart{{Store: "dev", State: partPending}, {Store: "main", State: partPending}}}
	cases := []struct {
		name    string
		in      *sequenceIntent
		parts   []seqPart
		stopped bool
		want    SequenceLanded
		made    bool // all made but the losses (no "in part")
	}{
		{"pending", in(pending), []seqPart{gain, loss}, false, SequenceLanded{Pending: []storage.StoreKey{"main"}}, true},
		{"unread", in(nil), []seqPart{gain, loss}, false, SequenceLanded{Unknown: []storage.StoreKey{"main"}}, false},
		{"stopped", in(pending), []seqPart{gain, loss}, true, SequenceLanded{Stopped: true}, false},
		{"stopped unread", in(nil), []seqPart{gain, loss}, true, SequenceLanded{Unknown: []storage.StoreKey{"main"}}, false},
		{"gain after", in(intentFile{Parts: append(pending.Parts, intentPart{Store: "main", State: partPending})}), []seqPart{gain, gain, loss}, false, SequenceLanded{Pending: []storage.StoreKey{"main"}}, false},
	}
	for _, c := range cases {
		var s SequenceLanded
		err := s.unnoted(c.in, c.parts, 0, c.stopped, noted)
		if !pagefiles.WrittenAnyway(err) || !errors.Is(err, noted) || s.Stopped != c.want.Stopped || !slices.Equal(s.Pending, c.want.Pending) || !slices.Equal(s.Unknown, c.want.Unknown) {
			t.Errorf("%s: %+v, %v, want %+v", c.name, s, err, c.want)
		}
		if made := !strings.Contains(err.Error(), "in part"); made != c.made {
			t.Errorf("%s: %v, want made %v", c.name, err, c.made)
		}
	}
}

// A note that fails (intent.json made a folder) after a gain whose
// MayFail write failed: the intent doesn't read back, so the loss after
// it is told Unknown (can't be told), never as nothing kept.
func TestSequenceWaitsUnnotedAfterAFailedMayFail(t *testing.T) {
	st, main, _, _ := routedStore(t)
	const from, to = "main/_uploads/p.png", "dev/_uploads/p.png"
	if _, err := st.LandWrites(t.Context(), Landing{Message: "Add p", Writes: []storage.Write{routedText(from, "png")}}); err != nil {
		t.Fatal(err)
	}
	st.Steps = func(step Step, _ Landing) error {
		if step != StepTell {
			return nil
		}
		st.Steps = nil
		dir, _ := sequenceIntentOf(t, st)
		if err := os.Remove(filepath.Join(dir, "intent.json")); err != nil {
			return err
		}
		return os.MkdirAll(filepath.Join(dir, "intent.json", "x"), 0o700)
	}
	put := storage.Write{Rel: to, Size: 3, MayFail: true, Body: func(w io.Writer) error { _, err := w.Write([]byte("png!")); return err }}
	s, err := st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{{Rel: from}, put, routedText("dev/n.md", "# n\n")}}, sequenceSays(SequenceMove))
	if !pagefiles.WrittenAnyway(err) || s.Stopped || !slices.Equal(s.Unknown, []storage.StoreKey{"main"}) {
		t.Errorf("%+v, %v, want main's loss unknown, made in part", s, err)
	}
	if sequenceFile(main, from) != "png" {
		t.Error("the upload must stay in main")
	}
}

// sequenceWaitsLeftIntent: an open intent whose dev gain landed and
// whose loss of main/index.md was left with why.
func sequenceWaitsLeftIntent(t *testing.T, st *Store, why string) {
	t.Helper()
	text := "# n\n"
	sequenceWaitsIntent(t, st, []intentPart{{Store: "dev", State: partLanded, Version: "v"}, {Store: "main", State: partLeft, Why: why}},
		[]partFile{{Store: "dev", Writes: []partWrite{{Rel: "dev/index.md", Text: &text}}}, {Store: "main", Writes: []partWrite{{Rel: "main/index.md"}}}})
}

// A refusal for a left loss names the old copy it would move and tells
// a loss left behind a gain that didn't land whole (its copy may be the
// only one) from one left as changed.
func TestSequenceWaitsLeftNamesItsCopy(t *testing.T) {
	for why, notWhole := range map[string]bool{"": false, whyGainFailed: true} {
		t.Run(fmt.Sprint(notWhole), func(t *testing.T) {
			st, _, _, _ := routedStore(t)
			sequenceWaitsLeftIntent(t, st, why)
			l, seq := sequenceWaitsMove(t, st, "index", "again")
			_, err := st.LandSequence(t.Context(), l, seq)
			if c := (*storage.LeftCopyError)(nil); !errors.As(err, &c) || c.Rel != "main/index.md" || c.NotWhole != notWhole || !errors.Is(err, storage.ErrSequenceLeft) {
				t.Errorf("the move answers %v, want the left copy main/index.md, not whole %t", err, notWhole)
			}
		})
	}
}

// A left loss holds back only a move of its old copies: a move whose
// writes only edit the old copy (links re-pointed in it) goes.
func TestSequenceWaitsLeftLetsAnEditOfItsCopyGo(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	if _, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Add other", Writes: []storage.Write{routedText("main/other.md", "# other\n")}}); err != nil {
		t.Fatal(err)
	}
	sequenceWaitsLeftIntent(t, st, "")
	l, seq := sequenceWaitsMove(t, st, "other", "other")
	l.Writes = append(l.Writes, routedText("main/index.md", "# main, its link re-pointed\n"))
	l.Expect = append(l.Expect, storage.Expect{Rel: "main/index.md", At: sequenceIntentStamp(t, st, "main/index.md")})
	if _, err := st.LandSequence(t.Context(), l, seq); err != nil || sequenceFile(dev, "dev/other.md") == "" || sequenceFile(main, "main/index.md") == "" {
		t.Errorf("a move editing the left old copy: %v", err)
	}
}

// A loss left behind a gain left (the walk stops at the gain for good)
// is still cleared by the start once its old copy is removed: clearing
// only notes what is gone; the gain stays left, the intent kept.
func TestSequenceWaitsLeftClearedBehindALeftGain(t *testing.T) {
	st, _, _, _ := routedStore(t)
	text := "# n\n"
	sequenceWaitsIntent(t, st, []intentPart{{Store: "dev", State: partLanded, Version: "v"}, {Store: "dev", State: partLeft, Why: whyUploadLost}, {Store: "main", State: partLeft, Why: whyGainFailed}},
		[]partFile{{Store: "dev", Writes: []partWrite{{Rel: "dev/n.md", Text: &text}}}, {Store: "dev", Writes: []partWrite{{Rel: "dev/_uploads/p.png", Upload: strings.Repeat("ab", 32)}}},
			{Store: "main", Writes: []partWrite{{Rel: "main/index.md"}}}})
	at := sequenceIntentStamp(t, st, "main/index.md")
	if _, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Delete", Writes: []storage.Write{{Rel: "main/index.md"}}, Expect: []storage.Expect{{Rel: "main/index.md", At: at}}}); err != nil {
		t.Fatal(err)
	}
	if log := finishStderr(t, func() { finishStart(t, st) }); !strings.Contains(log, "cleared") {
		t.Errorf("the start's log %q, want the left loss cleared", log)
	}
	if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), []string{partLanded, partLeft, partLanded}) {
		t.Errorf("states %v, want the loss cleared, the gain left", sequenceIntentStates(f))
	}
}

// A left loss whose store is no longer the wiki's, or whose store's
// folder isn't there, is not cleared though its old copy doesn't read:
// logged left, the intent kept.
func TestSequenceWaitsLeftKeptWithoutItsStore(t *testing.T) {
	for name, store := range map[string]storage.StoreKey{"not the wiki's": "gone", "folder missing": "dev"} {
		t.Run(name, func(t *testing.T) {
			st, _, dev, _ := routedStore(t)
			text := "# n\n"
			sequenceWaitsIntent(t, st, []intentPart{{Store: "main", State: partLanded, Version: "v"}, {Store: store, State: partLeft}},
				[]partFile{{Store: "main", Writes: []partWrite{{Rel: "main/n.md", Text: &text}}}, {Store: store, Writes: []partWrite{{Rel: "dev/n.md"}}}})
			if store == "dev" {
				if err := os.Rename(dev.dir(), dev.dir()+".away"); err != nil {
					t.Fatal(err)
				}
			}
			if log := finishStderr(t, func() { finishStart(t, st) }); strings.Contains(log, "cleared") {
				t.Errorf("the start's log %q, want the loss kept left", log)
			}
			if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), []string{partLanded, partLeft}) {
				t.Errorf("states %v, want the loss left", sequenceIntentStates(f))
			}
		})
	}
}
