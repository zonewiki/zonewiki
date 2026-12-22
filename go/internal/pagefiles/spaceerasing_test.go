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
