// The page writes' lock as a value: PagesHeld, which WithPagesLocked hands
// to the function it runs under the lock. What writes pages asks for the
// value, so its caller must hold the lock.

package shared

import (
	"fmt"
	"zonewiki/internal/oplog"
	"zonewiki/internal/storage"
)

// PagesHeld says that the page writes' lock of one Shared (pagesMu) is
// taken. Only WithPagesLocked makes one, so a function given one runs
// under that lock. The zero value holds nothing. The value is only good
// inside the callback it was handed to: kept past it, or carried into a
// goroutine, it says nothing. It keeps what the landings made with it put in
// a version (InVersion), so that no answer asks git for it again.
// Open to the doors as the type of a parameter, which hands the lock they
// took on to what writes pages.
//
//zone:door
type PagesHeld struct {
	of        *Shared
	inVersion map[string]bool
}

// WithPagesLocked takes the page writes' lock (pagesMu: one write to pages
// at a time), runs do with the value that says so, and lets the lock go
// when do returns or panics. It is the only way to take the lock.
func (sh *Shared) WithPagesLocked(do func(ph PagesHeld)) {
	sh.pagesMu.Lock()
	defer sh.pagesMu.Unlock()
	do(PagesHeld{of: sh, inVersion: map[string]bool{}})
}

// InVersion: the last landing under ph that wrote the file rel (from the
// wiki's folder), or took it away, did so in a version: git has what is
// written there, or had what was taken away. As the commit found it, whatever
// .gitignore says since. False where it is in none (git ignores the file),
// where nothing was to commit, and for a file no landing of ph wrote.
func (ph PagesHeld) InVersion(rel string) bool { return ph.inVersion[rel] }

// landed notes for InVersion what became of writes, landed as d.
func (ph PagesHeld) landed(writes []storage.Write, d storage.Landed) {
	for _, w := range writes {
		delete(ph.inVersion, w.Rel)
		delete(ph.inVersion, w.From)
	}
	for _, rel := range d.Changed {
		ph.inVersion[rel] = true
	}
}

// holds: ph was made by WithPagesLocked of this Shared, not another's, and
// isn't the zero value.
func (sh *Shared) holds(ph PagesHeld) bool { return ph.of != nil && ph.of == sh }

// CheckHeld: nil where ph was made by this Shared's WithPagesLocked; else
// (another Shared's value, or the zero value) an error, logged, saying
// that what was called without the lock. That is a programming error, not
// a user's: what writes pages at the bottom of a path asks first, before
// it reads or writes anything, and refuses (one with no error to return
// panics, which the callback's deferred unlock survives).
func (sh *Shared) CheckHeld(ph PagesHeld, what string) error {
	if sh.holds(ph) {
		return nil
	}
	err := fmt.Errorf("%s: called without this wiki's page lock (a PagesHeld not made by its WithPagesLocked)", what)
	oplog.Logf("%v", err)
	return err
}
