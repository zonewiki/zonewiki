package mcp

import (
	"os"
	"testing"

	"zonewiki/internal/people"
	"zonewiki/internal/testlogtrim"
)

// TestMain: a settings file changed is looked at again on the next request
// (no wait of people.ReloadEvery since the last look), for every test, set
// once here, as tests that run at once share it.
func TestMain(m *testing.M) {
	people.ReloadEvery = 0
	os.Exit(testlogtrim.Run(m))
}
