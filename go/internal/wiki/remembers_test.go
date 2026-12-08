package wiki_test

import (
	"testing"
	"time"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// Remembers: a wrong try is remembered for a day after it, and a right one
// for the same account forgets it; a client's total alone isn't asked.
func TestThrottleRemembersADay(t *testing.T) {
	wk := wiki.NewWiki()
	at := wikitest.Clock(t, wk, time.Unix(1_000_000, 0))
	th := wiki.NewThrottle()
	if th.Remembers(wk) {
		t.Fatal("a new throttle remembers")
	}
	th.Failed(wk, "x", "alice")
	if !th.Remembers(wk) {
		t.Fatal("a wrong try isn't remembered")
	}
	*at = at.Add(24*time.Hour - time.Nanosecond)
	if !th.Remembers(wk) {
		t.Fatal("forgotten before a day")
	}
	th.Failed(wk, "y", "bob") // later: the older one alone is past
	*at = at.Add(time.Nanosecond)
	if !th.Remembers(wk) {
		t.Fatal("a newer wrong try isn't remembered once an older one is a day old")
	}
	*at = at.Add(24*time.Hour - time.Nanosecond)
	if th.Remembers(wk) {
		t.Fatal("remembered a day after the last wrong try")
	}

	th.Failed(wk, "x", "alice")
	th.Succeeded("x", "alice")
	if th.Remembers(wk) {
		t.Fatal("remembered a wrong try a right one cleared")
	}
}
