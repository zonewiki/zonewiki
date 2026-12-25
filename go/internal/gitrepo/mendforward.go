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
	lines := logLines(string(b))
	for len(lines) > 0 {
		if lost, err := m.lost(Result{}, lines[len(lines)-1].to); err != nil || len(lost) == 0 {
			break
		}
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 || lines[len(lines)-1].to == m.id {
		return false, ""
	}
	end := lines[len(lines)-1]
	ahead := m.aheadOf(end.to)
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
	return false, fmt.Sprintf("the log of %s in %s leads to commits that the branch, at %s, hasn't got: %s; it was left as it is (%v); "+
		"if they weren't taken back by hand, git -C %s merge %s brings them in",
		m.ref, m.Dir, m.id, strings.Join(ahead, " "), why, quoted(m.Dir), end.to)
}

// aheadOf: the commits, but for the landings', that the branch would get with
// the commit id; where git can't tell, id alone.
func (m *historyMend) aheadOf(id string) []string {
	ids := []string{id}
	if listed := m.ask("rev-list", id, "^"+m.id); listed.Code == 0 {
		ids = strings.Fields(listed.Stdout)
	}
	return slices.DeleteFunc(ids, m.made)
}

// mayGoForward: an error unless the branch's file is shown to be from before
// the commit of end, the last line of its log: nothing follows it, not even a
// lost commit's line, and it is whole and says that
// a commit was made or amended by hand at the branch's id; the commit is whole,
// and lies loose, so that its file has the time it was made; the branch's own
// file is from an earlier second than both; and nothing speaks for a reset
// since: no save that found the branch elsewhere, no ORIG_HEAD, and no line of
// HEAD's log. A clock set back between the commit and a reset whose lines are
// all lost isn't seen.
func (m *historyMend) mayGoForward(end logLine) error {
	if err := errors.Join(m.mendable(), m.readBranch()); err != nil {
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
// branch from, is id, or HEAD's log goes on from id by anything but a switch or
// a commit on it; also where one of them is there and can't be read, or
// ORIG_HEAD is torn.
func (m *historyMend) maybeReset(id string) bool {
	b, err := os.ReadFile(m.path("ORIG_HEAD"))
	if orig := strings.TrimSpace(string(b)); err == nil && (orig == id || !fullIDRe.MatchString(orig)) || err != nil && !errors.Is(err, fs.ErrNotExist) {
		return true
	}
	b, err = os.ReadFile(m.path("logs", "HEAD"))
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	return slices.ContainsFunc(logLines(string(b)), func(l logLine) bool {
		return strings.HasSuffix(id, l.from) && !l.says([]string{"checkout:", "commit:"})
	})
}
