// The logs of HEAD and its branch after a power cut (MendHistory's last
// step): a line in them that names a commit which is lost, or stands on a
// lost object, makes git's own packing fail (repack, prune, gc) for good.

package gitrepo

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/atomicfile"
)

// logLine: a line of a log: the ids it took the branch from (of a
// SHA-256 one its end) and to, when, and
// what git says of it.
type logLine struct {
	from, to string
	at       int64
	words    string
}

// logLineRe finds one also behind the zeros or the part of a line that an
// earlier cut left, whose ids it passes over, and one cut only in its words.
// Ids in the words, as a person wrote them, are none of the log's: git puts
// no tab in there, so one behind them says that a line begins in between.
// idsRe: the ids of a line that a cut left less of, the second maybe cut.
var (
	logLineRe = regexp.MustCompile(`[^\t\n]*([0-9a-f]{40}) ([0-9a-f]{40,64}) [^\t\n]*> (\d+) [+-]\d{4}(?:\t([^\t\n]*))?(?:\n|$)`)
	idsRe     = regexp.MustCompile(`([0-9a-f]{40}) ([0-9a-f]{0,64})`)
)

// logLines: the lines of a log.
func logLines(log string) (lines []logLine) {
	for _, l := range logLineRe.FindAllStringSubmatch(log, -1) {
		at, _ := strconv.ParseInt(l[3], 10, 64)
		lines = append(lines, logLine{l[1], l[2], at, l[4]})
	}
	return lines
}

// notCommitted: what logs left unmended mean for a reader of Zonewiki's log.
const notCommitted = "; what was saved there before the power cut and has no commit isn't committed by this start: the next one looks again"

// logTail: how much of a log's end is read for its last line.
const logTail = 64 << 10

// mendLogs takes out of the logs of HEAD and its branch, by git, the lines
// whose commits aren't whole and what a cut left of a last one, and names
// these for Zonewiki's log, "" where it took none out. Only once the branch is on disk: the way back reads the
// log. They are on disk when it returns, before anything of the start commits.
// What it couldn't do leaves the repair undone, and so what was saved there
// without its commit at this start, which its words say (notCommitted).
func (m *historyMend) mendLogs() string {
	if m.mendable() != nil || !m.logsAhead() {
		return ""
	}
	left := func(why any) string {
		m.undone = true
		return fmt.Sprintf("the logs of HEAD and %s in %s may name lost commits still, so packing there may fail (%v)%s", m.ref, m.Dir, why, notCommitted)
	}
	if err := atomicfile.SyncFiles(m.path(), m.path(m.ref)); err != nil {
		return left(err)
	}
	named, cut := m.logged()
	expire := []string{"reflog", "expire", "--stale-fix", "--expire=never", "--expire-unreachable=never"}
	for _, name := range []string{"HEAD", m.ref} {
		if _, err := os.Lstat(m.path("logs", name)); err == nil { // git fails for one that isn't there
			expire = append(expire, name)
		}
	}
	git := *m // without the index, which may be damaged still: git would die of it
	git.Env = append(slices.Clip(m.Env), "GIT_INDEX_FILE="+m.path("zonewiki-noindex"))
	res := git.ask(expire...)
	// git syncs neither log it writes anew, nor the rename: until this sync a
	// second cut can take lines that were safe, or bring back those taken out.
	// Also where git failed, as it may have written the first.
	unsynced := atomicfile.SyncFiles(m.path(), m.path("logs", "HEAD"), m.path("logs", m.ref))
	if res.Code != 0 {
		return left(errors.Join(errors.New("git reflog expire: "+strings.TrimSpace(res.Stderr)), unsynced))
	}
	kept, _ := m.logged()
	_, head := HeadID(m.path())
	gone := slices.DeleteFunc(named, func(id string) bool { return id == head || slices.Contains(kept, id) })
	cut = slices.DeleteFunc(cut, func(id string) bool {
		return strings.HasPrefix(head, id) || slices.Contains(kept, id) || slices.Contains(gone, id)
	})
	said := ""
	if len(gone) > 0 {
		said += ", lost or standing on what is lost: " + strings.Join(gone, " ")
	}
	if len(cut) > 0 { // maybe all that told of a whole commit
		said += ", in a last line cut short: " + strings.Join(cut, " ")
	}
	if said != "" {
		said = fmt.Sprintf("out of the logs of HEAD and %s in %s%s", m.ref, m.Dir, said)
	}
	if unsynced != nil {
		m.undone = true
		said = strings.TrimPrefix(fmt.Sprintf("%s; the logs of HEAD and %s in %s, written anew, are not known to be on disk (%v)%s", said, m.ref, m.Dir, unsynced, notCommitted), "; ")
	}
	return said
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
// out: a start stopped between the two, too. So does a last line cut short,
// which git would go on in with the next commit's: a line of the lost one.
func (m *historyMend) logsAhead() bool {
	_, head := HeadID(m.path())
	return head != "" && slices.ContainsFunc(m.logs(), func(log string) bool {
		if log != "" && !strings.HasSuffix(log, "\n") {
			return true
		}
		lines := logLines(log[max(0, len(log)-logTail):])
		return len(lines) > 0 && (lines[len(lines)-1].to != head || strings.Contains(log, wentBack))
	})
}

// logged: the ids the logs' whole lines set, and those, maybe cut themselves,
// in what a cut left of a last one, which git takes out even where its commit
// is whole. Each once.
func (m *historyMend) logged() (ids, cut []string) {
	seen := map[string]bool{}
	for _, log := range m.logs() {
		end := strings.LastIndex(log, "\n") + 1
		for _, line := range logLines(log[:end]) {
			if !seen[line.to] {
				seen[line.to] = true
				ids = append(ids, line.to)
			}
		}
		for _, line := range idsRe.FindAllStringSubmatch(log[end:], -1) {
			if !slices.Contains(cut, line[2]) {
				cut = append(cut, line[2])
			}
		}
	}
	return ids, cut
}
