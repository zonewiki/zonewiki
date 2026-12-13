// Words for a count (Counted, Plural) and a move told in a sentence
// (MovedSaid), which history's sentences and the doors use; a version's
// time and subject in git's own words, as git log's %ar and %s gave them
// to the lists before they read storage.History (B6.4b1): Go ports of
// git's show_date_relative (date.c) and format_subject (pretty.c), held
// against git in gitwords_test.go (RelativeAge, Subject).

package history

import (
	"fmt"
	"strconv"
	"strings"
	"time"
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

// RelativeAge: how long before now at was, as git's %ar says it ("3 hours
// ago", "2 years, 1 month ago", "in the future"), in whole seconds.
func RelativeAge(at, now time.Time) string {
	t, n := at.Unix(), now.Unix()
	if n < t {
		return "in the future"
	}
	diff := n - t
	if diff < 90 {
		return ago(diff, "second")
	}
	if diff = (diff + 30) / 60; diff < 90 {
		return ago(diff, "minute")
	}
	if diff = (diff + 30) / 60; diff < 36 {
		return ago(diff, "hour")
	}
	switch diff = (diff + 12) / 24; {
	case diff < 14:
		return ago(diff, "day")
	case diff < 70:
		return ago((diff+3)/7, "week")
	case diff < 365:
		return ago((diff+15)/30, "month")
	case diff < 1825:
		total := (diff*12*2 + 365) / (365 * 2)
		years, months := total/12, total%12
		if months == 0 {
			return ago(years, "year")
		}
		return fmt.Sprintf("%s, %s", counted(years, "year"), ago(months, "month"))
	}
	return ago((diff+183)/365, "year")
}

// ago: "n units ago", the unit's one for 1.
func ago(n int64, unit string) string { return counted(n, unit) + " ago" }

// counted: "n units", the unit's one for 1.
func counted(n int64, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return fmt.Sprintf("%d %ss", n, unit)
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
