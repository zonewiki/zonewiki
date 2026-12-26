package store

import (
	"errors"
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
	t.Parallel()
	st, _ := spaceEraseWiki(t)
	spaceUnderwayIs(t, st, "nothing", false)
	si := spaceEraseWritten(t, st, "dev")
	names, calls := spaceEraseCalls(st, si.ID)
	spaceUnderwayIs(t, st, "the intent", true)
	for _, name := range names {
		if err := calls[name](); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		spaceUnderwayIs(t, st, name, name != "remove")
	}
}

// An intent that can't be read, one of an older version's direction too, is
// an error, never "nothing underway".
func TestSpaceUnderwayUnreadIsAnError(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"{", `{"format": 1, "id": "00000000000000bb", "kind": "space", "user": "alice", "at": "", "rename": ["~/alice/plans", "plans"], "direction": "share", "file": {}, "stage": "own"}`} {
		st := scannedStore(t, false, "main", "dev")
		spaceIntentFileAt(t, st, "00000000000000bb", text)
		if _, err := st.SpaceUnderway(); !errors.Is(err, storage.ErrSequenceUnread) {
			t.Errorf("%s: %v", text, err)
		}
	}
}
