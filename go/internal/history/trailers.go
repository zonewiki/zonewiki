// A commit message's trailers read in Go, as git reads them
// (TrailersOf), and the marks they make (CommitMarkOfMessage,
// TaskMarkOfMessage): the same marks MarkFormat and TasksFormat give
// through git's log, for a store that has a commit's message and no git.

package history

import "strings"

// Trailer: one trailer of a commit message: its key and its value as git
// reads them (trimmed; a value folded over continuation lines keeps their
// line breaks, as git log's %(trailers) without unfold does).
type Trailer struct {
	Key, Value string
}

// trailerSeparators: the characters that end a trailer's key: git's
// default, which Zonewiki's git config leaves as it is (gitrepo sets no
// trailer.separators).
const trailerSeparators = ":"

// commentLine: what starts a line git leaves out of the trailer block
// (core.commentChar's default, which Zonewiki doesn't change), and the cut
// line after which git reads nothing (wt_status_locate_end).
const (
	commentLine = "#"
	cutLine     = commentLine + " ------------------------ >8 ------------------------\n"
)

// gitGeneratedPrefixes: the lines git writes itself, one of which makes a
// last paragraph a trailer block when a quarter of its lines are trailers
// (trailer.c's git_generated_prefixes).
var gitGeneratedPrefixes = []string{"Signed-off-by: ", "(cherry picked from commit "}

// TrailersOf: the trailers of a commit message, in order, as git log's
// %(trailers) reads them (trailer.c of git 2.43, no divider: a "---" line
// doesn't end the message): those of its last paragraph after the first,
// when that paragraph is all trailers and continuation lines, or holds a
// line git generates and is a quarter trailers; lines starting with "#" and
// what follows a cut line are left out, and blank lines before the first
// line are skipped (git log reads a message from its subject on). Nil for a
// message without.
func TrailersOf(message string) []Trailer {
	for message != "" && blankLine(message, 0) {
		message = message[nextLine(message, 0):]
	}
	end := len(message) - ignoredMessageBytes(message)
	start := trailerBlockStart(message, end)
	var trailers []Trailer
	for _, line := range trailerBlockLines(message[start:end]) { // a comment ("#") has no key: left out too
		if sep := trailerSeparator(line); sep >= 1 {
			trailers = append(trailers, Trailer{Key: gitTrim(line[:sep]), Value: gitTrim(line[sep+1:])})
		}
	}
	return trailers
}

// CommitMarkOfMessage: the mark of a commit with this message: what
// CommitMarkOf makes of what MarkFormat gives for it.
func CommitMarkOfMessage(message string) CommitMark {
	trailers := TrailersOf(message)
	return CommitMarkOf(trailerValues(trailers, ViaTrailerKey, " "), trailerValues(trailers, sourceTrailerKey, " "),
		trailerValues(trailers, CoWriterTrailerKey, coWriterSeparator), trailerLines(trailers, MoveTrailerKey),
		trailerLines(trailers, StepTrailerKey))
}

// TaskMarkOfMessage: the task mark of a commit with this message: what
// TaskMarkOf makes of what TasksFormat gives for it.
func TaskMarkOfMessage(message string) TaskMark {
	trailers := TrailersOf(message)
	return TaskMarkOf(trailerValues(trailers, taskTrailerKey, ","), trailerValues(trailers, moreTasksTrailerKey, ","))
}

// trailerValues: the values of the trailers whose key is key (in any case,
// as %(trailers:key=…) matches), joined with sep, as
// %(trailers:key=…,valueonly,separator=…) gives them: no sep while
// nothing is written yet (an empty value first adds none).
func trailerValues(trailers []Trailer, key, sep string) string {
	var b strings.Builder
	for _, t := range trailers {
		if strings.EqualFold(t.Key, key) {
			if b.Len() > 0 {
				b.WriteString(sep)
			}
			b.WriteString(t.Value)
		}
	}
	return b.String()
}

// gitSpace: a byte git's isspace takes for a space (no \v nor \f).
func gitSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

// gitTrim: s without the spaces (gitSpace) at either end.
func gitTrim(s string) string {
	for s != "" && gitSpace(s[0]) {
		s = s[1:]
	}
	for s != "" && gitSpace(s[len(s)-1]) {
		s = s[:len(s)-1]
	}
	return s
}

// nextLine: where the line after the one at i starts in buf (len(buf)
// after the last).
func nextLine(buf string, i int) int {
	if j := strings.IndexByte(buf[i:], '\n'); j >= 0 {
		return i + j + 1
	}
	return len(buf)
}

// lastLine: where the last line of buf[:n] starts (a newline ending it
// belongs to it); -1 for none.
func lastLine(buf string, n int) int {
	if n <= 1 {
		return n - 1
	}
	return strings.LastIndexByte(buf[:n-1], '\n') + 1
}

// blankLine: the line at i holds nothing but spaces.
func blankLine(buf string, i int) bool {
	for ; i < len(buf) && buf[i] != '\n'; i++ {
		if !gitSpace(buf[i]) {
			return false
		}
	}
	return true
}

// trailerSeparator: where the separator ending a trailer's key is in line,
// -1 where none ends one (git's find_separator: a key of letters, digits
// and dashes, then perhaps spaces).
func trailerSeparator(line string) int {
	spaces := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case strings.IndexByte(trailerSeparators, c) >= 0:
			return i
		case !spaces && (isAlnum(c) || c == '-'):
		case i > 0 && (c == ' ' || c == '\t'):
			spaces = true
		default:
			return -1
		}
	}
	return -1
}

// isAlnum: an ASCII letter or digit.
func isAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// cutLineEnd: how much of buf git reads before a cut line (git's
// wt_status_locate_end): all of it without one.
func cutLineEnd(buf string) int {
	if strings.HasPrefix(buf, cutLine) {
		return 0
	}
	if i := strings.Index(buf, "\n"+cutLine); i >= 0 {
		return i + 1
	}
	return len(buf)
}

// ignoredMessageBytes: how many bytes at the end of buf git leaves out of
// a message's trailers: what follows a cut line, and the comments, blank
// lines and old "Conflicts:" block before it (ignored_log_message_bytes).
func ignoredMessageBytes(buf string) int {
	cutoff := cutLineEnd(buf)
	tail, conflicts := 0, false
	for bol := 0; bol < cutoff; {
		next := min(nextLine(buf, bol), cutoff)
		switch {
		case strings.HasPrefix(buf[bol:cutoff], commentLine) || buf[bol] == '\n':
			tail = cmpOr(tail, bol)
		case strings.HasPrefix(buf[bol:], "Conflicts:\n"):
			conflicts, tail = true, cmpOr(tail, bol)
		case conflicts && buf[bol] == '\t':
		case tail != 0:
			tail, conflicts = 0, false
		}
		bol = next
	}
	if tail != 0 {
		return len(buf) - tail
	}
	return len(buf) - cutoff
}

// cmpOr: a, or b where a is 0 (a run that starts at the message's first
// byte isn't told from none, as in git).
func cmpOr(a, b int) int {
	if a != 0 {
		return a
	}
	return b
}

// trailerBlockStart: where the trailer block of buf[:n] starts, n for
// none (git's find_trailer_block_start): the last paragraph after the
// first, when it is all trailers (continuation lines go with the one
// before), or holds a line git generates and is at least a quarter
// trailers.
func trailerBlockStart(buf string, n int) int {
	title := 0
	for title < n && (strings.HasPrefix(buf[title:n], commentLine) || !blankLine(buf[:n], title)) {
		title = nextLine(buf[:n], title)
	}
	var b trailerBlockCount
	for l := lastLine(buf, n); l >= title && l >= 0; l = lastLine(buf, l) {
		if start, done := b.line(buf, n, l); done {
			return start
		}
	}
	return n
}

// trailerBlockCount: trailerBlockStart's count of the lines read so far,
// from the end.
type trailerBlockCount struct {
	recognized                          bool
	trailers, others, maybeContinuation int
	started                             bool
}

// line: counts the line at l of buf[:n]; at a blank line before the
// paragraph, done with where the block starts (n for none).
func (b *trailerBlockCount) line(buf string, n, l int) (int, bool) {
	line := buf[l:n]
	switch {
	case strings.HasPrefix(line, commentLine):
		b.others, b.maybeContinuation = b.others+b.maybeContinuation, 0
		return 0, false
	case blankLine(buf[:n], l):
		if !b.started {
			return 0, false
		}
		b.others += b.maybeContinuation
		if b.recognized && b.trailers*3 >= b.others || b.trailers > 0 && b.others == 0 {
			return nextLine(buf[:n], l), true
		}
		return n, true
	}
	b.started = true
	switch {
	case hasAnyPrefix(line, gitGeneratedPrefixes):
		b.trailers, b.maybeContinuation, b.recognized = b.trailers+1, 0, true
	case trailerSeparator(line) >= 1 && !gitSpace(line[0]):
		b.trailers, b.maybeContinuation = b.trailers+1, 0
	case gitSpace(line[0]):
		b.maybeContinuation++
	default:
		b.others, b.maybeContinuation = b.others+1+b.maybeContinuation, 0
	}
	return 0, false
}

// hasAnyPrefix: s starts with one of prefixes.
func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// trailerBlockLines: the lines of a trailer block, each with the
// continuation lines (starting with a space) after it joined to it where it
// is a trailer (git's trailer_block_get): a joined line is the block's
// text from the trailer to its last continuation line, not a copy.
func trailerBlockLines(block string) []string {
	var lines []string
	joins, start := false, 0
	for i := 0; i < len(block); {
		next := nextLine(block, i)
		if joins && gitSpace(block[i]) {
			lines[len(lines)-1] = block[start:next]
		} else {
			lines, start = append(lines, block[i:next]), i
			joins = trailerSeparator(block[i:next]) >= 1
		}
		i = next
	}
	return lines
}

// trailerLines: the trailers whose key is key (in any case), each as
// "key: value", a \x1d (coWriterSeparator) between two, as
// %(trailers:key=…,separator=%x1d) gives them: an empty value is seen.
func trailerLines(trailers []Trailer, key string) string {
	var lines []string
	for _, t := range trailers {
		if strings.EqualFold(t.Key, key) {
			lines = append(lines, t.Key+": "+t.Value)
		}
	}
	return strings.Join(lines, coWriterSeparator)
}
