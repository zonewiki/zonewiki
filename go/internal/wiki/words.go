// Small helpers for text, which code of every kind uses: a text cut to
// its first characters, a word for a count, a count with its word, a text
// without its trailing newlines, a number as text.

package wiki

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// CutRunes: s to its first n characters, with tail when it was longer.
func CutRunes(s string, n int, tail string) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + tail
}

func Plural(n int, word string) string {
	if n > 1 {
		return word + "s"
	}
	return word
}

func Counted(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

func TrimNewlines(s string) string { return strings.TrimRight(s, "\n") }

func Itoa(n int) string { return strconv.Itoa(n) }
