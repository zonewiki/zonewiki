// The logs of HEAD and its branch after a power cut (MendHistory's last
// step): a line in them that names a commit which is lost, or stands on a
// lost object, makes git's own packing fail (repack, prune, gc) for good.

package gitrepo

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"zonewiki/internal/atomicfile"
)

// logTail: how much of a log's end is read for its last line.
const logTail = 64 << 10

// mendLogs takes out of the logs of HEAD and its branch, by git, the lines
// whose commits aren't whole, and names these for Zonewiki's log, "" where
// it took none out. Only once the branch is on disk: the way back reads the
// log. What it couldn't do leaves the repair undone.
func (m *historyMend) mendLogs() string {
	if m.plainLayout() != nil || !m.logsAhead() {
		return ""
	}
	left := func(why any) string {
		m.undone = true
		return fmt.Sprintf("the logs of HEAD and %s in %s may name lost commits still, so packing there may fail (%v)", m.ref, m.Dir, why)
	}
	if err := atomicfile.SyncFiles(m.path(), m.path(m.ref)); err != nil {
		return left(err)
	}
	named := m.logged()
	expire := []string{"reflog", "expire", "--stale-fix", "--expire=never", "--expire-unreachable=never"}
	for _, name := range []string{"HEAD", m.ref} {
		if _, err := os.Lstat(m.path("logs", name)); err == nil { // git fails for one that isn't there
			expire = append(expire, name)
		}
	}
	git := *m // without the index, which may be damaged still: git would die of it
	git.Env = append(slices.Clip(m.Env), "GIT_INDEX_FILE="+m.path("zonewiki-noindex"))
	if res := git.ask(expire...); res.Code != 0 {
		return left("git reflog expire: " + strings.TrimSpace(res.Stderr))
	}
	kept := m.logged()
	_, head := HeadID(m.path())
	gone := slices.DeleteFunc(named, func(id string) bool { return id == head || slices.Contains(kept, id) })
	if len(gone) == 0 {
		return ""
	}
	return fmt.Sprintf("out of the logs of HEAD and %s in %s, lost or standing on what is lost: %s", m.ref, m.Dir, strings.Join(gone, " "))
}

// logs: the bytes of the logs of HEAD and its branch, none of one that isn't there.
func (m *historyMend) logs() (logs []string) {
	for _, name := range []string{"HEAD", m.ref} {
		b, _ := os.ReadFile(m.path("logs", name))
		logs = append(logs, string(b))
	}
	return logs
}

// logsAhead: whether a log may name commits a cut took: its last whole line
// isn't of the commit the branch is at (that is older, or was put back over
// a torn file), or one says that a repair went back, which mendLogs takes
// out: a start stopped between the two, too.
func (m *historyMend) logsAhead() bool {
	_, head := HeadID(m.path())
	return head != "" && slices.ContainsFunc(m.logs(), func(log string) bool {
		lines := logLineRe.FindAllString(log[max(0, len(log)-logTail):], -1)
		if len(lines) == 0 {
			return false
		}
		sets := logSetRe.FindAllStringSubmatch(lines[len(lines)-1], -1)
		return sets[len(sets)-1][1] != head || strings.Contains(log, wentBack)
	})
}

// logged: the ids the logs' lines set, each once.
func (m *historyMend) logged() (ids []string) {
	seen := map[string]bool{}
	for _, set := range logSetRe.FindAllStringSubmatch(strings.Join(m.logs(), ""), -1) {
		if !seen[set[1]] {
			seen[set[1]] = true
			ids = append(ids, set[1])
		}
	}
	return ids
}
