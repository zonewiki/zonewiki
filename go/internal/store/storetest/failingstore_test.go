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

func (failingStorePages) TextsAt(_ context.Context, ask []storage.At, see func(int, string, error) bool) error {
	for i, at := range ask {
		text, err := "text of "+at.Rel, error(nil)
		if at.Rel == "main/none.md" {
			text, err = "", storage.ErrNotExist
		}
		if !see(i, text, err) {
			return nil
		}
	}
	return errFailingStoreWhole
}

// errFailingStoreWhole: failingStorePages' TextsAt failing after its files.
var errFailingStoreWhole = errors.New("the history failed")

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

// Texts read together: the one that fails is handed out in its place with
// its error and no text, the others as the store gives them, a missing one
// as missing; the store's own failure and the reader's stop go through.
func TestADoublesTextsReadTogetherFailOneByOne(t *testing.T) {
	fail, wrap := Failing(t)
	*fail = "TextAt main/b.md"
	errFault := errors.New("a fault")
	var asked []string
	fault := Fault(func(op, arg string) error {
		asked = append(asked, op+" "+arg)
		if arg == FaultAt("v2", "main/b.md") {
			return errFault
		}
		return nil
	})
	ask := []storage.At{{Version: "v1", Rel: "main/a.md"}, {Version: "v2", Rel: "main/b.md"}, {Version: "v3", Rel: "main/none.md"}}
	for _, c := range []struct {
		name  string
		store storage.Store
		fails error
	}{
		{"FailingStore", wrap(failingStorePages{}), ErrFailing},
		{"FaultStore", FaultStore{Store: failingStorePages{}, Fault: &fault}, errFault},
	} {
		wants := []struct {
			text string
			err  error
		}{{"text of main/a.md", nil}, {"", c.fails}, {"", storage.ErrNotExist}}
		for _, stop := range []int{len(ask), 1} { // the file see says stop at
			seen := 0
			err := c.store.TextsAt(context.Background(), ask, func(i int, text string, err error) bool {
				if i != seen || text != wants[i].text || !errors.Is(err, wants[i].err) {
					t.Errorf("%s: file %d (the %d. handed out): %q, %v; want %q, %v", c.name, i, seen, text, err, wants[i].text, wants[i].err)
				}
				seen++
				return i != stop
			})
			if whole := stop == len(ask); seen != min(stop+1, len(ask)) || errors.Is(err, errFailingStoreWhole) != whole || !whole && err != nil {
				t.Errorf("%s stopped at %d: %d files handed out, %v", c.name, stop, seen, err)
			}
		}
	}
	if want := []string{"At v1:main/a.md", "At v2:main/b.md", "At v3:main/none.md"}; !slices.Equal(asked, append(want, want...)) {
		t.Errorf("the fault was asked %q, want each file twice", asked)
	}
}
