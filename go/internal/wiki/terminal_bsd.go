// Whether a file is a terminal, on macOS and the BSDs: the terminal's
// settings can be read from it (TIOCGETA), which no pipe, file or other
// device answers.

//go:build darwin || dragonfly || freebsd || netbsd || openbsd

package wiki

import (
	"os"

	"golang.org/x/sys/unix"
)

// isTerminal: f is a terminal (initAsk's question asked there).
func isTerminal(f *os.File) bool {
	_, err := unix.IoctlGetTermios(int(f.Fd()), unix.TIOCGETA)
	return err == nil
}
