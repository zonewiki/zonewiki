// Words for a count (Counted, Plural) and a move told in a sentence
// (MovedSaid), which history's sentences and the doors use.

package history

import (
	"strconv"
)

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

// MovedSaid: how many pages and how many files moved, a zero part left
// out, one singular: "20 pages and 12 files", "1 page", "12 files"; what
// a commit says of pages moved where its reader sees (commitwords.PagesMoved).
func MovedSaid(pages, files int) string {
	switch {
	case files == 0:
		return Counted(pages, "page", "pages")
	case pages == 0:
		return Counted(files, "file", "files")
	}
	return Counted(pages, "page", "pages") + " and " + Counted(files, "file", "files")
}
