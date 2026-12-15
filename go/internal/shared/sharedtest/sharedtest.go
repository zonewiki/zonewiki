// Package sharedtest holds the page writes' lock for a test. A test file
// can't be imported, so this is a package; it imports of Zonewiki only shared.
// Only tests may import it, and the guards name which packages' tests.
package sharedtest

import (
	"testing"
	"time"
	"zonewiki/internal/shared"
)

// holdWait: how long HoldPages waits for the lock, and its cleanup for
// the lock to be let go, before it fails the test rather than hang it.
var holdWait = 10 * time.Second

// pagesLocker: what takes the page writes' lock: a Shared, or a layer
// that embeds one (a test's content, tasks or spaces), so that a test
// hands its layer without naming the layer's field.
type pagesLocker interface {
	WithPagesLocked(do func(ph shared.PagesHeld))
}

// HoldPages takes the page writes' lock of sh and holds it until the
// test's cleanup, for a test that calls a layer's write itself, as a door
// would under the lock. A goroutine waits inside WithPagesLocked until the
// cleanup; the cleanup returns once it has left, so the lock is free
// after. Don't use it twice on one Shared, nor in a test that also drives
// a door or the wiki's start: they take the lock themselves, and it isn't
// reentrant. When the lock is held before it, HoldPages fails the test
// after holdWait; a door called after it hangs the test. A cleanup
// registered after HoldPages runs with the lock still held.
func HoldPages(t testing.TB, sh pagesLocker) shared.PagesHeld {
	t.Helper()
	held := make(chan shared.PagesHeld, 1)
	leave, left := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(left)
		sh.WithPagesLocked(func(ph shared.PagesHeld) {
			held <- ph
			<-leave
		})
	}()
	t.Cleanup(func() {
		close(leave)
		select {
		case <-left:
		case <-time.After(holdWait):
			t.Errorf("the page writes' lock still held %v after the test", holdWait)
		}
	})
	select {
	case ph := <-held:
		return ph
	case <-time.After(holdWait):
		t.Fatalf("the page writes' lock not free after %v: held already, by HoldPages or a door", holdWait)
		return shared.PagesHeld{}
	}
}
