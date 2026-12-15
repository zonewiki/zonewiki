// The page writes' lock as a value: PagesHeld, which WithPagesLocked hands
// to the function it runs under the lock. What writes pages asks for the
// value, so its caller must hold the lock.

package shared

// PagesHeld says that the page writes' lock of one Shared (pagesMu) is
// taken. Only WithPagesLocked makes one, so a function given one runs
// under that lock. The zero value holds nothing. The value is only good
// inside the callback it was handed to: kept past it, or carried into a
// goroutine, it says nothing.
type PagesHeld struct{ of *Shared }

// WithPagesLocked takes the page writes' lock (pagesMu: one write to pages
// at a time), runs do with the value that says so, and lets the lock go
// when do returns or panics. It is the only way to take the lock.
func (sh *Shared) WithPagesLocked(do func(ph PagesHeld)) {
	sh.pagesMu.Lock()
	defer sh.pagesMu.Unlock()
	do(PagesHeld{of: sh})
}

// holds: ph was made by WithPagesLocked of this Shared, not another's, and
// isn't the zero value.
func (sh *Shared) holds(ph PagesHeld) bool { return ph.of != nil && ph.of == sh }
