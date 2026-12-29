package storage

// LeftWhy: why a change across stores stopped before its last part.
type LeftWhy string

// The reasons of a LeftWhy; "" where the change didn't stop.
const (
	// LeftUncommitted: a file it put in a new place is in no version: a
	// part's commit failed, or the part was put back or taken back in part.
	LeftUncommitted LeftWhy = "uncommitted"
	// LeftNewChanged: a file put by a part before isn't as that put it, or
	// can't be read.
	LeftNewChanged LeftWhy = "new changed"
	// LeftOldChanged: a file the first part left was to take away or
	// write over isn't as it was read (ErrChanged), or was put back
	// before its commit (ErrPutBack).
	LeftOldChanged LeftWhy = "old changed"
	// LeftFailed: a write failed: a MayFail one of the part before, or the
	// first part left, which didn't land or was taken back in part.
	LeftFailed LeftWhy = "failed"
)

// StoppedError: a change across stores that stopped for good with some of its
// files in place: Why, for what its user is told, and Err, what stopped it.
type StoppedError struct {
	Why LeftWhy
	Err error
}

// Error: what stopped it.
func (e *StoppedError) Error() string { return e.Err.Error() }

// Unwrap: Err.
func (e *StoppedError) Unwrap() error { return e.Err }
