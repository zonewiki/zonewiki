// Words for a count (Counted, Plural) and a move told in a sentence
// (MovedSaid), which history's sentences and the doors use; a version's
// subject in git's own words, as git log's %s gave it to the lists before
// they read storage.History (B6.4b1): a Go port of git's format_subject
// (pretty.c), held against git in gitwords_test.go (Subject).

package history

import (
	"strconv"
	"strings"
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

// Subject: a commit message's subject as git's %s gives it: its first
// paragraph (after any blank lines), each line without the white space
// at its end (gitSpace), joined by one space.
func Subject(message string) string {
	var lines []string
	started := false
	for message != "" {
		line, rest, _ := strings.Cut(message, "\n")
		message = rest
		for line != "" && gitSpace(line[len(line)-1]) {
			line = line[:len(line)-1]
		}
		if line == "" {
			if started {
				break
			}
			continue
		}
		started = true
		lines = append(lines, line)
	}
	return strings.Join(lines, " ")
}
