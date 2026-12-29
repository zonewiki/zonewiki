package store

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/storage"
)

// commitSavedStart: a start as far as CommitSaved, its log.
func (m *mendStart) commitSavedStart() string {
	m.t.Helper()
	return finishStderr(m.t, func() {
		m.mendHistories(time.Minute)
		if err := m.DropSequences(); err != nil {
			m.t.Error(err)
		}
		m.CommitSaved()
	})
}

// commitSavedLose: the store's commits after base torn, as a power cut
// leaves them.
func (m *mendStart) commitSavedLose(key, base string) {
	m.t.Helper()
	for _, id := range strings.Fields(storeGit(m.t, m.Store, key, "rev-list", base+"..HEAD")) {
		m.write(m.path(key, "objects/"+id[:2]+"/"+id[2:]), "")
	}
}

// commitSavedEntries: the store's commits after base, the oldest first,
// each its author, subject and files, and its status.
func (m *mendStart) commitSavedEntries(key, base string) (entries, status string) {
	m.t.Helper()
	log := storeGit(m.t, m.Store, key, "log", "--reverse", "--no-renames", "--name-status", "--format=[%an: %s]", base+"..HEAD")
	return strings.Join(strings.Fields(log), " "), strings.Join(strings.Fields(storeGit(m.t, m.Store, key, "status", "--porcelain", "-uall")), " ")
}

func (m *mendStart) commitSavedLand(writes ...storage.Write) {
	m.t.Helper()
	if _, err := m.LandWrites(m.t.Context(), Landing{User: "alice", Message: "Save", AsksNoRoom: true, Writes: writes}); err != nil {
		m.t.Fatal(err)
	}
}

// commitSavedNoted: the store has its saved note.
func (m *mendStart) commitSavedNoted(key string) bool {
	_, err := os.Lstat(m.path(key, "zonewiki-saved"))
	return err == nil
}

const commitSavedSays = "[Zonewiki: Repaired after a power cut]"

// What the lost commits saved is committed in one entry of Zonewiki's, as
// far as it lies as the note says; what is no one's save, or was changed
// since, stays uncommitted. The next start finds nothing to do.
func TestCommitSavedCommitsWhatTheNoteNames(t *testing.T) {
	hand := func(m *mendStart, rel, text string) { finishFirstPut(m.t, m.repoOf("dev"), "dev/"+rel, text) }
	draft := func(m *mendStart, rel, text string) {
		if _, err := m.LandWrites(m.t.Context(), Landing{User: "alice", Message: "x", AsksNoRoom: true, Draft: true, Writes: []storage.Write{routedText("dev/"+rel, text)}}); err != nil {
			m.t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		do            func(m *mendStart)
		entry, status string
	}{
		"a page saved again": {func(*mendStart) {}, "M p.md", ""},
		"a new page saved twice": {func(m *mendStart) {
			m.commitSavedLand(routedText("dev/a.md", "1\n"))
			m.commitSavedLand(routedText("dev/a.md", "two\n"))
		}, "A a.md M p.md", ""},
		"a second save cut half way": {func(m *mendStart) {
			m.commitSavedLand(routedText("dev/a.md", "1\n"))
			path := filepath.Join(m.Cfg.Data, "dev", "a.md")
			was, err := os.Stat(path)
			if err != nil {
				m.t.Fatal(err)
			}
			m.commitSavedLand(routedText("dev/a.md", "two\n"))
			hand(m, "a.md", "1\n")
			if err := os.Chtimes(path, was.ModTime(), was.ModTime()); err != nil {
				m.t.Fatal(err)
			}
		}, "A a.md M p.md", ""},
		"saved, then removed": {func(m *mendStart) { m.commitSavedLand(storage.Write{Rel: "dev/p.md"}) }, "D p.md", ""},
		"a new page saved, then removed": {func(m *mendStart) {
			m.commitSavedLand(routedText("dev/a.md", "1\n"))
			m.commitSavedLand(storage.Write{Rel: "dev/a.md"})
		}, "M p.md", ""},
		"a page renamed": {func(m *mendStart) { m.commitSavedLand(storage.Write{Rel: "dev/r.md", From: "dev/p.md"}) }, "D p.md A r.md", ""},
		"a draft":        {func(m *mendStart) { draft(m, "a.md", "draft\n") }, "M p.md", "?? a.md"},
		"a draft typed over a saved page": {func(m *mendStart) {
			m.commitSavedLand(routedText("dev/a.md", "1\n"))
			draft(m, "p.md", "typed\n")
		}, "A a.md", "M p.md"},
		"a save that failed": {func(m *mendStart) {
			m.Steps = func(step Step, _ Landing) error {
				if step == StepCommit {
					return errors.New("the disk refuses")
				}
				return nil
			}
			if _, err := madeLand(m.t, m.Store, "dev/a.md", "1\n"); err == nil {
				m.t.Error("the save didn't fail")
			}
			m.Steps = nil
		}, "M p.md", "?? a.md"},
		"a person's file, staged": {func(m *mendStart) {
			hand(m, "h.md", "by hand\n")
			storeGit(m.t, m.Store, "dev", "add", "h.md")
		}, "M p.md", "?? h.md"},
		"a saved page changed by hand": {func(m *mendStart) {
			m.commitSavedLand(routedText("dev/a.md", "1\n"))
			hand(m, "p.md", "by hand\n")
		}, "A a.md", "M p.md"},
		"a saved page removed by hand": {func(m *mendStart) {
			m.commitSavedLand(routedText("dev/a.md", "1\n"))
			if err := os.Remove(filepath.Join(m.Cfg.Data, "dev", "p.md")); err != nil {
				m.t.Fatal(err)
			}
		}, "A a.md", "D p.md"},
		"a folder swapped for a link by hand": {func(m *mendStart) {
			m.commitSavedLand(routedText("dev/sub/a.md", "1\n"))
			m.made["dev"][0] = m.head("dev")
			m.commitSavedLand(routedText("dev/sub/a.md", "two\n"), routedText("dev/p.md", "two\n"))
			sub, away := filepath.Join(m.Cfg.Data, "dev", "sub"), filepath.Join(m.t.TempDir(), "sub")
			if err := errors.Join(os.Rename(sub, away), os.Symlink(away, sub)); err != nil {
				m.t.Fatal(err)
			}
		}, "M p.md", "D sub/a.md ?? sub"},
		"a file .gitignore names": {func(m *mendStart) {
			m.commitSavedLand(routedText("dev/l.md", "1\n"))
			hand(m, ".gitignore", "l.md\n")
		}, "M p.md", "M .gitignore"},
		"a tracked file in a folder .gitignore names": {func(m *mendStart) {
			m.commitSavedLand(routedText("dev/sub/a.md", "1\n"))
			m.made["dev"][0] = m.head("dev")
			hand(m, ".gitignore", "sub/\n")
			m.commitSavedLand(routedText("dev/sub/a.md", "two\n"), routedText("dev/sub/n.md", "1\n"))
		}, "M sub/a.md", "M .gitignore"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMendStart(t)
			c.do(m)
			m.commitSavedLose("dev", m.made["dev"][0])
			told := 0
			m.Committed = func(c Commit) {
				if c.Tells {
					told++
				}
			}
			log := m.commitSavedStart()
			entry, status := m.commitSavedEntries("dev", m.made["dev"][0])
			if entry != commitSavedSays+" "+c.entry || status != c.status || told != 0 {
				t.Errorf("committed %q, want %q; left %q, want %q; %d told; log %s", entry, c.entry, status, c.status, told, log)
			}
			if m.whole() != "[dev plans]" || m.commitSavedNoted("dev") || m.commitSavedNoted("plans") {
				t.Errorf("the mark names %s; the notes there: %v, %v", m.whole(), m.commitSavedNoted("dev"), m.commitSavedNoted("plans"))
			}
			if m.head("plans") != m.made["plans"][1] {
				t.Errorf("plans, which is whole, went to %s", m.head("plans"))
			}
			at := m.head("dev")
			if log := m.commitSavedStart(); log != "" || m.head("dev") != at {
				t.Errorf("the next start: dev from %s to %s, log %s", at, m.head("dev"), log)
			}
		})
	}
}

// A lock of a log, as a cut during git reflog expire leaves it beside a log
// that ends in a cut line, goes once old, and the start commits what was
// saved; a young one stays, nothing is committed beside it, and both are said.
func TestCommitSavedBesideALogsLock(t *testing.T) {
	for _, log := range []string{"logs/HEAD", "logs/refs/heads/"} {
		for _, age := range []time.Duration{2 * time.Minute, 0} {
			m := newMendStart(t)
			if log != "logs/HEAD" {
				ref, _ := gitrepo.HeadID(m.path("dev", ""))
				log = "logs/" + ref
			}
			lock, at := m.path("dev", log+".lock"), time.Now().Add(-age)
			b, err := os.ReadFile(m.path("dev", log))
			if err != nil {
				t.Fatal(err)
			}
			m.write(m.path("dev", log), string(b[:len(b)-9]))
			m.write(lock, "")
			if err := os.Chtimes(lock, at, at); err != nil {
				t.Fatal(err)
			}
			m.commitSavedLose("dev", m.made["dev"][0])
			said := m.commitSavedStart()
			entries, status := m.commitSavedEntries("dev", m.made["dev"][0])
			_, err = os.Lstat(lock)
			if age > 0 {
				if entries != commitSavedSays+" M p.md" || status != "" || err == nil || !strings.Contains(said, "removed "+lock) {
					t.Errorf("%s.lock, old: %q, uncommitted %q, the lock %v, log %s", log, entries, status, err, said)
				}
			} else if entries != "" || status != "M p.md" || err != nil || !strings.Contains(said, "left "+lock) || !strings.Contains(said, "isn't committed by this start") {
				t.Errorf("%s.lock, young: %q, uncommitted %q, the lock %v, log %s", log, entries, status, err, said)
			}
		}
	}
}

// A history that is whole but older than the last saves gets their texts
// too, and the log names the commits it hasn't got, not those it has. A start whose stores the mark names reads no note.
func TestCommitSavedInAnOldHistory(t *testing.T) {
	m := newMendStart(t)
	m.commitSavedStart()
	m.commitSavedLand(routedText("dev/p.md", "kept\n"))
	base := m.head("dev")
	m.commitSavedLand(routedText("dev/a.md", "0\n"))
	left := m.head("dev")
	m.commitSavedLand(routedText("dev/a.md", "1\n"))
	left += " " + m.head("dev")
	storeGit(t, m.Store, "dev", "update-ref", "HEAD", base)
	storeGit(t, m.Store, "dev", "read-tree", "HEAD")
	if log := m.commitSavedStart(); log != "" || m.head("dev") != base || !m.commitSavedNoted("dev") {
		t.Errorf("an ordinary start: dev at %s, log %s", m.head("dev"), log)
	}
	if err := os.Remove(m.StatePath(bootedName)); err != nil {
		t.Fatal(err)
	}
	log := m.commitSavedStart()
	if entry, status := m.commitSavedEntries("dev", base); entry != commitSavedSays+" A a.md" || status != "" {
		t.Errorf("committed %q, left %q, log %s", entry, status, log)
	}
	if want := "commits of Zonewiki's in " + filepath.Join(m.Cfg.Data, "dev") + " are on no branch or other ref; commits given up: 2: " + left + ";"; !strings.Contains(log, want) || m.commitSavedNoted("dev") {
		t.Errorf("the log doesn't say %q, or the note is there: %s", want, log)
	}

	// Nothing to commit any more, only a commit taken off the branch. A broken
	// ref may have had it: the note stays till git can tell, and saves go on.
	m.commitSavedLand(routedText("dev/a.md", "off\n"))
	left = m.head("dev")
	storeGit(t, m.Store, "dev", "reset", "--hard", "HEAD~1")
	m.write(m.path("dev", "refs/heads/broken"), "")
	if err := os.Remove(m.StatePath(bootedName)); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		log = m.commitSavedStart()
		if strings.Contains(log, "given up") || !strings.Contains(log, "refs/heads/broken") || !m.commitSavedNoted("dev") || m.whole() != "[plans]" {
			t.Errorf("a broken ref: the note there %v, the mark names %s, log %s", m.commitSavedNoted("dev"), m.whole(), log)
		}
		m.commitSavedLand(routedText("dev/a.md", "since "+m.head("dev")+"\n"))
	}
	if err := os.Remove(m.path("dev", "refs/heads/broken")); err != nil {
		t.Fatal(err)
	}
	log = m.commitSavedStart()
	if !strings.Contains(log, "commits given up: 1: "+left+";") || m.commitSavedNoted("dev") || m.whole() != "[dev plans]" {
		t.Errorf("%s left: the note there %v, the mark names %s, log %s", left, m.commitSavedNoted("dev"), m.whole(), log)
	}
}

// A start killed at any step before the mark leaves the next to do it all
// again: the same one entry, all of .git on disk before the note goes.
func TestCommitSavedKilledAtEachStep(t *testing.T) {
	for _, at := range []Step{StepSync, StepCommit, StepTell, "synced"} {
		t.Run(string(at), func(t *testing.T) {
			plaintest.Alone(t)
			m := newMendStart(t)
			m.commitSavedLose("dev", m.made["dev"][0])
			killed, said := false, ""
			was, committed := atomicfile.SyncFile, m.Committed
			kill := func(now bool) {
				if now && !killed {
					killed = true
					panic("killed")
				}
			}
			m.Steps = func(step Step, l Landing) error {
				kill(step == at)
				return nil
			}
			if at == "synced" { // the commit made, .git not on disk
				m.Committed = func(Commit) {
					atomicfile.SyncFile = func(f *os.File) error {
						if f.Name() == m.path("dev", "config") {
							killed = true
							return errors.New("killed")
						}
						return was(f)
					}
				}
			}
			func() {
				defer func() { _ = recover() }()
				said = m.commitSavedStart()
			}()
			atomicfile.SyncFile, m.Steps, m.Committed = was, nil, committed
			if whole := m.whole(); !killed || strings.Contains(whole, "dev") || !m.commitSavedNoted("dev") {
				t.Fatalf("killed %v: the mark names %s, dev's note there %v", killed, whole, m.commitSavedNoted("dev"))
			}
			if strings.Contains(said, "are on no branch") {
				t.Errorf("commits are named before .git is on disk: %s", said)
			}
			var synced bool
			atomicfile.SyncFile = func(f *os.File) error {
				if f.Name() == m.path("dev", "config") {
					synced = m.commitSavedNoted("dev")
				}
				return was(f)
			}
			defer func() { atomicfile.SyncFile = was }()
			log := m.commitSavedStart()
			if entry, status := m.commitSavedEntries("dev", m.made["dev"][0]); entry != commitSavedSays+" M p.md" || status != "" {
				t.Errorf("the next start: %q, left %q, log %s", entry, status, log)
			}
			if m.whole() != "[dev plans]" || m.commitSavedNoted("dev") || !synced {
				t.Errorf("the next start: the mark names %s, the note there %v, .git on disk before it went %v", m.whole(), m.commitSavedNoted("dev"), synced)
			}
		})
	}
}

// Where it can't be told what a store has uncommitted, or which changes are
// open, nothing is committed there: it is said, and the store looked at
// again by the next start. The others go on.
func TestCommitSavedLeavesWhatItCantTell(t *testing.T) {
	fails := func(asked string) func(m *mendStart) func() { // dev's git, asked this
		return func(m *mendStart) func() {
			git := filepath.Join(m.bin, "git")
			was, err := os.ReadFile(git)
			if err != nil {
				m.t.Fatal(err)
			}
			put := func(text string) {
				m.write(git, text)
				if err := os.Chmod(git, 0o755); err != nil {
					m.t.Fatal(err)
				}
			}
			put(strings.Replace(string(was), "case \"$*\" in ", "case \"$PWD $*\" in */dev*\\ "+asked+") exit 128;; ", 1))
			return func() { put(string(was)) }
		}
	}
	for name, do := range map[string]func(m *mendStart) (undo func()){
		"git doesn't say what isn't committed": fails("status\\ *"),
		"git doesn't say which commits it has": fails("rev-list\\ HEAD"),
		"a record not to be read": func(m *mendStart) func() {
			intent := m.StatePath(sequencesFolder, "x", "intent.json")
			if err := os.MkdirAll(filepath.Dir(intent), 0o700); err != nil {
				m.t.Fatal(err)
			}
			m.write(intent, "{")
			return func() { _ = os.RemoveAll(m.StatePath(sequencesFolder)) }
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMendStart(t)
			m.commitSavedLand(routedText("dev/sub/a.md", "1\n"))
			m.commitSavedLose("dev", m.made["dev"][0])
			undo := do(m)
			log := m.commitSavedStart()
			if m.head("dev") != m.made["dev"][0] || strings.Contains(m.whole(), "dev") || !m.commitSavedNoted("dev") || !strings.Contains(log, "may not all be committed") {
				t.Errorf("dev at %s, the mark names %s, log %s", m.head("dev"), m.whole(), log)
			}
			if m.whole() != "[plans]" {
				t.Errorf("the mark names %s, want plans, where nothing was lost", m.whole())
			}
			undo()
			log = m.commitSavedStart()
			if entry, status := m.commitSavedEntries("dev", m.made["dev"][0]); entry != commitSavedSays+" M p.md A sub/a.md" || status != "" || m.whole() != "[dev plans]" {
				t.Errorf("told again: %q, left %q, the mark names %s, log %s", entry, status, m.whole(), log)
			}
		})
	}
}

// commitSavedMove: plans/p.md moved to moved.md in the store to, with b.md
// beside it, stopped by stop.
func (m *mendStart) commitSavedMove(to string, stop func(step Step, l Landing) error) {
	m.t.Helper()
	l := Landing{User: "alice", Writes: []storage.Write{{Rel: "plans/p.md"}, routedText(to+"/moved.md", "# 1\n"), routedText(to+"/b.md", "b\n")},
		Expect: []storage.Expect{{Rel: "plans/p.md", At: sequenceIntentStamp(m.t, m.Store, "plans/p.md")}, {Rel: to + "/moved.md"}, {Rel: to + "/b.md"}}}
	m.Steps = stop
	_, _ = m.LandSequence(m.t.Context(), l, sequenceSays(SequenceMove))
	m.Steps = nil
}

// A move cut at each step, its commits lost: the start commits what lies
// there and takes nothing away, so the page is in one place at least.
func TestCommitSavedKeepsAMoveWhoseCommitsAreLost(t *testing.T) {
	killed := errors.New("killed")
	at := func(step Step, says string) func(Step, Landing) error {
		return func(s Step, l Landing) error {
			if s == step && strings.HasPrefix(string(l.Message), says) {
				return killed
			}
			return nil
		}
	}
	for name, c := range map[string]struct {
		stop       func(Step, Landing) error
		old, moved string
	}{
		"nothing placed":           {at(StepIntent, ""), "# 1\n", ""},
		"the first part landed":    {at(StepPart, "dev"), "# 1\n", "# 1\n"},
		"the second not committed": {at(StepWrite, "plans"), "", "# 1\n"},
		"the second landed":        {at(StepPart, "plans"), "", "# 1\n"},
		"done":                     {nil, "", "# 1\n"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMendStart(t)
			m.commitSavedMove("dev", c.stop)
			m.commitSavedLose("dev", m.made["dev"][0])
			m.commitSavedLose("plans", m.made["plans"][0])
			log := m.commitSavedStart()
			old, moved := sequenceFile(m.repoOf("plans"), "plans/p.md"), sequenceFile(m.repoOf("dev"), "dev/moved.md")
			if old != c.old || moved != c.moved {
				t.Errorf("the old place has %q, the new one %q; log %s", old, moved, log)
			}
			for _, key := range []string{"dev", "plans"} {
				if entries, status := m.commitSavedEntries(key, m.made[key][0]); status != "" {
					t.Errorf("%s: %q, left %q; log %s", key, entries, status, log)
				}
			}
			if m.whole() != "[dev plans]" {
				t.Errorf("the mark names %s; log %s", m.whole(), log)
			}
		})
	}
}

// Nothing is committed in a space being deleted for good, nor is it marked.
func TestCommitSavedLeavesASpaceBeingDeleted(t *testing.T) {
	m := newMendStart(t)
	if _, err := m.WriteSpaceIntent(SpaceIntent{User: "dana", Key: "dev", Direction: SpaceErase, Erase: &SpaceErased{}}); err != nil {
		t.Fatal(err)
	}
	m.commitSavedLose("dev", m.made["dev"][0])
	log := m.commitSavedStart()
	if m.head("dev") != m.made["dev"][0] || m.whole() != "[plans]" {
		t.Errorf("dev at %s, the mark names %s, log %s", m.head("dev"), m.whole(), log)
	}
}

// A store made after this start's check is none it checked: nothing is
// committed there and the mark doesn't name it, nor one that came back or
// left the wiki meanwhile.
func TestCommitSavedOnlyInTheStoresChecked(t *testing.T) {
	m := newMendStart(t)
	const late = "~/alice/journal"
	m.mendHistories(time.Minute)
	if _, err := madeLand(t, m.Store, late+"/p.md", "1\n"); err != nil {
		t.Fatal(err)
	}
	storeGit(t, m.Store, late, "update-ref", "HEAD", "HEAD~1")
	at := m.head(late)
	m.scanMu.Lock()
	m.checkAtNextStart("plans")
	m.scanMu.Unlock()
	m.CommitSaved()
	if m.head(late) != at || !m.commitSavedNoted(late) || m.whole() != "[dev]" {
		t.Errorf("%s from %s to %s, the mark names %s", late, at, m.head(late), m.whole())
	}
	m.mendHistories(time.Minute)
	m.repos.Lock()
	m.putKeysLocked(slices.DeleteFunc(slices.Clone(m.repos.keys), func(k storage.StoreKey) bool { return k == "dev" }))
	m.repos.Unlock()
	m.CommitSaved()
	if whole := m.whole(); whole != fmt.Sprintf("[plans %s]", late) {
		t.Errorf("dev gone: the mark names %s", whole)
	}
}

// A file a person changes while another store is committed, after all were
// read, is no longer as saved: it stays uncommitted.
func TestCommitSavedAsksAgainAfterAnotherStoresCommit(t *testing.T) {
	m := newMendStart(t)
	for _, key := range []string{"dev", "plans"} {
		m.commitSavedLose(key, m.made[key][0])
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := "#!/bin/sh\ncase \"${PWD##*/} $*\" in 'dev '*commit*Repaired*) echo by hand >'" + filepath.Join(m.Cfg.Data, "plans", "p.md") + "';; esac\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	log := m.commitSavedStart()
	if entries, _ := m.commitSavedEntries("dev", m.made["dev"][0]); entries != commitSavedSays+" M p.md" {
		t.Errorf("dev: %q; log %s", entries, log)
	}
	if entries, status := m.commitSavedEntries("plans", m.made["plans"][0]); entries != "" || status != "M p.md" {
		t.Errorf("plans, changed by hand: %q, left %q; log %s", entries, status, log)
	}
}
