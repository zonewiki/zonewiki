package spaces

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

// A per-client count keeps no key for a client whose asks all expired:
// else every new address (an IPv6 /64 each) would grow the map for good.
func TestHourlyCapForgetsClientsAnHourGone(t *testing.T) {
	wk := testSpaces(t, nil)
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	wk.Clock = func() time.Time { return now }
	for i := range 1000 {
		wk.ResetsByClient.Take(wk.Spaces, fmt.Sprintf("2001:db8:%x::/64", i))
	}
	now = now.Add(2 * time.Hour)
	wk.ResetsByClient.Take(wk.Spaces, "198.51.100.1")
	if n := len(wk.ResetsByClient.by); n > 1 {
		t.Errorf("%d clients kept two hours after their last ask; want only the one that asked now", n)
	}
}

func TestHourlyCap(t *testing.T) {
	t.Parallel()
	wk := testSpaces(t, nil)
	c := newHourlyCap(2)
	took := []bool{c.Take(wk.Spaces, "a"), c.Take(wk.Spaces, "a"), c.Take(wk.Spaces, "a"), c.Take(wk.Spaces, "b")}
	if want := []bool{true, true, false, true}; !slices.Equal(took, want) {
		t.Errorf("a, a, a, b took %v; want %v", took, want)
	}
}
