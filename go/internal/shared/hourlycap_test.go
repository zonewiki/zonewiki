package shared

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

type hourlyCapClock struct{ at time.Time }

func (c *hourlyCapClock) Now() time.Time { return c.at }

// A per-client count keeps no key for a client whose asks all expired:
// else every new address (an IPv6 /64 each) would grow the map for good.
func TestHourlyCapForgetsClientsAnHourGone(t *testing.T) {
	t.Parallel()
	now := &hourlyCapClock{time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)}
	c := NewHourlyCap(2)
	for i := range 1000 {
		c.Take(now, fmt.Sprintf("2001:db8:%x::/64", i))
	}
	now.at = now.at.Add(2 * time.Hour)
	c.Take(now, "198.51.100.1")
	if n := len(c.by); n > 1 {
		t.Errorf("%d clients kept two hours after their last ask; want only the one that asked now", n)
	}
}

func TestHourlyCap(t *testing.T) {
	t.Parallel()
	now := &hourlyCapClock{time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)}
	c := NewHourlyCap(2)
	took := []bool{c.Take(now, "a"), c.Take(now, "a"), c.Take(now, "a"), c.Take(now, "b")}
	now.at = now.at.Add(time.Hour)
	took = append(took, c.Take(now, "a"))
	if want := []bool{true, true, false, true, true}; !slices.Equal(took, want) {
		t.Errorf("a, a, a, b and an hour later a took %v; want %v", took, want)
	}
}
