// Whether a file is a terminal, on a system without a check of its own
// here: never, so no one is asked --init's question (initAsk), and the
// files at a folder's top are moved into main/ by hand.

//go:build !linux && !darwin && !dragonfly && !freebsd && !netbsd && !openbsd

package wiki

import "os"

// isTerminal: false: no file is known to be a terminal here.
func isTerminal(*os.File) bool { return false }
