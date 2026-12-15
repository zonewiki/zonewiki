// The page writes' lock as a value: PagesHeld, which LockPages hands
// whoever takes the lock, so that what writes pages can ask for it rather
// than only say in a comment that its caller holds the lock.

package shared

// PagesHeld: the page writes' lock of one Shared (pagesMu) taken, as
// LockPages hands it out; made only by LockPages, so a function given one
// runs under that lock. The zero value holds nothing. Its unlock isn't a
// method of it: a function handed the value can't let the lock go under
// its caller. It says the lock was taken, not that it still is: one kept
// after the unlock, or carried into a goroutine, isn't seen by anything.
type PagesHeld struct{ of *Shared }

// LockPages: the page writes' lock taken (pagesMu: one write to pages at
// a time), with the value that says so and the function that lets it go,
// called once by whoever took it (defer unlock()).
func (sh *Shared) LockPages() (ph PagesHeld, unlock func()) {
	sh.pagesMu.Lock()
	return PagesHeld{of: sh}, sh.pagesMu.Unlock
}

// holds: ph was taken by LockPages of this Shared, not another's, and
// isn't the zero value.
func (sh *Shared) holds(ph PagesHeld) bool { return ph.of != nil && ph.of == sh }
