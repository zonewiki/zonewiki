package pagefiles

import (
	"errors"
	"fmt"
	"testing"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
)

// A landing across stores is refused as a conflict with the one message,
// which names no store; it stays storage.ErrAcrossStores for who tells it
// apart; any other error passes as it is.
func TestAcrossStoresRefusal(t *testing.T) {
	t.Parallel()
	cause := fmt.Errorf("main and dev: %w", storage.ErrAcrossStores)
	err := AcrossStores(cause)
	if !errors.Is(err, storage.ErrAcrossStores) || !errors.Is(err, cause) {
		t.Errorf("%v: no longer the cause", err)
	}
	re, ok := refusal.RefusalOf(err)
	if !ok || re.Kind != refusal.RefusedConflict || re.Text() != string(msgAcrossStores) || err.Error() != string(msgAcrossStores) {
		t.Errorf("%q: %+v %v, want the conflict %q", err, re, ok, msgAcrossStores)
	}
	other := errors.New("disk full")
	if got := AcrossStores(other); got != other {
		t.Errorf("AcrossStores(other) = %v", got)
	}
	if AcrossStores(nil) != nil {
		t.Error("AcrossStores(nil) is not nil")
	}
}
