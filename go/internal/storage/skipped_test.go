package storage

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// A Skipped error, wrapped or not, is told from any other failure, and its
// text names every entry it skipped.
func TestOnlySkippedTellsASkipFromAFailure(t *testing.T) {
	t.Parallel()
	sk := &Skipped{Entries: []string{"a/b.md: not a file", "c: permission denied"}}
	if !OnlySkipped(sk) || !OnlySkipped(fmt.Errorf("listing: %w", sk)) {
		t.Fatal("a Skipped, wrapped or not, isn't told as a skip")
	}
	for _, err := range []error{nil, errors.New("disk on fire"), ErrNotExist} {
		if OnlySkipped(err) {
			t.Fatalf("%v is told as a skip", err)
		}
	}
	msg := sk.Error()
	for _, want := range append([]string{"2 entries"}, sk.Entries...) {
		if !strings.Contains(msg, want) {
			t.Fatalf("Skipped's text %q lacks %q", msg, want)
		}
	}
}
