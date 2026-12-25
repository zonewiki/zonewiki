// The way back to the newest whole commit (MendHistory), a step at a time: by
// the saved note, and where no line of it says how a commit came to be, by the
// branch's log. Where a person committed last, the log's last line is where the
// way starts (byHand). Where the log has no whole line for what is lost, see
// mendplace.go.

package gitrepo

import (
	"cmp"
	"errors"
	"os"
	"slices"
	"strings"
)

// handWords: how git's words for a commit made by hand on the one before
// begin; stepWords: those, and an amend's, which was made of the one before;
// aloneWords: those that show the step also without a note. Not a merge, a
// pull, a rebase or a reset.
var (
	handWords  = []string{"commit:", "commit (cherry-pick):", "cherry-pick:", "revert:"}
	stepWords  = append(slices.Clip(handWords), amendWords)
	aloneWords = []string{"commit:", amendWords}
)

const amendWords = "commit (amend):"

// wayBack: the newest whole commit and the ids given up ("": not known). An
// error where a step isn't known, or the commits given up lie more than
// lostSpan apart: no cut's.
func (m *historyMend) wayBack() (to string, given []string, err error) {
	if to, given, ok := m.byHand(); ok {
		return to, given, nil
	}
	m.startAnew()
	if to, given, err = m.wayStart(); err == nil {
		var times []int64
		if m.torn && len(given) > 0 {
			times = append(times, m.last().At)
		}
		to, given, err = m.walk(to, given, append(times, m.savedOn(m.id)...))
	}
	if err == nil {
		return to, given, nil
	}
	loss := m.loss
	m.startAnew()
	if to, given, ok := m.byPlace(); ok {
		return to, given, nil
	}
	m.loss = loss
	return "", nil, err
}

// savedOn: when the landings since the first that found the branch at the
// commit id, or made it, made theirs: an older file of the branch may name what
// they stand on. Where none did, a person's commit, those since its time.
func (m *historyMend) savedOn(id string) (times []int64) {
	first := slices.IndexFunc(m.landings, func(l SavedLanding) bool { return id != "" && (l.Head == id || l.Made == id) })
	if c, there := m.commits[id]; first < 0 && there {
		first = slices.IndexFunc(m.landings, func(l SavedLanding) bool { return l.At >= c.at })
	}
	if first < 0 {
		return nil
	}
	for _, l := range m.landings[first:] {
		if l.Made != "" {
			times = append(times, l.At)
		}
	}
	return times
}

// startAnew: no step of a way is taken yet.
func (m *historyMend) startAnew() {
	m.steps, m.landed, m.byLog, m.anyAge, m.unknown, m.ahead = nil, false, false, false, false, len(m.landings)
	m.place, m.placeAt, m.older = "", 0, false
}

// walk: the way back from to, a step (before) at a time, beside what is given
// up already, whose times are times. Where the log showed a step, it says for
// beside where that led.
func (m *historyMend) walk(to string, given []string, times []int64) (string, []string, error) {
	for {
		if slices.Contains(given, to) {
			if _, whole := m.commits[to]; !whole && !m.made(to) {
				return "", nil, notKnown(to) // before went on from it to the last landing, which stands on it
			}
			return "", nil, errors.New("the saved note leads round in a circle")
		}
		checked := m.check(to)
		if checked.Code == 0 {
			break
		}
		parent, at, err := m.before(to, checked)
		if err != nil {
			return "", nil, err
		}
		given, m.steps = append(given, to), append(m.steps, backStep{to, parent, at})
		if at != 0 { // not known where no line shows the step
			times = append(times, at)
		}
		if len(times) > 0 && slices.Max(times)-slices.Min(times) > lostSpan {
			return "", nil, errors.New("the commits that would be given up lie more than 10 minutes apart")
		}
		to = parent
	}
	if m.byLog {
		m.place = to
		if len(m.landings) > 0 {
			times = append(times, m.last().At)
		}
		if !m.anyAge && len(times) > 0 {
			m.placeAt = slices.Min(times)
		}
	}
	return to, given, nil
}

// byHand: the way back where the log's last commit was made by hand
// (handLine): to that commit where it is whole (only the branch's file is torn),
// else, where it or a part of it is lost, to the newest whole one under it (of an amended one,
// to the one before), past others that are broken by themselves. Not where the
// last save's line is open and no commit of it is known: the lost one may be
// that save's; nor where the branch names one that can be read: wayStart goes by
// what that stands on. An older file's commit is one of those given up. beside
// is asked of it, as of any way.
func (m *historyMend) byHand() (to string, given []string, ok bool) {
	m.startAnew()
	end, ok := m.handLine()
	if !ok {
		return "", nil, false
	}
	m.older = !m.torn && m.id != end.to
	m.byLog, m.unknown, m.loss = true, m.torn || m.older, true
	to = end.to
	if whole, broken := m.looked(end.to); !whole {
		if _, read := m.commits[end.to]; !broken || m.killed() || read && m.id == end.to {
			return "", nil, false
		}
		if to = m.stepFrom(end); to == "" {
			return "", nil, false
		}
		given = []string{end.to}
		m.steps = append(m.steps, backStep{end.to, to, end.at})
	} else if len(m.landings) > 0 && end.says([]string{amendWords}) {
		return "", nil, false
	}
	to, given, err := m.walk(to, given, []int64{end.at})
	return to, given, err == nil && (!m.older || slices.Contains(given, m.id)) && !slices.ContainsFunc(given, func(id string) bool {
		_, broken := m.alone(id)
		return !broken
	})
}

// killed: whether the last landing's line is open and no commit of it known.
func (m *historyMend) killed() bool {
	return len(m.landings) > 0 && m.last().Made == "" && !m.last().Closed
}

// handLine: the last line of the branch's log, where it is whole and says that
// a commit was made by hand, and nothing speaks for one after it: the branch
// names that commit, or its torn file wasn't written later than a minute after
// the line. One from before says nothing against that: the cut took the time of
// its last write too. Or its file is an older one: git writes the line first, so
// it is from an earlier second, where that of a reset, whose line may be lost,
// isn't. With a note, only where the log leads to it (ledByHand).
func (m *historyMend) handLine() (end logLine, ok bool) {
	if len(m.lines) == 0 {
		return end, false
	}
	end = m.lines[len(m.lines)-1]
	words := stepWords
	if len(m.landings) == 0 {
		words = aloneWords
	}
	switch {
	case !end.says(words) || m.noted(end.to) || !m.logEndsIn(end):
		return end, false
	case m.torn && (m.written.IsZero() || m.written.Unix() > end.at+landingTakes):
		return end, false
	case !m.torn && m.id != end.to && (m.written.IsZero() || m.written.Unix() >= end.at || m.maybeReset(end.to)):
		return end, false
	}
	return end, len(m.landings) == 0 || ledByHand(m.lines, m.last())
}

// ledByHand: whether the lines of the branch's log lead from where the landing
// last left the branch to their end, each a commit made or amended by hand on
// the one before and none older than the landing.
func ledByHand(lines []logLine, last SavedLanding) bool {
	from := cmp.Or(last.Made, last.Head)
	for i, l := range slices.Backward(lines) {
		if !l.says(stepWords) || l.at < last.At || i < len(lines)-1 && !strings.HasSuffix(l.to, lines[i+1].from) {
			return false
		}
		if strings.HasSuffix(from, l.from) {
			return true
		}
	}
	return false
}

// beforeLost: before of the lost commit x under others, which no landing made:
// by the last line of the branch's log to it, where that is whole, and leads
// to it from the landing before (prior); without such a line, where the branch
// was last known to be (lastPlace).
func (m *historyMend) beforeLost(x string) (to string, at int64, err error) {
	prior := m.prior(x)
	i := len(m.lines) - 1
	for i >= 0 && m.lines[i].to != x {
		i--
	}
	if i < 0 {
		lines := m.lines
		if on := slices.IndexFunc(lines, func(l logLine) bool { return strings.HasSuffix(x, l.from) }); on >= 0 {
			lines = lines[:on]
		}
		if to = m.lastPlace(lines, prior); to == "" {
			return "", 0, notKnown(x)
		}
		m.byLog, m.anyAge, m.unknown = true, true, true
		return to, 0, nil
	}
	l, words := m.lines[i], stepWords
	if len(prior) == 0 {
		words = aloneWords
	}
	to = m.stepFrom(l)
	if to == "" || !l.says(words) || len(prior) > 0 && !ledByHand(m.lines[:i+1], prior[len(prior)-1]) {
		return "", 0, notKnown(x)
	}
	m.byLog = true
	return to, l.at, nil
}

// stepFrom: wholeFrom, but of an amend only a version that is whole.
func (m *historyMend) stepFrom(l logLine) string {
	from := m.wholeFrom(l)
	if l.says([]string{amendWords}) && !m.isWhole(from) {
		return ""
	}
	return from
}

// prior: the landings from before the commit x of the way back: those before
// the first that found the branch at it, or as for the commit after it.
func (m *historyMend) prior(x string) []SavedLanding {
	if i := slices.IndexFunc(m.landings, func(l SavedLanding) bool { return l.Head == x }); i >= 0 {
		m.ahead = i
	}
	return m.landings[:m.ahead]
}

// says: whether the line's words begin with one of begin.
func (l logLine) says(begin []string) bool {
	return slices.ContainsFunc(begin, func(words string) bool { return strings.HasPrefix(l.words, words) })
}

// logEndsIn: whether the branch's log ends in the line l, whole (cleanLine).
func (m *historyMend) logEndsIn(l logLine) bool {
	b, err := os.ReadFile(m.path("logs", m.ref))
	log, ended := strings.CutSuffix(string(b), "\n")
	return err == nil && ended && cleanLine(log[strings.LastIndex(log, "\n")+1:], l) != ""
}

// wholeFrom: the whole id that the line l of the branch's log took the branch
// from; "": it has no such line that is whole (cleanLine), or began there.
func (m *historyMend) wholeFrom(l logLine) string {
	b, err := os.ReadFile(m.path("logs", m.ref))
	if err != nil {
		return ""
	}
	for line := range strings.Lines(string(b)) {
		if text, ended := strings.CutSuffix(line, "\n"); ended {
			if from := cleanLine(text, l); strings.Trim(from, "0") != "" {
				return from
			}
		}
	}
	return ""
}

// cleanLine: the first id of a log's line that is l and nothing else: no part of
// an earlier line or zeros before its ids, nor zeros or another line's ids in
// its words; "": it isn't.
func cleanLine(line string, l logLine) (from string) {
	from, _, _ = strings.Cut(line, " ")
	if slices.Equal(logLines(line), []logLine{l}) && len(from) == len(l.to) && strings.HasSuffix(from, l.from) &&
		!strings.Contains(line, "\x00") && !strings.Contains(l.words, l.to[len(l.to)-len(l.from):]) {
		return from
	}
	return ""
}
