// The way back by the branch's log (MendHistory), where the last commits were
// made by hand, by git commit, and no line of the saved note says how they came
// to be: the log's last line does, where it is whole. Only the last of them may
// be lost, on a whole one. Any other way is wayBack's, which leaves a lost
// commit that isn't Zonewiki's to the admin.

package gitrepo

import (
	"cmp"
	"os"
	"slices"
	"strings"
)

// handWords: how git's words for a commit made by hand on the one before
// begin; aloneWords: those that show the step also without a note. Not a
// merge, a pull, a rebase or a reset.
var (
	handWords  = []string{"commit:", "commit (cherry-pick):", "cherry-pick:", "revert:"}
	aloneWords = []string{"commit:", "commit (amend):"}
)

// byHand: the way back where the log's last commit was made by hand
// (handLine): to that commit where it is whole (only the branch's file is torn),
// else, where it is lost, to the whole one it was made on. Not where the last
// save's line is open and no commit of it is known: the lost one may be that
// save's. beside is asked of it, as of any way.
func (m *historyMend) byHand() (to string, given []string, ok bool) {
	end, ok := m.handLine()
	if !ok {
		return "", nil, false
	}
	if whole, _ := m.looked(end.to); whole {
		to = end.to
	} else if lost, err := m.lost(Result{}, end.to); err != nil || len(lost) == 0 {
		return "", nil, false
	} else if len(m.landings) > 0 && m.last().Made == "" && !m.last().Closed {
		return "", nil, false
	} else {
		to, given = m.readable(end.from), []string{end.to}
		if to == "" {
			return "", nil, false
		}
		if whole, _ := m.looked(to); !whole {
			return "", nil, false
		}
		m.steps = append(m.steps, backStep{end.to, to, end.at})
	}
	m.loss = true
	m.place, m.placeAt = to, end.at
	if len(m.landings) > 0 {
		m.placeAt = min(end.at, m.last().At)
	}
	return to, given, true
}

// handLine: the last line of the branch's log, where it is whole and says that
// a commit was made by hand, and nothing speaks for one after it: the branch
// names that commit, or its torn file was written up to a minute after the
// line. With a note, only where the log leads to it (ledByHand); without one,
// only where the file is torn.
func (m *historyMend) handLine() (end logLine, ok bool) {
	if len(m.lines) == 0 {
		return end, false
	}
	end = m.lines[len(m.lines)-1]
	written, words := m.written.Unix(), handWords
	if len(m.landings) == 0 {
		words = aloneWords
	}
	switch {
	case !end.says(words) || m.noted(end.to) || !m.logEndsIn(end):
		return end, false
	case m.torn && (written < end.at || written > end.at+landingTakes):
		return end, false
	case !m.torn && (m.id != end.to || len(m.landings) == 0):
		return end, false
	}
	return end, len(m.landings) == 0 || m.ledByHand()
}

// ledByHand: whether the log's lines lead from where the last landing left the
// branch to the log's end, each a commit made by hand on the one before and
// none older than the landing.
func (m *historyMend) ledByHand() bool {
	last := m.last()
	from := cmp.Or(last.Made, last.Head)
	for i, l := range slices.Backward(m.lines) {
		if !l.says(handWords) || l.at < last.At || i < len(m.lines)-1 && !strings.HasSuffix(l.to, m.lines[i+1].from) {
			return false
		}
		if strings.HasSuffix(from, l.from) {
			return true
		}
	}
	return false
}

// says: whether the line's words begin with one of begin.
func (l logLine) says(begin []string) bool {
	return slices.ContainsFunc(begin, func(words string) bool { return strings.HasPrefix(l.words, words) })
}

// logEndsIn: whether the branch's log ends in the line l, whole and with
// nothing else in it: no part of an earlier line or zeros before its ids, nor
// zeros or another line's ids in its words.
func (m *historyMend) logEndsIn(l logLine) bool {
	b, err := os.ReadFile(m.path("logs", m.ref))
	log, ended := strings.CutSuffix(string(b), "\n")
	line := log[strings.LastIndex(log, "\n")+1:]
	from, _, _ := strings.Cut(line, " ")
	return err == nil && ended && slices.Equal(logLines(line), []logLine{l}) &&
		len(from) == len(l.to) && strings.HasSuffix(from, l.from) &&
		!strings.Contains(line, "\x00") && !strings.Contains(l.words, l.to[len(l.to)-len(l.from):])
}
