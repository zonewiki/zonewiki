package atomicfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"testing"
)

// An error of a file or a link says its cause without the path, wrapped or
// not, and errors.Is finds the cause still; any other stays as it is.
func TestWithoutPathKeepsTheCauseAlone(t *testing.T) {
	t.Parallel()
	for _, cause := range []error{fs.ErrNotExist, fs.ErrPermission} {
		for _, err := range []error{
			cause,
			&fs.PathError{Op: "open", Path: "/srv/wiki/x", Err: cause},
			fmt.Errorf("x: %w", &fs.PathError{Op: "open", Path: "/srv/wiki/x", Err: cause}),
			&os.LinkError{Op: "rename", Old: "/srv/wiki/x", New: "/srv/wiki/y", Err: cause},
		} {
			if got := WithoutPath(err); !errors.Is(got, cause) || strings.Contains(got.Error(), "/srv") {
				t.Errorf("%v: %v", err, got)
			}
		}
	}
}
