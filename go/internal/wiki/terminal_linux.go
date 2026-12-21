// Whether a file is a terminal, on Linux: the terminal's settings can be
// read from it (TCGETS), which no pipe, file or other device answers.

package wiki

import (
	"os"

	"golang.org/x/sys/unix"
)

// isTerminal: f is a terminal (initAsk's question asked there).
func isTerminal(f *os.File) bool {
	_, err := unix.IoctlGetTermios(int(f.Fd()), unix.TCGETS)
	return err == nil
}
