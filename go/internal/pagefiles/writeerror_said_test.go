package pagefiles

import (
	"errors"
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
