// Which boot of the machine this is, where it isn't asked.

//go:build !(linux || darwin)

package store

import "errors"

// bootID: elsewhere unknown, an error: every start checks every store.
func bootID() (string, error) { return "", errors.ErrUnsupported }
