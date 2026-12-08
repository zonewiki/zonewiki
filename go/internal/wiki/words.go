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

// Plural: word with an s for more than one (n > 1). For none it is the word
// as for one: where a count may be 0, Counted says it.
func Plural(n int, word string) string {
	if n > 1 {
		return word + "s"
	}
	return word
}

// Counted: n with its word, one for exactly 1, many for any other count, 0
// too: "1 page", "0 pages".
func Counted(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// movedSaid: how many pages and how many files moved, a zero part left
// out, one singular: "20 pages and 12 files", "1 page", "12 files"; what
// a commit says of pages moved where its reader sees (commitwords.PagesMoved).
func movedSaid(pages, files int) string {
	switch {
	case files == 0:
		return Counted(pages, "page", "pages")
	case pages == 0:
		return Counted(files, "file", "files")
	}
	return Counted(pages, "page", "pages") + " and " + Counted(files, "file", "files")
}

// TrimNewlines: s without the newlines at its end.
func TrimNewlines(s string) string { return strings.TrimRight(s, "\n") }

// Itoa: n in decimal, for text put together of strings.
func Itoa(n int) string { return strconv.Itoa(n) }
