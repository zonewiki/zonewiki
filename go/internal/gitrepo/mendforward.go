// A whole history whose branch's log names a newer commit (MendHistory): git
// writes that log's line before the branch's file and syncs neither, so a cut,
// or a git killed between the two, leaves the older file. The branch goes
// forward to that commit where its file is shown to be the older one; a reset
// by hand whose line is lost leaves the same ids, and only the times tell them
// apart. Else the branch stays, and Zonewiki's log names the commits.

package gitrepo

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"
)

// goForward puts the branch, whose history is whole, forward to the person's
// commit its log ends at (mayGoForward), or names what the log leads to and
// the branch hasn't got, by the last commit in it that isn't lost: the lost ones
// mendLogs names. "": there is nothing, or only a save's, whose texts are
// committed anew.
func (m *historyMend) goForward() (moved bool, said string) {
	m.ref, m.id = HeadID(m.path())
	if m.ref == "" || m.id == "" {
		return false, ""
	}
	log := m.path("logs", m.ref)
	b, err := os.ReadFile(log)
	if errors.Is(err, fs.ErrNotExist) {
		return false, ""
	} else if err != nil {
		return false, fmt.Sprintf("whether the file of %s in %s is an older one can't be told, as its log can't be read (%v)", m.ref, m.Dir, err)
	}
	lines := m.toUnlost(logLines(string(b)))
	if len(lines) == 0 || lines[len(lines)-1].to == m.id {
		return false, ""
	}
	end := lines[len(lines)-1]
	ahead, all := m.aheadOf(lines, "^"+m.id)
	if len(ahead) == 0 {
		return false, ""
	}
	why := m.mayGoForward(end)
	if why == nil {
		went := fmt.Sprintf("a power cut, or a git killed, left an older file of %s in %s: it went forward from %s to %s, the commit made by hand at which its log ends; "+
			"the files are as they were", m.ref, m.Dir, m.id, end.to)
		m.forward = true
		if said, why = m.moveBranch(end.to, went, "", "of the commit before"); why == nil {
			return true, said
		}
		m.undone = true
	}
	return false, m.notForward(end.to, ahead, all, why)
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
// drop takes it away. "": there is nothing. Asks git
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
	if len(lines) == 0 || lines[len(lines)-1].to == m.id {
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
// hasn't got and why it stays. Beside a lock, as a stop in setBranch leaves
// too, the next start looks again.
func (m *historyMend) notForward(end string, ahead []string, all bool, why error) string {
	help := ", and some may stand on what is lost"
	if all {
		help = m.bringsIn(end)
	}
	if m.undone = m.undone || m.unlocked() != nil; m.undone {
		help += notCommitted
	}
	return fmt.Sprintf("the log of %s in %s leads to commits that the branch, at %s, hasn't got: %s; it was left as it is (%v)%s",
		m.ref, m.Dir, m.id, newest(ahead), why, help)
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

// mayGoForward: an error unless the branch's file is shown to be from before
// the commit of end, the last line of its log: nothing follows it, not even a
// lost commit's line, and it is whole and says that
// a commit was made or amended by hand at the branch's id; the commit is whole,
// and lies loose, so that its file has the time it was made; the branch's own
// file is from an earlier second than both; and nothing speaks for a reset
// since: no save that found the branch elsewhere, no ORIG_HEAD, and no line of
// HEAD's log. Nor while a merge or the like is under way: the index holds it.
// A clock set back between the commit and a reset whose lines are all lost
// isn't seen.
func (m *historyMend) mayGoForward(end logLine) error {
	underWay := noneThere(func(name string) string { return m.path(name) }, "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD")
	if err := errors.Join(m.mendable(), m.readBranch(), underWay); err != nil {
		return err
	}
	at, whole := m.looseCommit(end.to)
	switch {
	case m.made(end.to):
		return errors.New("the last one is a save's, whose texts are committed anew")
	case !end.says(aloneWords) || m.wholeFrom(end) != m.id || !m.logEndsIn(end):
		return errors.New("its last line isn't whole, or isn't of a commit made by hand on the branch's")
	case !whole || !m.isWhole(end.to):
		return errors.New("the last one isn't whole, or not a loose object, or that can't be told")
	case m.written.IsZero() || m.written.Unix() >= min(end.at, at.Unix()):
		return errors.New("the branch's file isn't known to be older than the last one")
	case slices.ContainsFunc(m.landings, func(l SavedLanding) bool { return l.At >= end.at && l.Head != end.to }):
		return errors.New("a save since then, or in its second, didn't find the branch there")
	case m.maybeReset(end.to):
		return errors.New("a reset may have taken the branch back from it, by ORIG_HEAD or HEAD's log")
	}
	return nil
}

// looseCommit: when the loose object of the commit id was written, and whether
// it is there and whole.
func (m *historyMend) looseCommit(id string) (at time.Time, whole bool) {
	st, err := os.Lstat(m.loose(id))
	if err != nil {
		return at, false
	}
	b, err := os.ReadFile(m.loose(id))
	if err != nil {
		return at, false
	}
	_, whole = readObject(id, b)
	return st.ModTime(), whole
}

// maybeReset: whether ORIG_HEAD, where a reset leaves the commit it took the
// branch from, is id, or HEAD's log, from where it first names id on, has
// anything but switches and commits, or goes to where the branch is now; also
// where one of them is there and can't be read, or ORIG_HEAD is torn.
func (m *historyMend) maybeReset(id string) bool {
	b, err := os.ReadFile(m.path("ORIG_HEAD"))
	if orig := strings.TrimSpace(string(b)); err == nil && (orig == id || !fullIDRe.MatchString(orig)) || err != nil && !errors.Is(err, fs.ErrNotExist) {
		return true
	}
	b, err = os.ReadFile(m.path("logs", "HEAD"))
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	lines := logLines(string(b))
	first := slices.IndexFunc(lines, func(l logLine) bool { return l.to == id || strings.HasSuffix(id, l.from) })
	if first >= 0 && lines[first].to == id {
		first++
	}
	return first >= 0 && slices.ContainsFunc(lines[first:], func(l logLine) bool {
		return l.to == m.id || !l.says([]string{"checkout:", "commit:"})
	})
}
