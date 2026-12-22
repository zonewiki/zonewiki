package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/storage"
)

// spaceUnderwayIs: whether a space is underway, as SpaceUnderway tells it
// after what.
func spaceUnderwayIs(t *testing.T, st *Store, after string, want bool) {
	t.Helper()
	if got, err := st.SpaceUnderway(); got != want || err != nil {
		t.Errorf("after %s: %v, %v; want %v", after, got, err, want)
	}
}

// A deletion for good is underway at every stage until its intent is gone.
func TestSpaceUnderwayWhileOneIsErased(t *testing.T) {
	st, _ := spaceEraseWiki(t)
	spaceUnderwayIs(t, st, "nothing", false)
	si := spaceEraseWritten(t, st, "dev", "")
	names, calls := spaceEraseCalls(st, si.ID)
	spaceUnderwayIs(t, st, "the intent", true)
	for _, name := range names {
		if err := calls[name](); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		spaceUnderwayIs(t, st, name, name != "remove")
	}
}

// A move is underway until its stage "renamed"; an intent that can't be
// read is an error, never none.
func TestSpaceUnderwayUntilAMoveIsRenamed(t *testing.T) {
	st := firstWriteStore(t, false, "main", "dev")
	si, err := st.WriteSpaceIntent(SpaceIntent{User: "alice", Old: "~/alice/plans", New: "plans", Direction: SpaceShare, File: []byte("{}")})
	if err != nil {
		t.Fatal(err)
	}
	spaceUnderwayIs(t, st, "the intent", true)
	for _, stage := range spaceStages[1:] {
		if err := st.StageSpaceIntent(si.ID, stage); err != nil {
			t.Fatal(err)
		}
		spaceUnderwayIs(t, st, "the stage "+stage, stage == SpaceStageFiles)
	}
	if err := os.WriteFile(filepath.Join(st.StatePath(sequencesFolder), si.ID, "intent.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SpaceUnderway(); !errors.Is(err, storage.ErrSequenceUnread) {
		t.Errorf("unread: %v", err)
	}
}
