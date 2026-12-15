package sharedtest

import (
	"fmt"
	"runtime"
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
