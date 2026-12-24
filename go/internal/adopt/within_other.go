// Whether an opened folder lies in another, on a system not asked.

//go:build !unix

package adopt

import (
	"errors"
	"os"
)

// within: not told on this system, so Check refuses, as its mount row does.
func within(dir, of *os.Root) (bool, error) { return false, errors.ErrUnsupported }
