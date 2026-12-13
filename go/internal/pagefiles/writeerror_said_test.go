package pagefiles

import (
	"errors"
	"fmt"
	"testing"
)

// A WriteError says what the write left without what failed, whose text
// (git's, a file's) may name a path on the server; Error says both.
func TestAWriteErrorSaysWhatItLeftAlone(t *testing.T) {
	var we *WriteError
	err := WriteFailed("nothing was changed", errors.New("open /srv/wiki/p.md: denied"))
	if !errors.As(err, &we) || we.Said() != "nothing was changed" || err.Error() != "nothing was changed: open /srv/wiki/p.md: denied" {
		t.Errorf("said %q, error %q", we.Said(), err)
	}
}

// A change made whose commit failed is written anyway (NotCommitted),
// wrapped or not, what failed under it; one that failed is not, and no
// error is no WriteError.
func TestAWriteErrorSaysWhetherItsChangeIsMade(t *testing.T) {
	cause := errors.New("git: index.lock exists")
	made := NotCommitted(cause)
	if !WrittenAnyway(made) || !WrittenAnyway(fmt.Errorf("move: %w", made)) || !errors.Is(made, cause) {
		t.Errorf("not committed: %v", made)
	}
	if failed := WriteFailed("nothing was moved", cause); WrittenAnyway(failed) || !errors.Is(failed, cause) {
		t.Errorf("failed: %v", failed)
	}
	if NotCommitted(nil) != nil || WrittenAnyway(nil) || WrittenAnyway(cause) {
		t.Error("no WriteError is written anyway")
	}
}
