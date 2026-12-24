package pagefiles

import (
	"errors"
	"fmt"
	"testing"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
)

// A write held back by a space's deletion is a conflict in plain words, the
// store's own (the key, the intent) only in its cause; any other error, an
// intent that can't be read among them, is as it was.
func TestSpaceErasingIsAConflictInPlainWords(t *testing.T) {
	cause := fmt.Errorf("the store %q, in the open deletion 00aa: %w", "dev", storage.ErrSpaceErasing)
	err := SpaceErasing(cause)
	if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedConflict || !errors.Is(err, storage.ErrSpaceErasing) ||
		err.Error() != "A space this change writes in is being deleted for good: nothing was written." {
		t.Errorf("answers %v", err)
	}
	for _, other := range []error{nil, storage.ErrSequenceUnread, storage.ErrSequencePending} {
		if got := SpaceErasing(other); got != other {
			t.Errorf("%v became %v", other, got)
		}
	}
}

// A write refused as the record of an unfinished change can't be read is a
// conflict in plain words, the record only in its cause; any other error is
// as it was.
func TestSequenceUnreadIsAConflictInPlainWords(t *testing.T) {
	err := SequenceUnread(fmt.Errorf("the open sequence 00aa can't be read: %w", storage.ErrSequenceUnread))
	if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedConflict || !errors.Is(err, storage.ErrSequenceUnread) || err.Error() != string(msgSequenceUnread) {
		t.Errorf("answers %v", err)
	}
	for _, other := range []error{nil, storage.ErrSpaceErasing, storage.ErrSequencePending} {
		if got := SequenceUnread(other); got != other {
			t.Errorf("%v became %v", other, got)
		}
	}
}

// A write in a space whose store isn't there to write to is a conflict in
// plain words, the store and why only in its cause; any other error is as it
// was.
func TestStoreAwayIsAConflictInPlainWords(t *testing.T) {
	err := StoreAway(fmt.Errorf("%w: the store %q isn't made yet", storage.ErrStoreAway, "dev"))
	if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedConflict || !errors.Is(err, storage.ErrStoreAway) || err.Error() != string(msgStoreAway) {
		t.Errorf("answers %v", err)
	}
	for _, other := range []error{nil, storage.ErrSpaceErasing, storage.ErrBadName} {
		if got := StoreAway(other); got != other {
			t.Errorf("%v became %v", other, got)
		}
	}
}
