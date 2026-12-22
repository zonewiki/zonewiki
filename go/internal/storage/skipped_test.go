package storage

import (
	"errors"
	"fmt"
	"reflect"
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

// OnlyPagesSkipped tells a skip whose every entry is a page, alone or
// joined, from one of a folder, of an entry it doesn't name, or a failure.
func TestOnlyPagesSkippedTakesNoFolder(t *testing.T) {
	t.Parallel()
	page := &Skipped{Entries: []string{"a: why"}, Pages: []string{"a"}}
	folder := &Skipped{Entries: []string{"b: why"}, Folders: []string{"b"}}
	if !OnlyPagesSkipped(page) || !OnlyPagesSkipped(errors.Join(page, fmt.Errorf("dev: %w", page))) {
		t.Error("a skip of pages alone isn't told as one")
	}
	for _, err := range []error{nil, folder, errors.Join(page, folder), &Skipped{Entries: []string{"c: why"}}, errors.Join(page, ErrNotExist)} {
		if OnlyPagesSkipped(err) {
			t.Errorf("%v is told as a skip of pages alone", err)
		}
	}
}

// SkippedOf finds a Skipped through any wrapping (the router names its
// store before each error), and merges a join of skips alone (the
// router's fan-out joins each store's) into one, every list summed: a
// join with any failure, or of nothing, is no skip.
func TestSkippedOfFindsAWrappedSkipAlone(t *testing.T) {
	t.Parallel()
	sk := &Skipped{Entries: []string{"a: why"}, Pages: []string{"a"}}
	for _, err := range []error{sk, fmt.Errorf("dev: %w", sk), fmt.Errorf("w: %w", fmt.Errorf("dev: %w", sk))} {
		if got, ok := SkippedOf(err); !ok || got != sk {
			t.Errorf("SkippedOf(%v): %v, %v; want the Skipped", err, got, ok)
		}
	}
	fire := errors.New("disk on fire")
	for _, err := range []error{nil, fire, errors.Join(), errors.Join(sk, fire), fmt.Errorf("dev: %w", errors.Join(sk, fire)),
		errors.Join(fmt.Errorf("dev: %w", sk), errors.Join(sk, fire)), fmt.Errorf("%w; %w", sk, ErrNotExist)} {
		if got, ok := SkippedOf(err); ok {
			t.Errorf("SkippedOf(%v): %v; want none", err, got)
		}
	}
	other := &Skipped{Entries: []string{"b/c: why", "d: why"}, Folders: []string{"d"}, Pages: []string{"b/c"}, Files: []string{"e"}}
	want := &Skipped{Entries: []string{"a: why", "b/c: why", "d: why", "a: why"}, Folders: []string{"d"}, Pages: []string{"a", "b/c", "a"}, Files: []string{"e"}}
	for _, err := range []error{errors.Join(sk, other, sk), fmt.Errorf("w: %w", errors.Join(fmt.Errorf("main: %w", sk), errors.Join(other, sk))),
		fmt.Errorf("%w; %w", sk, errors.Join(other, fmt.Errorf("dev: %w", sk)))} {
		got, ok := SkippedOf(err)
		if !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("SkippedOf(%v): %+v, %v; want %+v", err, got, ok, want)
		}
	}
}

// UnreadPages tells a skip that left out a page's text, alone or joined
// with others, from one of a page's name on no file, a folder's, a failure.
func TestUnreadPagesTellsATextLeftOut(t *testing.T) {
	t.Parallel()
	pipe := &Skipped{Entries: []string{"a: no file"}, Pages: []string{"a"}}
	unread := &Skipped{Entries: []string{"b: denied"}, Pages: []string{"b"}, Unread: []string{"b"}}
	if !UnreadPages(unread) || !UnreadPages(errors.Join(pipe, fmt.Errorf("dev: %w", unread))) {
		t.Error("a text left out isn't told")
	}
	for _, err := range []error{nil, pipe, &Skipped{Entries: []string{"c: denied"}, Folders: []string{"c"}}, errors.Join(unread, ErrNotExist)} {
		if UnreadPages(err) {
			t.Errorf("%v is told as a text left out", err)
		}
	}
}
