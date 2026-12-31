// A whole history whose branch's log names a newer commit (MendHistory): git
// writes that log's line before the branch's file and syncs neither, so a cut,
// or a git killed between the two, leaves the older file. A reset by hand whose
// line is lost leaves the same, so the branch stays, and Zonewiki's log names
// the commits.

package gitrepo

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
)

// offBranchsLog names what the log of the branch, whose history is whole, leads
// to and the branch hasn't got, by the last commit in it that isn't lost: the
// lost ones mendLogs names. "": there is nothing, or only a save's, whose texts
// are committed anew.
func (m *historyMend) offBranchsLog() string {
	m.ref, m.id = HeadID(m.path())
	if m.ref == "" || m.id == "" {
		return ""
	}
	b, err := os.ReadFile(m.path("logs", m.ref))
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	} else if err != nil {
		return fmt.Sprintf("whether the file of %s in %s is an older one can't be told, as its log can't be read (%v)", m.ref, m.Dir, err)
	}
	lines := m.toUnlost(logLines(string(b)))
	if len(lines) == 0 || lines[len(lines)-1].to == m.id {
		return ""
	}
	ahead, all := m.aheadOf(lines, "^"+m.id)
	if len(ahead) == 0 {
		return ""
	}
	return m.notForward(lines[len(lines)-1].to, ahead, all)
}

// toUnlost: a log's lines up to the last whose commit isn't lost.
func (m *historyMend) toUnlost(lines []logLine) []logLine {
	for len(lines) > 0 {
		if lost, err := m.lost(Result{}, lines[len(lines)-1].to); err != nil || len(lost) == 0 {
			break
		}
		lines = lines[:len(lines)-1]
	}
	return lines
}

// offHeadsLog names what HEAD's log leads to, by the last commit in it that
// isn't lost, and no ref has, but for a landing's and those said names: the
// branch's own log may have lost the line. The stash doesn't count: a pop or a
// drop takes it away. "": there is nothing, or the branch's own log shows that
// it was taken back from there (leftByHand). Asks git
// only where that log doesn't end at HEAD's commit; a repair's own line in it
// is passed over.
func (m *historyMend) offHeadsLog(said string) string {
	b, err := os.ReadFile(m.path("logs", "HEAD"))
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	} else if err != nil {
		return fmt.Sprintf("whether a commit in %s is on no branch can't be told, as HEAD's log can't be read (%v)", m.Dir, err)
	}
	_, m.id = HeadID(m.path())
	lines := m.toUnlost(slices.DeleteFunc(logLines(string(b)), func(l logLine) bool { return l.words == wentBack }))
	if len(lines) == 0 || lines[len(lines)-1].to == m.id || m.leftByHand(lines) {
		return ""
	}
	off, all := m.aheadOf(lines, "--not", "--exclude=refs/stash", "--all")
	off = slices.DeleteFunc(off, func(id string) bool { return strings.Contains(said, id) })
	if len(off) == 0 {
		return ""
	}
	are, more := "are", ""
	if !all {
		are, more = "may be", "; git couldn't tell what they stand on, or whether a branch has them"
	}
	if len(m.landings) > 0 && !m.last().Closed && m.last().Made == "" {
		more += "; one may be the last save's own, whose texts are committed anew"
	}
	return fmt.Sprintf("HEAD's log in %s leads to commits that %s on no branch or other ref, but maybe the stash: %s%s%s",
		m.Dir, are, newest(off), more, m.bringsIn(lines[len(lines)-1].to))
}

// leftByHand: whether the branch's log, which ends at its commit, says that the
// branch left the last commit of lines, HEAD's log, as often as those came to
// it: a reset whose line somebody took out of HEAD's log (git reflog delete). A
// repair's own line isn't one, nor one without words (git update-ref, by which
// no person says that they gave the commit up: a reset, a rebase, a branch -f
// have words), and a log that can't be read says nothing.
func (m *historyMend) leftByHand(lines []logLine) bool {
	ref, id := HeadID(m.path())
	b, err := os.ReadFile(m.path("logs", ref))
	branch := logLines(string(b))
	if ref == "" || err != nil || len(branch) == 0 || branch[len(branch)-1].to != id {
		return false
	}
	end, came, left := lines[len(lines)-1].to, 0, 0
	for _, l := range lines {
		if l.to == end && l.from != end {
			came++
		}
	}
	for _, l := range branch {
		if l.from == end && l.to != end && l.words != wentBack && l.words != "" {
			left++
		}
	}
	return left > 0 && left >= came
}

// bringsIn: what helps with commits named up to end: its merge, but not where
// it isn't whole, as that would bring the loss into a whole history.
func (m *historyMend) bringsIn(end string) string {
	if !m.isWhole(end) {
		return fmt.Sprintf("; don't merge %s: it or what it stands on isn't whole, or that can't be told; if they weren't taken back by hand, "+
			"their changes may still be in the files: commit them again", end)
	}
	return fmt.Sprintf("; if they weren't taken back by hand, git -C %s merge %s brings them in", quoted(m.Dir), end)
}

// notForward: the words for the commits ahead, up to end, that the branch
// hasn't got. Beside a lock the next start looks again.
func (m *historyMend) notForward(end string, ahead []string, all bool) string {
	help := ", and some may stand on what is lost"
	if all {
		help = m.bringsIn(end)
	}
	if m.undone = m.undone || m.unlocked() != nil; m.undone {
		help += notCommitted
	}
	return fmt.Sprintf("the log of %s in %s leads to commits that the branch, at %s, hasn't got: %s; it was left as it is, as Zonewiki never moves a branch forward%s",
		m.ref, m.Dir, m.id, newest(ahead), help)
}

// aheadOf: the commits, but for the landings', that the last of lines, of a
// log, leads to and what without names (rev-list's arguments: ^ and the
// branch's id, or --not --all, every ref) hasn't got, the newest first. Not
// all: git can't tell, as where that stands on a lost one; then those that the
// lines since the branch was last at its commit name and that aren't lost
// themselves.
func (m *historyMend) aheadOf(lines []logLine, without ...string) (ids []string, all bool) {
	listed := m.ask(append([]string{"rev-list", lines[len(lines)-1].to}, without...)...)
	if listed.Code == 0 {
		return slices.DeleteFunc(strings.Fields(listed.Stdout), m.made), true
	}
	for _, l := range slices.Backward(lines) {
		if l.to == m.id {
			break
		}
		if !slices.Contains(ids, l.to) {
			ids = append(ids, l.to)
		}
	}
	if lost, err := m.lost(Result{}, ids...); err == nil { // else each is named
		ids = slices.DeleteFunc(ids, func(id string) bool { return slices.Contains(lost, id) })
	}
	return slices.DeleteFunc(ids, m.made), false
}

// namedAtMost: how many commits a line of Zonewiki's log names where there may
// be thousands: every amend and rebase leaves some.
const namedAtMost = 50

// newest: ids, the newest first, for Zonewiki's log.
func newest(ids []string) string {
	if more := len(ids) - namedAtMost; more > 0 {
		return fmt.Sprintf("%s and %d more", strings.Join(ids[:namedAtMost], " "), more)
	}
	return strings.Join(ids, " ")
}
