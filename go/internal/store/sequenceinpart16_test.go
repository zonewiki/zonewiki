package store

import (
	"errors"
	"testing"

	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// SequenceLanded.InPart, case by case: made in part where a later part
// ended the sequence or a loss is left or pending; not where nothing
// landed, every part landed, the error says nothing written, or every
// part is in place with one not committed.
func TestSequenceLandedInPart(t *testing.T) {
	t.Parallel()
	inPart := pagefiles.MadeInPart("a change across stores made in part", storage.ErrChanged)
	notCommitted := pagefiles.NotCommitted(storage.ErrNotCommitted)
	for _, c := range []struct {
		name string
		s    SequenceLanded
		err  error
		want bool
	}{
		{"nothing landed", SequenceLanded{}, inPart, false},
		{"every part landed", SequenceLanded{ID: "s"}, nil, false},
		{"refused, nothing written", SequenceLanded{ID: "s"}, storage.ErrChanged, false},
		{"a later part refused", SequenceLanded{ID: "s"}, inPart, true},
		{"in place, one part uncommitted", SequenceLanded{ID: "s"}, notCommitted, false},
		{"uncommitted, a loss pending", SequenceLanded{ID: "s", Pending: []storage.StoreKey{"main"}}, notCommitted, true},
		{"uncommitted, a loss left", SequenceLanded{ID: "s", Left: []storage.StoreKey{"main"}}, notCommitted, true},
		{"a loss left, said made", SequenceLanded{ID: "s", Left: []storage.StoreKey{"main"}}, inPart, true},
		{"a loss left, the error not written", SequenceLanded{ID: "s", Left: []storage.StoreKey{"main"}}, errors.New("failed"), false},
	} {
		if got := c.s.InPart(c.err); got != c.want {
			t.Errorf("%s: InPart %v, want %v", c.name, got, c.want)
		}
	}
}
