// Small helpers for text, which code of every kind uses: a text cut to
// its first characters, a word for a count, a count with its word, a text
// without its trailing newlines, a number as text.

package store

import (
	"strconv"
	"strings"
)

// TrimNewlines: s without the newlines at its end.
func TrimNewlines(s string) string { return strings.TrimRight(s, "\n") }

// Itoa: n in decimal, for text put together of strings.
func Itoa(n int) string { return strconv.Itoa(n) }
