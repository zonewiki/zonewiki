package storetest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"zonewiki/internal/storage"
)

// failingStoreT: a test's Cleanup and Errorf alone, kept to be looked at.
type failingStoreT struct {
	testing.TB
	ends []func()
	errs []string
}

func (f *failingStoreT) Cleanup(end func()) { f.ends = append(f.ends, end) }
func (f *failingStoreT) Errorf(format string, args ...any) {
	f.errs = append(f.errs, fmt.Sprintf(format, args...))
}

// failingStorePages: a store of pages that each read.
type failingStorePages struct{ storage.Store }

func (failingStorePages) Read(context.Context, string) (string, storage.Stamp, error) {
	return "text", storage.Stamp{}, nil
}

// A word that fails a read of the store fails that one alone, and a word
// that failed none, set back since or not, fails the test at its end.
func TestFailingStoreTellsAWordThatFailedNoRead(t *testing.T) {
	for _, c := range []struct {
		words []string
		errs  []string
	}{
		{nil, nil},
		{[]string{"Read main/p", ""}, nil},
		{[]string{"Read p", ""}, []string{`FailingStore: no read failed by "Read p"`}},
		{[]string{"Read main/p", "Raed main/p"}, []string{`FailingStore: no read failed by "Raed main/p"`}},
	} {
		ft := &failingStoreT{TB: t}
		fail, wrap := Failing(ft)
		s := wrap(failingStorePages{})
		for _, *fail = range c.words {
			_, _, other := s.Read(context.Background(), "main/other")
			if _, _, err := s.Read(context.Background(), "main/p"); errors.Is(err, ErrFailing) != (*fail == "Read main/p") || other != nil {
				t.Errorf("%q: main/p %v, main/other %v", *fail, err, other)
			}
		}
		for _, end := range ft.ends {
			end()
		}
		if !slices.Equal(ft.errs, c.errs) {
			t.Errorf("%q: the test's end says %q, want %q", c.words, ft.errs, c.errs)
		}
	}
	ft := &failingStoreT{TB: t}
	fail, _ := Failing(ft)
	*fail = "Names" // and no read at all since
	if ft.ends[0](); len(ft.errs) != 1 {
		t.Errorf("a word set and nothing read: %q", ft.errs)
	}
}
