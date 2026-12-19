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

// SkippedOf finds a Skipped through any wrapping (the router names its
// store before each error), and only where it is the error's one skip: a
// join, of skips or with a failure, isn't read as the first one alone.
func TestSkippedOfFindsAWrappedSkipAlone(t *testing.T) {
	t.Parallel()
	sk := &Skipped{Entries: []string{"a: why"}, Pages: []string{"a"}}
	for _, err := range []error{sk, fmt.Errorf("dev: %w", sk), fmt.Errorf("w: %w", fmt.Errorf("dev: %w", sk))} {
		if got, ok := SkippedOf(err); !ok || got != sk {
			t.Errorf("SkippedOf(%v): %v, %v; want the Skipped", err, got, ok)
		}
	}
	fire := errors.New("disk on fire")
	for _, err := range []error{nil, fire, errors.Join(sk, sk), errors.Join(sk, fire), fmt.Errorf("dev: %w", errors.Join(sk, sk))} {
		if got, ok := SkippedOf(err); ok {
			t.Errorf("SkippedOf(%v): %v; want none", err, got)
		}
	}
}
