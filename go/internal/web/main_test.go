package web

import (
	"os"
	"testing"

	"zonewiki/internal/people"
	"zonewiki/internal/testlogtrim"
)

// TestMain: a change of the settings file, or of a space's, is taken up at
// the next request (no wait of people.ReloadEvery since the last look), for
// every test, set once before any runs, as pages' tests do.
func TestMain(m *testing.M) {
	people.ReloadEvery = 0
	os.Exit(testlogtrim.Run(m))
}
