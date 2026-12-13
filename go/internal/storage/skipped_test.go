package storage

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// A Skipped error, wrapped or not, alone or joined with other skips, is
// told from any other failure, and from a skip joined with one (what was
// handed out with it isn't all else); its text names every entry it skipped.
func TestOnlySkippedTellsASkipFromAFailure(t *testing.T) {
	t.Parallel()
	sk := &Skipped{Entries: []string{"a/b.md: not a file", "c: permission denied"}}
	if !OnlySkipped(sk) || !OnlySkipped(fmt.Errorf("listing: %w", sk)) || !OnlySkipped(errors.Join(sk, fmt.Errorf("b: %w", sk))) {
		t.Fatal("a Skipped, wrapped or not, isn't told as a skip")
	}
	fire := errors.New("disk on fire")
	for _, err := range []error{nil, fire, ErrNotExist, errors.Join(sk, fire), fmt.Errorf("%w; %w", fire, sk), errors.Join(), fmt.Errorf("%w", errors.Join(nil, sk, ErrNotExist))} {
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
