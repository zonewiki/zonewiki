// What a way back would drop (MendHistory): asked once, of the place it leads
// to, before anything is written. A commit that no line of the saved note
// made and that is whole by itself is never given up, nor left behind where
// the branch may have stood on it; where that can't be told, neither. The
// admin decides then.

package gitrepo

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// backStep: a step of the way back: the commit given up, its time, and
// where the way went from it.
type backStep struct {
	from, to string
	at       int64
}

// alone: whether the commit id is whole by itself (its own object, its tree
// and all in that), whatever it stands on, or broken by itself. Neither: that
// can't be told. By fsck of the tree: ls-tree ends with 0 also where a text
// is lost.
func (m *historyMend) alone(id string) (whole, broken bool) {
	read := m.ask("cat-file", "-p", id)
	line, _, _ := strings.Cut(read.Stdout, "\n")
	if tree, ok := strings.CutPrefix(line, "tree "); ok && read.Code == 0 {
		return m.looked(tree)
	}
	lost, err := m.lost(Result{}, id)
	return false, err == nil && len(lost) > 0
}

// mayGiveUp: an error unless the commit id is broken by itself.
func (m *historyMend) mayGiveUp(id string) error {
	switch whole, broken := m.alone(id); {
	case whole:
		return fmt.Errorf("the commit %s is whole itself and stands on what is lost; it isn't Zonewiki's, or not known to be", id)
	case !broken:
		return fmt.Errorf("whether the commit %s is whole itself can't be told", id)
	}
	return nil
}

// made: whether id is a landing's commit.
func (m *historyMend) made(id string) bool {
	return slices.ContainsFunc(m.landings, func(l SavedLanding) bool { return l.Made == id })
}

// lineTo: the last line of the branch's log that set it to id.
func (m *historyMend) lineTo(id string) (line logLine, there bool) {
	for _, l := range slices.Backward(m.lines) {
		if l.to == id {
			return l, true
		}
	}
	return logLine{}, false
}

// readable: the whole id, of a commit that can be read, that a log line's
// from names (of a SHA-256 one it has the end only); "": none.
func (m *historyMend) readable(from string) string {
	for id := range m.commits {
		if strings.HasSuffix(id, from) {
			return id
		}
	}
	return ""
}

// amended: the commit that x was made of by git commit --amend, as the
// branch's log says; "": none, or it can't be read.
func (m *historyMend) amended(x string) string {
	if l, there := m.lineTo(x); there && strings.HasPrefix(l.words, "commit (amend)") {
		return m.readable(l.from)
	}
	return ""
}

// under: ids, and what they stand on as far as whole commits lead.
func (m *historyMend) under(ids ...string) map[string]bool {
	seen := map[string]bool{}
	for len(ids) > 0 {
		id := ids[0]
		ids = ids[1:]
		if !seen[id] {
			seen[id] = true
			ids = append(ids, m.commits[id].parents...)
		}
	}
	return seen
}

// known: the commits the note names, and what they stand on: the branch had
// them by the last landing.
func (m *historyMend) known() map[string]bool {
	var ids []string
	for _, l := range m.landings {
		ids = append(ids, l.Made, l.Head)
	}
	return m.under(ids...)
}

// beside: an error where the branch, taken back to to, would lose a whole
// commit that no landing made, or may: one that a commit given up brought in
// (broughtIn), one that stands where the branch may have stood (stoodOn) or
// on what is lost, whatever its time, or one no older than the last landing
// (than the commits given up, where the way didn't start at the note's; by the
// log alone, than the older of both). Not
// one that the branch had left by then (left), nor one broken by itself, which
// is named (broken); what stands on that counts. One without a parent, newer
// than the torn file and the log's end, was never the branch's: git can't write
// over such a file, so each save tried there begins anew.
func (m *historyMend) beside(to string, given []string) error {
	kept := m.under(to)
	if err := m.asSaved(to, kept, given); err != nil {
		return err
	}
	brought, err := m.broughtIn(kept, given)
	if err != nil {
		return err
	}
	gone := m.goneBackFrom(kept)
	known := m.known()
	if m.anyAge { // broughtIn may have said so only now
		known, m.place, m.placeAt = nil, to, 0
	}
	b := &besideWay{m, kept, brought, known, m.left(to), m.stoodOn(to), m.unloggedSince()}
	for _, id := range slices.Concat(given, m.stale) {
		b.kept[id] = true // named among those given up
	}
	ids := slices.Sorted(maps.Keys(m.commits))
	for again := true; again; { // what stands on a broken one counts too
		again = false
		for _, id := range ids {
			if b.kept[id] || id == m.passed || m.made(id) || !b.counts(id) {
				continue
			}
			broken, err := b.leaveOut(id)
			if err != nil {
				return err
			}
			b.kept[id], again = true, again || broken
		}
	}
	b.nameLeft(gone)
	return nil
}

// nameLeft: those of gone (goneBackFrom), the commit passed over, and those that
// would be on no ref (onNoRef), that nothing names yet: they hold up nothing,
// but one may hold the only copy of what a commit given up said, or have been
// the branch's.
func (b *besideWay) nameLeft(gone []string) {
	m := b.m
	for _, id := range gone {
		if !b.kept[id] && !m.made(id) {
			m.leftBy = append(m.leftBy, id)
		}
	}
	if m.passed != "" && !b.kept[m.passed] {
		m.stale = append(m.stale, m.passed)
	}
	if m.logShort() {
		m.onNone = b.onNoRef()
	}
}

// onNoRef: the commits that would be left on no branch, tag or other ref, the
// newest first, but for a landing's and those named already. Where the branch's
// log may have lost its end, a reset, an amend or a merge of one, its line lost,
// may have made such a one the branch's, whatever its time.
func (b *besideWay) onNoRef() (ids []string) {
	m, on := b.m, b.m.onRefs()
	for _, id := range slices.Sorted(maps.Keys(m.commits)) {
		if !b.kept[id] && !on[id] && !m.made(id) && id != m.passed && !slices.Contains(m.leftBy, id) {
			ids = append(ids, id)
		}
	}
	slices.SortStableFunc(ids, func(x, y string) int { return cmp.Compare(m.commits[y].at, m.commits[x].at) })
	return ids
}

// onRefs: what the refs but the branch itself, and names for others, are at,
// and what that stands on as far as whole commits lead. The branch is left out
// of git's list too, which ends at a lost commit. A ref that git doesn't list, or
// no answer, says nothing: the commits then count as on none.
func (m *historyMend) onRefs() map[string]bool {
	var ids []string
	listed := m.ask("for-each-ref", "--exclude="+m.ref, "--format=%(if)%(symref)%(then)%(else)%(refname) %(objectname) %(*objectname)%(end)")
	for line := range strings.Lines(listed.Stdout) {
		if f := strings.Fields(line); len(f) > 1 && f[0] != m.ref {
			ids = append(ids, f[1:]...)
		}
	}
	return m.under(ids...)
}

// goneBackFrom: the commits not kept from which the branch went on, as its
// log says, since a commit was last made on a kept one and is kept itself.
func (m *historyMend) goneBackFrom(kept map[string]bool) (ids []string) {
	for _, l := range slices.Backward(m.lines) {
		from := m.readable(l.from)
		if kept[from] && kept[l.to] && strings.HasPrefix(l.words, "commit:") {
			break
		}
		if from != "" && !kept[from] && !slices.Contains(ids, from) {
			ids = append(ids, from)
		}
	}
	return ids
}

// besideWay: what beside asks of a commit.
type besideWay struct {
	m       *historyMend
	kept    map[string]bool // on the way back, or settled
	brought map[string]bool // broughtIn
	known   map[string]bool // the note's
	left    map[string]bool // gone back from
	on      map[string]bool // stoodOn, and those broken beside
	since   int64
}

// counts: whether the commit id may have been the branch's.
func (b *besideWay) counts(id string) bool {
	c := b.m.commits[id]
	onLost := func(p string) bool { _, there := b.m.commits[p]; return !there }
	switch {
	case b.brought[id], slices.ContainsFunc(c.parents, func(p string) bool { return b.on[p] }):
		return true
	case b.known[id]:
		return false
	}
	return c.at >= b.since || slices.ContainsFunc(c.parents, onLost)
}

// leaveOut leaves out the commit id, which counts, to be named; an error
// where it is whole, or that can't be told. broken: it is so by itself.
func (b *besideWay) leaveOut(id string) (broken bool, err error) {
	m, c := b.m, b.m.commits[id]
	switch {
	case b.left[id] && !b.brought[id]:
		m.leftBy = append(m.leftBy, id)
		return false, nil
	case len(c.parents) == 0 && m.torn && c.at > m.lastWritten():
		m.begun = append(m.begun, id)
		return false, nil
	}
	whole, broken := m.alone(id)
	if whole {
		since := m.since()
		if m.landed {
			since = m.last().At
		}
		return false, m.stopsAt(id, c.at >= since && !b.brought[id])
	} else if !broken {
		return false, fmt.Errorf("whether someone else's commit %s, beside the way back, is whole itself can't be told", id)
	}
	m.broken, b.on[id] = append(m.broken, id), true
	return true, nil
}

// stopsAt: beside's error for the whole commit id. The crash hunt reads the
// words of the first two (tests/crash/limits.py).
func (m *historyMend) stopsAt(id string, newer bool) error {
	where := "stood on the branch, or beside it, and isn't on the way back"
	switch on := m.commits[id].parents; {
	case m.landed && slices.ContainsFunc(on, func(p string) bool { return p == m.last().Head || p == m.last().Made || p == m.passed }):
		where = "stands on the last save's or beside it"
	case m.landed && newer:
		where = "is newer than the last save"
	case newer:
		where = "is newer than what is lost, and isn't on the way back"
	}
	return fmt.Errorf("someone else's commit %s %s", id, where)
}

// since: from when on a commit beside may be one the branch had.
func (m *historyMend) since() int64 {
	if m.place != "" {
		return m.placeAt
	}
	if m.landed {
		return m.last().At
	}
	var at []int64
	for _, s := range m.steps {
		at = append(at, s.at)
	}
	if len(at) == 0 {
		return 0
	}
	return slices.Min(at)
}

// unloggedSince: since, but where the branch's log may have lost its end and
// the note doesn't say where the branch was after that (landed): from the
// log's last line on, or as long before what is lost as a cut reaches; from a
// minute before a torn or an older file's time, where that is earlier: a clock
// set back may have dated the last commit so. No log at all: from the last
// landing on.
func (m *historyMend) unloggedSince() int64 {
	since := m.since()
	switch {
	case m.landed || !m.logShort():
		return since
	case len(m.lines) > 0:
		end := m.lines[len(m.lines)-1].at
		since = min(since, max(since-lostSpan, end))
		if (m.torn || m.older) && m.written.Unix() < end {
			since = min(since, m.written.Unix()-landingTakes)
		}
		return since
	case len(m.landings) > 0:
		return min(since, m.last().At)
	}
	return since - lostSpan
}

// lastLeft: where the last landing left the branch, and found it: the
// branch's file may be an older one. None where the branch's log is whole and
// shows how the branch went on from there to a commit that isn't the note's.
// An error where its commit is lost and it doesn't say where it found it.
func (m *historyMend) lastLeft() ([]string, error) {
	if len(m.landings) == 0 {
		return nil, nil
	}
	last := m.last()
	if _, there := m.lineTo(cmp.Or(last.Made, last.Head)); there && !m.landed && !m.logShort() {
		return nil, nil
	}
	if _, there := m.commits[last.Made]; !there && last.Made != "" && last.Head == "" {
		return nil, fmt.Errorf("the last save's commit %s is lost, and its line doesn't say on what it stood, so that can't be told", last.Made)
	}
	return []string{last.Made, last.Head}, nil
}

// lastLogged: where the branch's log may have lost its end, the commits its
// last lines name, as far back as a cut reaches: a lost line may have left
// one, or put the branch there again. None where the note says all that
// happened since the log's end.
func (m *historyMend) lastLogged() (ids []string) {
	if len(m.lines) == 0 || !m.logShort() {
		return nil
	}
	end := m.lines[len(m.lines)-1]
	if m.landed && m.notedSince(end.to) {
		return nil
	}
	for _, l := range m.lines {
		if l.at >= end.at-lostSpan {
			ids = append(ids, l.to)
		}
	}
	return ids
}

// notedSince: whether the landings alone lead from the commit id to the last
// one, each made on the one before.
func (m *historyMend) notedSince(id string) bool {
	at := m.last().Head
	if id == at || id == m.last().Made {
		return true
	}
	for _, l := range slices.Backward(m.landings) {
		if l.Made != "" && l.Made == at {
			if at = l.Head; at == id {
				return true
			}
		}
	}
	return false
}

// stoodOn: the commits on which any other, however old, may have been the
// branch's: the last landing's and the one passed over (not where a whole log
// shows how the branch went on from there), those given up that
// no landing made, and where neither the note nor the log says from where the
// branch came to one given up, the one under that: an amend may have left it.
// And the one the way by the log leads to (walk); where the file is torn or
// older, also what to, where the way ends, stands on: a lost line may have been
// an amend, whatever its date. By the note's way only where the file was
// written since.
func (m *historyMend) stoodOn(to string) map[string]bool {
	on := map[string]bool{}
	if m.landed || len(m.landings) > 0 && m.logShort() {
		on[m.last().Head], on[m.last().Made], on[m.passed] = true, true, true
	}
	on[m.place] = true
	if (m.torn || m.older) && (m.place != "" || m.writtenSince()) {
		for _, p := range m.commits[to].parents {
			on[p] = true
		}
	}
	for _, s := range m.steps {
		if !m.made(s.from) {
			on[s.from] = true
		}
		line, there := m.lineTo(s.from)
		if !(there && strings.HasSuffix(s.to, line.from)) &&
			!slices.ContainsFunc(m.landings, func(l SavedLanding) bool { return l.Made == s.from && l.Head == s.to }) {
			on[s.to] = true
		}
	}
	delete(on, "")
	return on
}

// writtenSince: whether the branch's file was written in a later second than
// both the last landing's and the log's last line: by something neither tells.
func (m *historyMend) writtenSince() bool {
	written := m.written.Unix()
	return (len(m.landings) == 0 || written > m.last().At) &&
		(len(m.lines) == 0 || written > m.lines[len(m.lines)-1].at)
}

// lastWritten: when the branch was last known to be written: its file's time, or
// the log's last line's, where that is later.
func (m *historyMend) lastWritten() int64 {
	at := m.written.Unix()
	if len(m.lines) > 0 {
		at = max(at, m.lines[len(m.lines)-1].at)
	}
	return at
}

// logShort: whether the branch's log may have lost its end: it doesn't end
// at the branch's id, or has no whole line for a commit given up.
func (m *historyMend) logShort() bool {
	return m.torn || m.anyAge || len(m.lines) == 0 || m.lines[len(m.lines)-1].to != m.id
}

// left: the commits that the branch's log names only before its last line to
// to: the branch had gone back from them. Where the log may have lost its end
// (logShort), only those from more than lostSpan before that: a lost line may
// have put the branch there again.
func (m *historyMend) left(to string) map[string]bool {
	left, last := map[string]bool{}, -1
	for i, l := range m.lines {
		if l.to == to {
			last = i
		}
	}
	if last < 0 {
		return left
	}
	end, short := m.lines[len(m.lines)-1], m.logShort()
	for i, l := range m.lines {
		if i > last {
			delete(left, l.to)
		} else if !short || l.at < end.at-lostSpan {
			left[l.to] = true
		}
	}
	return left
}

// cameFrom: the commits from which the branch came to x, as its log says: a
// rebase leaves one. Those of a lost one that a commit --amend made x of are
// x's. An error where another is lost, so that what it stood on isn't known,
// or where the log has lost the line that tells.
func (m *historyMend) cameFrom(x string, given []string) (from []string, err error) {
	asked := []string{x}
	for i := 0; i < len(asked); i++ {
		lines, err := m.broughtTo(asked[i])
		if err != nil {
			return nil, err
		}
		for _, l := range lines {
			ends := func(id string) bool { return id != "" && strings.HasSuffix(id, l.from) }
			made := slices.IndexFunc(m.landings, func(s SavedLanding) bool { return ends(s.Made) })
			switch id := m.readable(l.from); {
			case id != "":
				from = append(from, id)
			case made >= 0:
				from = append(from, m.landings[made].Made)
			case slices.ContainsFunc(given, ends): // asked by itself
			case !strings.HasPrefix(l.words, "commit ("):
				return nil, fmt.Errorf("the branch came to %s from %s, which is lost, so what that stood on can't be told", asked[i], l.from)
			case !slices.Contains(asked, l.from):
				asked = append(asked, l.from)
			}
		}
	}
	return from, nil
}

// broughtTo: the lines of the branch's log that brought it to x (of a SHA-256
// id its end is enough), but for a reset to x, which gives up by itself what
// it leaves. None where a landing made x, or x is "". An error where the log
// goes on from x and no line before that says how the branch got there, but
// where every whole commit counts anyway (anyAge).
func (m *historyMend) broughtTo(x string) (lines []logLine, err error) {
	if x == "" || slices.ContainsFunc(m.landings, func(l SavedLanding) bool { return l.Made != "" && strings.HasSuffix(l.Made, x) }) {
		return nil, nil
	}
	there := false
	for i, l := range m.lines {
		if !there && i > 0 && !m.anyAge && strings.HasSuffix(x, l.from) {
			return nil, fmt.Errorf("the branch's log has no line that says how it came to %s", x)
		}
		if !strings.HasSuffix(l.to, x) {
			continue
		}
		there = true
		reset := func(words string) bool { return strings.HasPrefix(l.words, words) }
		if strings.Trim(l.from, "0") != "" && !slices.ContainsFunc([]string{"reset:", "branch:", wentBack}, reset) {
			lines = append(lines, l)
		}
	}
	return lines, nil
}

// broughtIn: the commits not kept that the ones given up stand on, by any of
// their parents, those the branch came from (cameFrom), and those it was last
// known to be at (lastLeft, lastLogged), with what they stand on and came
// from in turn: a rebase may have left one that is broken too. A landing's among
// them is given up as well, whole or not, and so named (sunk), as is a person's
// lost one, where it is known on what it was made (madeOn); an error
// where that of a lost one isn't known.
func (m *historyMend) broughtIn(kept map[string]bool, given []string) (map[string]bool, error) {
	last, err := m.lastLeft()
	if err != nil {
		return nil, err
	}
	brought, next := map[string]bool{}, slices.Concat(last, m.lastLogged())
	for _, x := range given {
		from, err := m.cameFrom(x, given)
		if err != nil {
			return nil, err
		}
		next = slices.Concat(next, m.commits[x].parents, from)
	}
	for len(next) > 0 {
		id := next[0]
		next = next[1:]
		if id == "" || kept[id] || brought[id] || slices.Contains(given, id) {
			continue
		}
		brought[id] = true
		m.sinkSave(id)
		if c, there := m.commits[id]; there {
			from, err := m.cameFrom(id, given)
			if err != nil {
				return nil, err
			}
			next = slices.Concat(next, c.parents, from)
		} else if i := slices.IndexFunc(m.landings, func(l SavedLanding) bool { return l.Made == id && l.Head != "" }); i >= 0 {
			next = append(next, m.landings[i].Head)
		} else if on := m.madeOn(id); on != "" {
			m.sunk = append(m.sunk, id)
			next = append(next, on)
		} else {
			return nil, fmt.Errorf("the commit %s, on which one that would be given up stands, is lost, so what it stood on can't be told", id)
		}
	}
	return brought, nil
}

// sinkSave: a landing's commit id is given up with the ones on it (sunk). Not
// where the way didn't start at the note's and another ref has it still: it may
// be that branch's.
func (m *historyMend) sinkSave(id string) {
	if m.made(id) && (m.landed || !m.onRefs()[id]) {
		m.sunk = append(m.sunk, id)
	}
}

// madeOn: what the lost commit id was made on by hand, by the last line of the
// branch's log to it, where that is whole; without such a line, where the branch
// was last known to be before (placeBefore). "": not known, or id isn't known
// to be lost.
func (m *historyMend) madeOn(id string) string {
	if lost, err := m.lost(Result{}, id); err != nil || len(lost) == 0 {
		return ""
	}
	line, there := m.lineTo(id)
	switch {
	case there && line.says([]string{"commit:"}):
		return m.wholeFrom(line)
	case !there:
		return m.placeBefore(id, m.prior(id))
	}
	return ""
}

// asSaved: an error where a commit that was only taken for the last landing's,
// whose line isn't closed (guess, passed), would be given up or left behind,
// is whole by itself, and changes anything but what that landing noted, or
// those since to: it may be someone else's. One given up may also change
// nothing since to: the landing undid the ones before. Compared with to, it
// must hold one of that landing's files as noted, as any commit of it does.
func (m *historyMend) asSaved(to string, kept map[string]bool, given []string) error {
	for _, id := range []string{m.guess, m.passed} {
		if id == "" || kept[id] && !slices.Contains(given, id) {
			continue
		}
		if whole, broken := m.alone(id); broken || whole &&
			(m.changesOnly(id, m.last()) || m.holdsOneOf(id, m.last()) &&
				(m.changesOnly(id, SavedLanding{Head: to, Files: m.filesSince(to)}) || slices.Contains(given, id) && m.sameFiles(id, to))) {
			continue
		}
		return errors.New("the commit " + id + " isn't broken itself, and not known to be as the last save made it")
	}
	return nil
}

// filesSince: the files of the landings since the branch was at to, each as
// noted last; none where no landing found it there.
func (m *historyMend) filesSince(to string) map[string]*[2]int64 {
	files := map[string]*[2]int64{}
	for i, l := range slices.Backward(m.landings) {
		if l.Made == "" && i < len(m.landings)-1 { // nothing of it is in a commit
			continue
		}
		for path, noted := range l.Files {
			if _, later := files[path]; !later {
				files[path] = noted
			}
		}
		if l.Head == to {
			return files
		}
	}
	return nil
}
