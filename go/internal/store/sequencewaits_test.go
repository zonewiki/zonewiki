package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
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
