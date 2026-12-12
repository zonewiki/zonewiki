package store

import (
	"testing"
	"zonewiki/internal/people"
)

// swapSettingsStore: a store of its own (as testStore) whose
// SettingsSwapped hook records, at each call, the settings then in effect
// and whether FlightMu was held (TryLock failing), so that a test sees
// the old settings forgotten in the step that swaps the new ones in.
func swapSettingsStore(t *testing.T) (*Store, *[]*Settings, *[]bool) {
	t.Helper()
	var st *Store
	var seen []*Settings
	var locked []bool
	st, err := NewIn(t.TempDir(), nil, "noshare = #noshare\n", func(Commit) {}, func() {
		seen = append(seen, st.Current.Load())
		free := st.FlightMu.TryLock()
		if free {
			st.FlightMu.Unlock()
		}
		locked = append(locked, !free)
	}, func(old, s *Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	return st, &seen, &locked
}

func newSwapSettings(t *testing.T) *Settings {
	t.Helper()
	s, err := people.LoadSettings(nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// With no request running, BetweenRequests swaps the settings in at once
// and tells SettingsSwapped in the same step: under FlightMu, the new
// settings already in effect.
func TestSwapSettingsNoRequestTellsSwappedUnderFlightMu(t *testing.T) {
	st, seen, locked := swapSettingsStore(t)
	*seen, *locked = nil, nil
	s := newSwapSettings(t)
	st.BetweenRequests(s)
	if len(*seen) != 1 {
		t.Fatalf("SettingsSwapped called %d times, want 1", len(*seen))
	}
	if (*seen)[0] != s {
		t.Error("SettingsSwapped ran before the new settings were in effect")
	}
	if !(*locked)[0] {
		t.Error("SettingsSwapped ran without FlightMu held: a request could begin between swap and forgetting")
	}
	if st.Current.Load() != s {
		t.Error("the new settings are not in effect")
	}
}

// With a request running, the swap (and its SettingsSwapped) waits for
// the request's end, which does both under FlightMu.
func TestSwapSettingsWaitsForRequestEnd(t *testing.T) {
	st, seen, locked := swapSettingsStore(t)
	*seen, *locked = nil, nil
	before := st.Current.Load()
	st.BeginRequest()
	s := newSwapSettings(t)
	st.BetweenRequests(s)
	st.FlightMu.Lock()
	n := len(*seen)
	st.FlightMu.Unlock()
	if n != 0 || st.Current.Load() != before {
		t.Fatalf("settings swapped (%d SettingsSwapped) while a request ran", n)
	}
	st.EndRequest()
	st.Draining.Wait()
	if len(*seen) != 1 {
		t.Fatalf("SettingsSwapped called %d times after the request ended, want 1", len(*seen))
	}
	if (*seen)[0] != s || !(*locked)[0] {
		t.Error("SettingsSwapped not told under FlightMu with the new settings in effect")
	}
	if st.Current.Load() != s {
		t.Error("the new settings are not in effect after the request ended")
	}
}
