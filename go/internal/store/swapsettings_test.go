package store

import (
	"testing"
	"zonewiki/internal/people"
)

func newSwapSettings(t *testing.T) *Settings {
	t.Helper()
	s, err := people.LoadSettings(nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// With no request running, BetweenRequests swaps the settings in at once.
func TestSwapSettingsAtOnceWithNoRequest(t *testing.T) {
	st := testStore(t, nil)
	s := newSwapSettings(t)
	st.BetweenRequests(s)
	if st.Settings() != s {
		t.Error("the new settings are not in effect")
	}
}

// With a request running, the swap waits for the request's end, which
// does it.
func TestSwapSettingsWaitsForRequestEnd(t *testing.T) {
	st := testStore(t, nil)
	before := st.Settings()
	st.BeginRequest()
	s := newSwapSettings(t)
	st.BetweenRequests(s)
	if st.Settings() != before {
		t.Fatal("settings swapped while a request ran")
	}
	st.EndRequest()
	if st.Settings() != s {
		t.Error("the new settings are not in effect after the request ended")
	}
}
