package pagefiles

import (
	"errors"
	"fmt"
	"testing"
	"zonewiki/internal/storage"
)

// A WriteError says what the write left without what failed, whose text
// (git's, a file's) may name a path on the server; Error says both.
func TestAWriteErrorSaysWhatItLeftAlone(t *testing.T) {
	var we *WriteError
	err := NothingWritten("p couldn't be read", errors.New("open /srv/wiki/p.md: denied"))
	if !errors.As(err, &we) || we.Said() != "nothing was changed: p couldn't be read" || err.Error() != "nothing was changed: p couldn't be read: open /srv/wiki/p.md: denied" {
		t.Errorf("said %q, error %q", we.Said(), err)
	}
}

// A change made whose commit failed is written anyway (NotCommitted),
// and so is one made with another place not saved (MadeInPart), wrapped
// or not, what failed under it; one that failed is not, and no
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
	inPart := MadeInPart("made, another place not saved", cause)
	if !WrittenAnyway(inPart) || !errors.Is(inPart, cause) || inPart.(*WriteError).Said() != "made, another place not saved" || MadeInPart("x", nil) != nil {
		t.Errorf("made in part: %v", inPart)
	}
	stopped := NothingWritten("p couldn't be read", cause)
	if !NothingChanged(stopped) || !NothingChanged(fmt.Errorf("move: %w", stopped)) || WrittenAnyway(stopped) {
		t.Errorf("stopped before its first change: %v", stopped)
	}
	for _, err := range []error{nil, cause, made, inPart, WriteFailed("nothing was changed", cause), MadeInPart("made, the links not", stopped), WriteFailed("half was moved", stopped)} {
		if NothingChanged(err) {
			t.Errorf("%v: said to have changed nothing", err)
		}
	}
	if NotCommitted(nil) != nil || WrittenAnyway(nil) || WrittenAnyway(cause) {
		t.Error("no WriteError is written anyway")
	}
}

// What had to be committed first and couldn't is said so, nothing changed;
// a change whose own commit failed, one of a joined error too, is written.
func TestNotCommittedSaysWhatIsTrue(t *testing.T) {
	failed := fmt.Errorf("%w: a hook", storage.ErrNotCommitted)
	for _, err := range []error{failed, errors.Join(errors.New("beside it"), failed)} {
		var we *WriteError
		if got := NotCommitted(err); !errors.As(got, &we) || we.Said() != "the change is written but not committed" || !WrittenAnyway(got) {
			t.Errorf("%v: said %q", err, got)
		}
		if got := NotCommittedFirst("it", err); !errors.As(got, &we) || we.Said() != "nothing was changed: it couldn't be committed first" || !NothingChanged(got) {
			t.Errorf("%v: first said %q", err, got)
		}
	}
}
