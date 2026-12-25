package sharedtest

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"zonewiki/internal/shared"
)

// sharedtestLocker: a pagesLocker over a mutex of its own, which says
// whether it is held.
type sharedtestLocker struct {
	mu    sync.Mutex
	exits atomic.Int32
}

func (l *sharedtestLocker) WithPagesLocked(do func(ph shared.PagesHeld)) {
	l.mu.Lock()
	defer l.exits.Add(1)
	defer l.mu.Unlock()
	do(shared.PagesHeld{})
}

// HoldPages holds the lock through the test, its cleanups registered
// after it included, and the lock is free once its cleanup has run.
func TestHoldPagesHoldsUntilTheCleanup(t *testing.T) {
	l := &sharedtestLocker{}
	t.Run("held", func(t *testing.T) {
		HoldPages(t, l)
		if l.mu.TryLock() {
			t.Fatal("the lock was free after HoldPages")
		}
		t.Cleanup(func() {
			if l.mu.TryLock() {
				t.Error("the lock was free before HoldPages' cleanup")
			}
		})
	})
	if !l.mu.TryLock() {
		t.Fatal("the lock still held after the test's cleanup")
	}
	l.mu.Unlock()
}

// fatalTB: a testing.TB whose Fatalf records the message and ends the
// goroutine, as testing's does, and which keeps the cleanups to run.
type fatalTB struct {
	testing.TB
	fatal    string
	cleanups []func()
}

func (f *fatalTB) Helper()               {}
func (f *fatalTB) Cleanup(fn func())     { f.cleanups = append(f.cleanups, fn) }
func (f *fatalTB) Errorf(string, ...any) {}
func (f *fatalTB) Fatalf(format string, args ...any) {
	f.fatal = fmt.Sprintf(format, args...)
	runtime.Goexit()
}

// HoldPages on a lock already held fails the test after holdWait rather
// than hang it, and once the first hold is let go the second's cleanup
// leaves no goroutine holding the lock.
func TestHoldPagesFailsOnALockAlreadyHeld(t *testing.T) {
	defer func(w time.Duration) { holdWait = w }(holdWait)
	holdWait = 50 * time.Millisecond
	l := &sharedtestLocker{}
	first := &fatalTB{TB: t}
	HoldPages(first, l)
	second := &fatalTB{TB: t}
	done := make(chan struct{})
	go func() {
		defer close(done)
		HoldPages(second, l)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("HoldPages on a held lock still waiting after 5s")
	}
	if second.fatal == "" {
		t.Fatal("HoldPages on a held lock returned without failing the test")
	}
	for _, c := range [][]func(){second.cleanups, first.cleanups} {
		for i := len(c) - 1; i >= 0; i-- {
			c[i]()
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for l.exits.Load() < 2 || !l.mu.TryLock() {
		if time.Now().After(deadline) {
			t.Fatal("the lock still held after both cleanups")
		}
		time.Sleep(time.Millisecond)
	}
	l.mu.Unlock()
}

// sharedtestLayer: a layer whose takers of a PagesHeld refuse it, or not;
// file is one of its wiki's.
type sharedtestLayer struct{ file string }

func (sharedtestLayer) CheckFirst(ph shared.PagesHeld, s string) (int, error) {
	return 0, sharedtestNotHeld("CheckFirst")
}
func (sharedtestLayer) Panics(ph shared.PagesHeld) { panic(sharedtestNotHeld("Panics")) }
func (sharedtestLayer) Variadic(ph shared.PagesHeld, xs ...string) error {
	return sharedtestNotHeld("Variadic")
}
func (sharedtestLayer) Late(ph shared.PagesHeld) error     { return nil }
func (sharedtestLayer) Misnamed(ph shared.PagesHeld) error { return sharedtestNotHeld("other") }
func (sharedtestLayer) EarlyOther(ph shared.PagesHeld) error {
	return errors.New("EarlyOther: no page")
}
func (sharedtestLayer) NotAnError(ph shared.PagesHeld) {
	panic(sharedtestNotHeld("NotAnError").Error())
}
func (l sharedtestLayer) WroteFirst(ph shared.PagesHeld) error {
	return errors.Join(os.WriteFile(l.file, []byte("theirs"), 0o600), sharedtestNotHeld("WroteFirst"))
}
func (sharedtestLayer) NoLock(s string) error                            { return nil }
func (sharedtestLayer) CheckHeld(ph shared.PagesHeld, what string) error { return nil }

// sharedtestNotHeld: the error CheckHeld gives what under another wiki's
// page lock, as shared words it.
func sharedtestNotHeld(what string) error {
	return fmt.Errorf("%s: called without this wiki's page lock (a PagesHeld not made by its WithPagesLocked)", what)
}

// sharedtestErrors: a testing.TB that keeps what Errorf says.
type sharedtestErrors struct {
	testing.TB
	said []string
}

func (e *sharedtestErrors) Helper() {}
func (e *sharedtestErrors) Errorf(format string, args ...any) {
	e.said = append(e.said, fmt.Sprintf(format, args...))
}

// EveryTakerRefuses calls each taker of a PagesHeld but CheckHeld, and
// fails those whose error or panic isn't CheckHeld's refusal under their
// own name: one that returns nil, one refused by another's check, one that
// fails for another reason before checking, one panicking with no error,
// one that refuses after it wrote a file;
// it passes a refusal returned, panicked and of a variadic one.
func TestEveryTakerRefusesFailsATakerThatGoesOn(t *testing.T) {
	e := &sharedtestErrors{TB: t}
	folder := t.TempDir()
	layer := sharedtestLayer{filepath.Join(folder, "page.md")}
	if err := os.WriteFile(layer.file, []byte("ours"), 0o600); err != nil {
		t.Fatal(err)
	}
	if n := EveryTakerRefuses(e, layer, folder, shared.PagesHeld{}); n != 8 {
		t.Errorf("called %d takers, want 8", n)
	}
	var failed []string
	for _, s := range e.said {
		failed = append(failed, strings.Fields(s)[0])
	}
	if want := []string{"EarlyOther", "Late", "Misnamed", "NotAnError", "WroteFirst"}; !slices.Equal(failed, want) {
		t.Errorf("failed %v, want %v:\n%s", failed, want, strings.Join(e.said, "\n"))
	}
}
