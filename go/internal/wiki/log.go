// Zonewiki's log: a line on stderr for what whoever runs Zonewiki should
// know (a start's warnings, a write or a mail that failed), "Zonewiki: " in
// front.

package wiki

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Logf: a line of Zonewiki's log, on standard error, "Zonewiki: " in front.
// The log is the operator's: it may name what a person in the browser isn't
// shown (another user's page, the error behind a refusal). The line is
// Printable: a name it quotes from a file can't act on the terminal.
func Logf(format string, args ...any) {
	fmt.Fprint(os.Stderr, "Zonewiki: "+Printable(fmt.Sprintf(format, args...))+"\n")
}

// Printable: s as a terminal may be shown it: each control character but
// a line break and a tab (an escape that clears the screen or sets the
// window's title, C1's single-byte CSI), each character that turns the
// direction of text, and each byte that is no UTF-8 written as Go escapes
// it (\x1b, \u202e), the rest as it is. For what the host's commands say
// of names read from files (a folder's, an archive's entries) and for
// Zonewiki's log (Logf).
func Printable(s string) string {
	shown := func(r rune) bool {
		return r == '\n' || r == '\t' || !unicode.IsControl(r) && !unicode.Is(unicode.Bidi_Control, r)
	}
	if utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool { return !shown(r) }) {
		return s
	}
	var b strings.Builder
	for len(s) > 0 {
		r, n := utf8.DecodeRuneInString(s)
		switch {
		case r == utf8.RuneError && n == 1:
			fmt.Fprintf(&b, `\x%02x`, s[0])
		case shown(r):
			b.WriteString(s[:n])
		default:
			q := strconv.QuoteRune(r)
			b.WriteString(q[1 : len(q)-1])
		}
		s = s[n:]
	}
	return b.String()
}
