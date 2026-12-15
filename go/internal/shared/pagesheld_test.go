// The page writes' lock as a value (PagesHeld, pagesheld.go):
// WithPagesLocked holds the lock while its callback runs, lets it go
// after, also after a panic, and hands out the value of its own Shared,
// which the zero value and another Shared's value are not.

package shared

import "testing"

// WithPagesLocked holds the lock inside the callback, and its value is its
// own Shared's: not the zero value's, not another Shared's.
func TestWithPagesLockedHoldsItsOwnSharedsLock(t *testing.T) {
	sh, other := testShared(t, nil), testShared(t, nil)
	ran := false
	sh.WithPagesLocked(func(ph PagesHeld) {
		ran = true
		if sh.pagesMu.TryLock() {
			t.Fatal("the lock was free inside WithPagesLocked")
		}
		if !sh.holds(ph) {
			t.Error("WithPagesLocked's value doesn't hold its own Shared's lock")
		}
		if other.holds(ph) {
			t.Error("one Shared's value holds another's lock")
		}
		if sh.holds(PagesHeld{}) {
			t.Error("the zero value holds the lock")
		}
		if !other.pagesMu.TryLock() {
			t.Fatal("another Shared's lock taken by this one's WithPagesLocked")
		}
		other.pagesMu.Unlock()
	})
	if !ran {
		t.Fatal("the callback didn't run")
	}
	if !sh.pagesMu.TryLock() {
		t.Fatal("the lock still held after the callback")
	}
	sh.pagesMu.Unlock()
}

// A panic in the callback passes through WithPagesLocked, and the lock is
// free after it.
func TestWithPagesLockedLetsGoOnAPanic(t *testing.T) {
	sh := testShared(t, nil)
	func() {
		defer func() {
			if r := recover(); r != "planted" {
				t.Errorf("the panic didn't pass through: %v", r)
			}
		}()
		sh.WithPagesLocked(func(PagesHeld) {
			if sh.pagesMu.TryLock() {
				t.Error("the lock was free inside WithPagesLocked")
			}
			panic("planted")
		})
	}()
	if !sh.pagesMu.TryLock() {
		t.Fatal("the lock still held after a panic in the callback")
	}
	sh.pagesMu.Unlock()
}
