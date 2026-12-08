// Package oplog is Zonewiki's log: a line on stderr for what whoever runs
// Zonewiki should know (a start's warnings, a write or a mail that failed),
// "Zonewiki: " in front (Logf), and text as a terminal may be shown it
// (Printable).
package oplog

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

// TurnsText: r changes the text around it rather than standing in it: a
// control character (an escape that clears the screen or sets the
// window's title, C1's single-byte CSI) or a character that turns the
// direction of text (U+202E and the rest of Unicode's Bidi_Control; not
// the rest of its format characters, a zero-width joiner being part of an
// emoji).
func TurnsText(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) }

// Printable: s as a terminal may be shown it: each TurnsText character
// but a line break and a tab, and each byte that is no UTF-8 written as Go
// escapes it (\x1b, \u202e), the rest as it is. For what the host's
// commands say of names read from files (a folder's, an archive's entries,
// a space's title) and for Zonewiki's log (Logf).
func Printable(s string) string {
	shown := func(r rune) bool { return r == '\n' || r == '\t' || !TurnsText(r) }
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
