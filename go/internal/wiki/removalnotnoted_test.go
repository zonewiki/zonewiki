package wiki

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/people"
)

// The answer to a removal that couldn't be noted says why, never the
// server's path the error names.
func TestRemovalNotNotedNamesNoPath(t *testing.T) {
	t.Parallel()
	why := errors.New("no space left")
	for _, err := range []error{
		why,
		&fs.PathError{Op: "open", Path: "/srv/secret/removed-users", Err: why},
		&os.LinkError{Op: "rename", Old: "/srv/secret/a", New: "/srv/secret/b", Err: why},
	} {
		got := msgRemovalNotNoted.With("carol", people.StateDirName, atomicfile.WithoutPath(err)).String()
		if !strings.Contains(got, "carol") || !strings.Contains(got, ".zone/removed-users") || !strings.Contains(got, why.Error()) {
			t.Errorf("%T: %q doesn't say who, where and why", err, got)
		}
		if strings.Contains(got, "/srv") {
			t.Errorf("%T: %q names the server's path", err, got)
		}
	}
}
