// The page writes' lock as a value (PagesHeld, pagesheld.go): LockPages
// takes the lock and hands out the value of its own Shared, which the
// zero value and another Shared's value are not.

package shared

import "testing"

// LockPages holds the lock until its unlock, and its value is its own
// Shared's: not the zero value's, not another Shared's.
func TestLockPagesHoldsItsOwnSharedsLock(t *testing.T) {
	sh, other := testShared(t, nil), testShared(t, nil)
	ph, unlock := sh.LockPages()
	if sh.pagesMu.TryLock() {
		t.Fatal("the lock was free under LockPages")
	}
	if !sh.holds(ph) {
		t.Error("LockPages' value doesn't hold its own Shared's lock")
	}
	if other.holds(ph) {
		t.Error("one Shared's value holds another's lock")
	}
	if sh.holds(PagesHeld{}) {
		t.Error("the zero value holds the lock")
	}
	if !other.pagesMu.TryLock() {
		t.Fatal("another Shared's lock taken by this one's LockPages")
	}
	other.pagesMu.Unlock()
	unlock()
	if !sh.pagesMu.TryLock() {
		t.Fatal("the lock still held after the unlock")
	}
	sh.pagesMu.Unlock()
}
