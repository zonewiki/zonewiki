package store

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// What CommitSaved (commitsaved_test.go) takes for lost in a power cut,
// what it holds back by itself, and the moves a cut left half placed.

// commitSavedBackup: the file rel as it lies; the func puts it back, its
// time too, as a backup does.
func (m *mendStart) commitSavedBackup(rel string) func() {
	m.t.Helper()
	path := filepath.Join(m.Cfg.Data, filepath.FromSlash(rel))
	b, err := os.ReadFile(path)
	st, err2 := os.Stat(path)
	if err := errors.Join(err, err2); err != nil {
		m.t.Fatal(err)
	}
	return func() {
		if err := errors.Join(os.WriteFile(path, b, 0o644), os.Chtimes(path, st.ModTime(), st.ModTime())); err != nil {
			m.t.Fatal(err)
		}
	}
}

// commitSavedOld: the store's branch one commit back, as an old branch's
// file and index leave it, the commit's objects there.
func (m *mendStart) commitSavedOld(key string) {
	m.t.Helper()
	storeGit(m.t, m.Store, key, "update-ref", "HEAD", "HEAD~1")
	storeGit(m.t, m.Store, key, "read-tree", "HEAD")
}

// Where the commit of a file's line is in the history a power cut took
// nothing of it: what a person changed since stays as they left it.
func TestCommitSavedLeavesWhatNoCutTook(t *testing.T) {
	for name, c := range map[string]struct {
		key    string
		do     func(m *mendStart)
		status string
	}{
		"an older text put back from a backup": {"dev", func(m *mendStart) {
			back := m.commitSavedBackup("dev/p.md")
			m.commitSavedLand(routedText("dev/p.md", "three\n"))
			back()
		}, "M p.md"},
		"a moved page put back in the space it left": {"plans", func(m *mendStart) {
			back := m.commitSavedBackup("plans/p.md")
			m.commitSavedMove("dev", nil)
			back()
		}, "?? p.md"},
		"a page staged as taken out of git": {"dev", func(m *mendStart) {
			storeGit(m.t, m.Store, "dev", "rm", "-q", "--cached", "p.md")
		}, "D p.md ?? p.md"},
		"a page taken out of git": {"dev", func(m *mendStart) {
			storeGit(m.t, m.Store, "dev", "rm", "-q", "--cached", "p.md")
			storeGit(m.t, m.Store, "dev", "-c", "user.name=h", "-c", "user.email=h@h", "commit", "-q", "-m", "By hand")
		}, "?? p.md"},
		"a removal lost, saved again, then removed by hand": {"dev", func(m *mendStart) {
			m.commitSavedLand(storage.Write{Rel: "dev/p.md"})
			m.commitSavedOld("dev")
			m.commitSavedLand(routedText("dev/p.md", "three\n"))
			if err := os.Remove(filepath.Join(m.Cfg.Data, "dev", "p.md")); err != nil {
				m.t.Fatal(err)
			}
		}, "D p.md"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMendStart(t)
			c.do(m)
			at := m.head(c.key)
			log := m.commitSavedStart()
			if entries, status := m.commitSavedEntries(c.key, at); entries != "" || status != c.status || strings.Contains(log, "power cut (") {
				t.Errorf("committed %q, left %q, want %q; log %s", entries, status, c.status, log)
			}
			if m.whole() != "[dev plans]" || m.commitSavedNoted(c.key) {
				t.Errorf("the mark names %s, the note there %v", m.whole(), m.commitSavedNoted(c.key))
			}
		})
	}
}

// What a lost commit saved goes in, whatever of its file other lines'
// commits have. So does a commit taken back by hand with git reset, the
// files left as they are: its commit is there, but nothing on the disk
// tells it from a branch's file the cut left old.
func TestCommitSavedTakesWhatACutTook(t *testing.T) {
	half := func(m *mendStart, cut int) {
		path := m.path("dev", "zonewiki-saved")
		b, err := os.ReadFile(path)
		if err != nil {
			m.t.Fatal(err)
		}
		m.write(path, string(b[:len(b)-cut]))
	}
	for name, do := range map[string]func(m *mendStart){
		"the last of three saves, its objects torn": func(m *mendStart) { m.commitSavedLose("dev", m.head("dev")+"~1") },
		"its commit there, not reached":             func(m *mendStart) { m.commitSavedOld("dev") },
		"its closing line cut short":                func(m *mendStart) { m.commitSavedOld("dev"); half(m, 20) },
		"git reset":                                 func(m *mendStart) { storeGit(m.t, m.Store, "dev", "reset", "-q", "HEAD~1") },
	} {
		t.Run(name, func(t *testing.T) {
			m := newMendStart(t)
			m.commitSavedLand(routedText("dev/p.md", "three\n"))
			do(m)
			log := m.commitSavedStart()
			if entries, status := m.commitSavedEntries("dev", m.made["dev"][1]); entries != commitSavedSays+" M p.md" || status != "" || m.whole() != "[dev plans]" {
				t.Errorf("committed %q, left %q, the mark names %s; log %s", entries, status, m.whole(), log)
			}
		})
	}
}

// On a branch without a commit nothing is committed, which would begin a
// new history: the note stays, and the store is looked at again by the
// next start, which commits once HEAD is on the branch that has them.
func TestCommitSavedBeginsNoHistory(t *testing.T) {
	m := newMendStart(t)
	was := storeGit(t, m.Store, "dev", "symbolic-ref", "HEAD")
	m.commitSavedOld("dev")
	storeGit(t, m.Store, "dev", "symbolic-ref", "HEAD", "refs/heads/other")
	for range 2 {
		log := m.commitSavedStart()
		if m.head("dev") != "" || !m.commitSavedNoted("dev") || m.whole() != "[plans]" || strings.Count(log, "\n") != 2 || !strings.Contains(log, "names a branch without a commit") {
			t.Fatalf("dev at %q, the note there %v, the mark names %s; log %s", m.head("dev"), m.commitSavedNoted("dev"), m.whole(), log)
		}
	}
	storeGit(t, m.Store, "dev", "symbolic-ref", "HEAD", strings.TrimSpace(was))
	log := m.commitSavedStart()
	if entries, status := m.commitSavedEntries("dev", m.made["dev"][0]); entries != commitSavedSays+" M p.md" || status != "" || m.whole() != "[dev plans]" {
		t.Errorf("switched back: committed %q, left %q, the mark names %s; log %s", entries, status, m.whole(), log)
	}
}

// A noted file that can't be read or looked at, or that git can't list, is
// held back alone: the others are committed, it is said, and the store
// looked at again by the next start.
func TestCommitSavedHoldsBackAFileItCantTell(t *testing.T) {
	mode := func(rel string, to, was os.FileMode) func(m *mendStart) func() {
		return func(m *mendStart) func() {
			path := filepath.Join(m.Cfg.Data, "dev", rel)
			_ = os.Chmod(path, to)
			undo := func() { _ = os.Chmod(path, was) }
			m.t.Cleanup(undo)
			if f, err := os.Open(path); err == nil {
				_ = f.Close()
				m.t.Skip("this user reads anything")
			}
			return undo
		}
	}
	for name, do := range map[string]func(m *mendStart) (undo func()){
		"not to be read":               mode("sub/a.md", 0, 0o644),
		"not to be looked at":          mode("sub", 0, 0o755),
		"in a folder not to be listed": mode("sub", 0o311, 0o755),
		"below a folder not to be listed": func(m *mendStart) func() {
			m.commitSavedLand(routedText("dev/sub/in/b.md", "1\n"), storage.Write{Rel: "dev/sub/a.md"})
			return mode("sub", 0o311, 0o755)(m)
		},
		"in a repository of its own": func(m *mendStart) func() {
			sub := filepath.Join(m.Cfg.Data, "dev", "sub")
			if out, err := exec.Command("git", "init", "-q", sub).CombinedOutput(); err != nil {
				m.t.Fatalf("%v: %s", err, out)
			}
			return func() { _ = os.Rename(filepath.Join(sub, ".git"), filepath.Join(m.t.TempDir(), "git")) }
		},
		"behind a link to itself": func(m *mendStart) func() {
			sub, away := filepath.Join(m.Cfg.Data, "dev", "sub"), filepath.Join(m.t.TempDir(), "sub")
			if err := errors.Join(os.Rename(sub, away), os.Symlink("sub", sub)); err != nil {
				m.t.Fatal(err)
			}
			return func() { _ = errors.Join(os.Remove(sub), os.Rename(away, sub)) }
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMendStart(t)
			m.commitSavedLand(routedText("dev/sub/a.md", "1\n"))
			rel := "sub/a.md"
			if strings.HasPrefix(name, "below") {
				rel = "sub/in/b.md"
			}
			undo := do(m)
			m.commitSavedLose("dev", m.made["dev"][0])
			log := m.commitSavedStart()
			if entries, _ := m.commitSavedEntries("dev", m.made["dev"][0]); entries != commitSavedSays+" M p.md" {
				t.Errorf("committed %q; log %s", entries, log)
			}
			if m.whole() != "[plans]" || !m.commitSavedNoted("dev") || !strings.Contains(log, "may not all be committed") || !strings.Contains(log, rel) {
				t.Errorf("the mark names %s, the note there %v, log %s", m.whole(), m.commitSavedNoted("dev"), log)
			}
			undo()
			log = m.commitSavedStart()
			if entries, status := m.commitSavedEntries("dev", m.made["dev"][0]); entries != commitSavedSays+" M p.md "+commitSavedSays+" A "+rel || status != "" || m.whole() != "[dev plans]" {
				t.Errorf("told again: %q, left %q, the mark names %s, log %s", entries, status, m.whole(), log)
			}
		})
	}
}

// A note that can't be removed leaves its store out of the mark.
func TestCommitSavedSaysANoteNotRemoved(t *testing.T) {
	m := newMendStart(t)
	git := m.path("dev", "")
	_ = os.Chmod(git, 0o555)
	t.Cleanup(func() { _ = os.Chmod(git, 0o755) })
	if os.WriteFile(filepath.Join(git, "x"), nil, 0o600) == nil {
		t.Skip("this user writes anything")
	}
	if log := m.commitSavedStart(); m.whole() != "[plans]" || !strings.Contains(log, "not removed") {
		t.Errorf("the mark names %s, log %s", m.whole(), log)
	}
}
