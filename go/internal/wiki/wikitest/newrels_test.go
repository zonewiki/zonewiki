package wikitest

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// newRelsTB: a test New fails, its words kept (Fatal, Fatalf) and its
// goroutine ended there, as the testing package ends a test's.
type newRelsTB struct {
	testing.TB
	failed string
}

func (r *newRelsTB) Helper() {}

func (r *newRelsTB) Fatal(args ...any) { r.failed = fmt.Sprint(args...); runtime.Goexit() }

func (r *newRelsTB) Fatalf(format string, args ...any) {
	r.failed = fmt.Sprintf(format, args...)
	runtime.Goexit()
}

// newRelsFailure: what New says, failing, of these pages ("" where it
// didn't fail).
func newRelsFailure(t *testing.T, pages map[string]string) string {
	return newRelsFailureOf(t, func(tb testing.TB) { New(tb, pages) })
}

// newRelsFailureOf: what do says, failing in its TB ("" where it didn't
// fail).
func newRelsFailureOf(t *testing.T, do func(tb testing.TB)) string {
	r := &newRelsTB{TB: t}
	done := make(chan struct{})
	go func() {
		defer close(done)
		do(r)
	}()
	<-done
	return r.failed
}

// pagesInNoStoreAtEnd: what a test of New's wiki with pages main/x and
// dev/y says when it ends, dev made a space where devMade.
func pagesInNoStoreAtEnd(t *testing.T, devMade bool) string {
	r := &newRelsTB{TB: t}
	t.Run("pages", func(t *testing.T) {
		r.TB = &newRelsEnd{T: t, r: r}
		wk := New(r, map[string]string{"main/x": "# X\n", "dev/y": "# Y\n"})
		if devMade {
			WithGroups(t, wk, nil, "alice:dev")
		}
	})
	return r.failed
}

// newRelsEnd: a test whose Errorf at its end is kept in r, not failed.
type newRelsEnd struct {
	*testing.T
	r *newRelsTB
}

func (e *newRelsEnd) Errorf(format string, args ...any) { e.r.failed = fmt.Sprintf(format, args...) }

// New takes wiki rels: a page in a space's store (main/x, dev/x) is
// made, one in no store (a bare slug, a file at the wiki's top, one under
// spaces/) fails the test with "name the page's space", so no test passes
// on a page that is no one's.
func TestWikitestNewRefusesRelInNoStore(t *testing.T) {
	for _, rel := range []string{"x", "spaces/dev/x", "_tasks/notes", "~/alice/x"} {
		if got := newRelsFailure(t, map[string]string{rel: "# X\n"}); !strings.Contains(got, "name the page's space") || !strings.Contains(got, rel) {
			t.Errorf("%s: New failed with %q, want it to name the rel and say \"name the page's space\"", rel, got)
		}
	}
	if got := pagesInNoStoreAtEnd(t, true); got != "" {
		t.Fatalf("a page of dev, made a space: %s", got)
	}
	if got := pagesInNoStoreAtEnd(t, false); !strings.Contains(got, "name the page's space") {
		t.Fatalf("a page of dev, never a space: %q, want the test failed", got)
	}
	wk := New(t, map[string]string{"main/x": "# X\n"})
	if b, err := os.ReadFile(filepath.Join(wk.Store.Cfg.Data, "main", "x.md")); err != nil || string(b) != "# X\n" {
		t.Fatalf("main/x.md holds %q, %v", b, err)
	}
}
