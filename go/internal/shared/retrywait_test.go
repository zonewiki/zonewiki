package shared

import (
	"testing"
	"time"
)

// The wait after each failure: a minute, twice as long each time, an hour
// at most.
func TestRetryWaitDoublesUpToAnHour(t *testing.T) {
	wait := time.Duration(0)
	for _, want := range []time.Duration{1, 2, 4, 8, 16, 32, 60, 60} {
		if wait = RetryWait(wait); wait != want*time.Minute {
			t.Fatalf("waits %v, want %v", wait, want*time.Minute)
		}
	}
}
