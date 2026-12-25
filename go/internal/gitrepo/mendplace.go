// Where the branch was last known to be (MendHistory), for a lost commit of
// which the branch's log has no line, or only what a cut left of its last one.
// Nothing then shows what else the branch had there, so every whole commit
// beside that place counts, whatever its time (anyAge), and Zonewiki's log says
// that what was lost there isn't known.

package gitrepo

import (
	"cmp"
	"errors"
	"io/fs"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
)

// byPlace: the way back from where the branch was last known to be, where the
// branch names a lost commit without a whole line in its log, or its file is
// torn and there is no note, or was written after a last save at whose commit
// the log ends, or a cut last line shows that somebody went on from there. Not
// where that line has enough left of the id it went to for a
// whole commit, where the commits made by hand since the last save end at one
// that isn't whole, nor where that save made none, or none that is known, and the
// log doesn't go on from there.
func (m *historyMend) byPlace() (to string, given []string, ok bool) {
	lines, cut, ok := m.cutEnd()
	at := m.lastPlace(lines, m.landings)
	if !ok || at == "" || !strings.HasPrefix(at, cut.from) || !m.wroteAfter(lines) || !m.leftAt(at, cut) || m.fitsWhole(cut.to) {
		return "", nil, false
	}
	x := m.id
	if m.torn && len(cut.to) == len(at) {
		x = cut.to
	}
	if x != "" {
		if !m.goneUnnamed(x, cut.to, lines) {
			return "", nil, false
		}
		given = append(given, x)
	} else if given, ok = m.offHead(at, lines); !ok && len(m.landings) > 0 && cut.from == "" {
		return "", nil, false // the log's whole end alone doesn't outweigh it
	}
	for _, x := range given {
		m.steps = append(m.steps, backStep{x, at, 0})
	}
	m.byLog, m.anyAge, m.unknown, m.loss, m.landed = true, true, true, true, len(m.landings) > 0
	to, given, err := m.walk(at, given, nil)
	return to, given, err == nil
}

// wroteAfter: whether the branch has a file of its own, no older than the last
// of lines, nor than the last landing.
func (m *historyMend) wroteAfter(lines []logLine) bool {
	written := m.written.Unix()
	return !m.written.IsZero() && (len(lines) == 0 || written >= lines[len(lines)-1].at) &&
		(len(m.landings) == 0 || written >= m.last().At)
}

// leftAt: whether at, by the last landing, may be what a commit that is lost was
// made on (byPlace): its commit, or a whole one made by hand after it. Without a
// commit of the landing's own the lost one may be that. A torn file alone says
// of no such commit, but where the landing is closed, HEAD wasn't written
// since (switched), and a whole line to its commit ends the log. Any, without a landing.
func (m *historyMend) leftAt(at string, cut logLine) bool {
	if len(m.landings) == 0 {
		return true
	}
	made := m.last().Made
	switch {
	case m.torn && made == "":
		return false
	case m.torn && cut.from == "":
		end := len(m.lines) - 1
		return at == made && m.last().Closed && !m.switched() && end >= 0 && m.lines[end].to == at && m.logEndsIn(m.lines[end])
	case at == made:
		return true
	}
	return at != m.last().Head && m.isWhole(at)
}

// offHead: the lost commits, the newest first, that HEAD's log names since the
// branch was at at, where the branch's own (lines) doesn't: to be named. Where
// it has no line to at, those later than the last of lines. byHand:
// that log can be read, and says of nothing there but commits made by hand,
// each lost or, for beside to ask, readable.
func (m *historyMend) offHead(at string, lines []logLine) (lost []string, byHand bool) {
	b, err := os.ReadFile(m.path("logs", "HEAD"))
	if err != nil {
		return nil, errors.Is(err, fs.ErrNotExist)
	}
	heads := logLines(string(b))
	since := len(heads)
	for len(lines) > 0 && since > 0 && heads[since-1].at > lines[len(lines)-1].at {
		since--
	}
	for i, l := range slices.Backward(heads) {
		if l.to == at {
			since = i + 1
			break
		} else if strings.HasSuffix(at, l.from) {
			since = i
			break
		}
	}
	byHand = true
	for _, l := range heads[since:] {
		if strings.HasPrefix(l.words, "checkout:") { // the rest is another branch's
			break
		}
		if slices.Contains(lines, l) {
			continue
		}
		byHand = byHand && l.says(stepWords)
		if _, read := m.commits[l.to]; read || slices.Contains(lost, l.to) {
			continue
		}
		if m.goneUnnamed(l.to, "", lines) {
			lost = append([]string{l.to}, lost...)
		} else {
			byHand = false
		}
	}
	return lost, byHand
}

// fitsWhole: whether left, what is left of an id, may be a commit's that can be
// read; not where nothing is left.
func (m *historyMend) fitsWhole(left string) bool {
	return left != "" && slices.ContainsFunc(slices.Collect(maps.Keys(m.commits)), func(id string) bool { return strings.HasPrefix(id, left) })
}

// isWhole: whether the commit id is whole (looked); "" is none.
func (m *historyMend) isWhole(id string) bool {
	if id == "" {
		return false
	}
	whole, _ := m.looked(id)
	return whole
}

// goneUnnamed: whether the commit x is lost, neither the note nor a line of the
// log names it, and it fits what is left of a cut line's id.
func (m *historyMend) goneUnnamed(x, left string, lines []logLine) bool {
	lost, err := m.lost(Result{}, x)
	return err == nil && len(lost) > 0 && strings.HasPrefix(x, left) && !m.noted(x) &&
		!slices.ContainsFunc(lines, func(l logLine) bool { return l.to == x || strings.HasSuffix(x, l.from) })
}

// lastPlace: where the branch was last known to be, by the first lines of its
// log and the landings from then: the lines' end, where the last landing left the
// branch there or commits made by hand lead there from it, without a landing
// where git commit made it; or, where the log lost its end before that landing,
// what the landing says, unless HEAD was written since (it may be of another
// branch). "": not known.
func (m *historyMend) lastPlace(lines []logLine, landings []SavedLanding) string {
	var end logLine
	if len(lines) > 0 {
		end = lines[len(lines)-1]
	}
	if len(landings) == 0 {
		if !end.says(aloneWords) || m.wholeFrom(end) == "" {
			return ""
		}
		return end.to
	}
	last := landings[len(landings)-1]
	at := cmp.Or(last.Made, last.Head)
	named := slices.ContainsFunc(lines, func(l logLine) bool { return l.to == at || strings.HasSuffix(at, l.from) })
	head := m.headWritten()
	switch {
	case end.to != "" && (end.to == at || ledByHand(lines, last)):
		return end.to
	case !named && end.to != "" && end.at <= last.At && m.known()[end.to] && !head.IsZero() && head.Unix() < last.At:
		return at
	}
	return ""
}

// placeBefore: where the branch was last known to be (lastPlace) before the lost
// commit x, of which its log has no line, by the landings before x. Every whole
// commit beside counts then (anyAge). "": not known.
func (m *historyMend) placeBefore(x string, prior []SavedLanding) string {
	lines := m.lines
	if on := slices.IndexFunc(lines, func(l logLine) bool { return strings.HasSuffix(x, l.from) }); on >= 0 {
		lines = lines[:on]
	}
	to := m.lastPlace(lines, prior)
	if to != "" {
		m.anyAge, m.unknown = true, true
	}
	return to
}

// cutLineRe: what a cut leaves of a log's last line: a part of its first id, or
// that and a part of the rest.
var cutLineRe = regexp.MustCompile(`^([0-9a-f]+)(?:( )([0-9a-f]*)(?:( )[^\x00\t]*(?:\t([^\x00]*))?)?)?$`)

// cutEnd: the whole lines of the branch's log, and what a cut left of a last
// one: its ids, whole or a part, "" where nothing is left; zeros alone are
// nothing. Not ok where the log can't be read, or that line's rest shows
// anything but a commit made or amended by hand, or can't be of one line.
func (m *historyMend) cutEnd() (lines []logLine, cut logLine, ok bool) {
	b, err := os.ReadFile(m.path("logs", m.ref))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, cut, false
	}
	log := string(b)
	at := strings.LastIndex(log, "\n") + 1
	lines = logLines(log[:at])
	if strings.Trim(log[at:], "\x00") == "" {
		return lines, cut, true
	}
	cut, ok = m.cutLine(log[at:])
	return lines, cut, ok
}

// cutLine: the ids in tail, a line of the log without its end (cutEnd).
func (m *historyMend) cutLine(tail string) (cut logLine, ok bool) {
	whole := 0 // an id's length
	for id := range m.commits {
		whole = len(id)
		break
	}
	p := cutLineRe.FindStringSubmatch(tail)
	if p == nil {
		return cut, false
	}
	fits := func(id, behind string) bool { return len(id) == whole || len(id) < whole && behind == "" }
	by := func(w string) bool { return strings.HasPrefix(p[5], w) || strings.HasPrefix(w, p[5]) }
	ok = fits(p[1], p[2]) && fits(p[3], p[4]) && strings.Trim(p[1], "0") != "" &&
		len(idsRe.FindAllString(tail, -1)) <= 1 && slices.ContainsFunc(stepWords, by)
	return logLine{from: p[1], to: p[3]}, ok
}
