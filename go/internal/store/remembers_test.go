package store

import (
	"testing"
	"time"
)

// Remembers: a wrong try is remembered for a day after it, and a right one
// for the same account forgets it; a client's total alone isn't asked.
func TestThrottleRemembersADay(t *testing.T) {
	t.Parallel()
	st := startedStore(t, nil)
	at := clock(t, st, time.Unix(1_000_000, 0))
	th := NewThrottle()
	if th.Remembers(st) {
		t.Fatal("a new throttle remembers")
	}
	th.Failed(st, "x", "alice")
	if !th.Remembers(st) {
		t.Fatal("a wrong try isn't remembered")
	}
	*at = at.Add(24*time.Hour - time.Nanosecond)
	if !th.Remembers(st) {
		t.Fatal("forgotten before a day")
	}
	th.Failed(st, "y", "bob") // later: the older one alone is past
	*at = at.Add(time.Nanosecond)
	if !th.Remembers(st) {
		t.Fatal("a newer wrong try isn't remembered once an older one is a day old")
	}
	*at = at.Add(24*time.Hour - time.Nanosecond)
	if th.Remembers(st) {
		t.Fatal("remembered a day after the last wrong try")
	}

	th.Failed(st, "x", "alice")
	th.Succeeded("x", "alice")
	if th.Remembers(st) {
		t.Fatal("remembered a wrong try a right one cleared")
	}
}
