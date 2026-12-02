// Small helpers for text, which code of every kind uses: a text cut to
// its first characters, a word for a count, a count with its word, a text
// without its trailing newlines, a number as text.
package main

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// cutRunes: s to its first n characters, with tail when it was longer.
func cutRunes(s string, n int, tail string) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + tail
}

func plural(n int, word string) string {
	if n > 1 {
		return word + "s"
	}
	return word
}

func counted(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

func trimNewlines(s string) string { return strings.TrimRight(s, "\n") }

func itoa(n int) string { return strconv.Itoa(n) }
