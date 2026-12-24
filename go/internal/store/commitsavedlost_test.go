package store

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/gitrepo"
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

// commitSavedHalf: a move of plans/p.md to the store to, its first part
// half placed, what the store's note says the move stood on not in its
// history: gone (torn, and taken back by a start killed after that) or
// not reached.
func commitSavedHalf(t *testing.T, to string, torn bool) *mendStart {
	t.Helper()
	m := newMendStart(t)
	for i := 0; m.made[to] == nil || i < 2; i++ {
		if to == "dev" {
			break
		}
		d, err := madeLand(t, m.Store, to+"/p.md", strings.Repeat("x\n", i+1))
		if err != nil {
			t.Fatal(err)
		}
		m.made[to] = append(m.made[to], string(d.Version))
	}
	m.commitSavedMove(to, func(step Step, _ Landing) error {
		if step == StepIntent {
			return errors.New("killed")
		}
		return nil
	})
	finishFirstPut(t, m.repoOf(storage.StoreKey(to)), to+"/moved.md", "# 1\n")
	if !torn {
		m.commitSavedOld(to)
		return m
	}
	m.commitSavedLose(to, m.made[to][0])
	_ = finishStderr(t, func() { m.mendHistories(time.Minute) })
	if m.head(to) != m.made[to][0] {
		t.Fatalf("%s at %s, want it taken back", to, m.head(to))
	}
	return m
}

// commitSavedPlaces: the moved page's text at its old place and at its new
// one in to, and how many changes are open.
func (m *mendStart) commitSavedPlaces(to string) (old, moved string, open int) {
	m.t.Helper()
	return sequenceFile(m.repoOf("plans"), "plans/p.md"), sequenceFile(m.repoOf(storage.StoreKey(to)), to+"/moved.md"), len(sequenceIntentDirs(m.t, m.Store))
}

// A move cut while its first part was half placed is finished though the
// commit it stood on is gone, as the store's note tells: by a start after
// one killed once it had taken the history back, and in a history that is
// whole but old. The old copy is gone then, who may read it no longer may.
func TestCommitSavedFinishesAHalfPlacedMove(t *testing.T) {
	for _, to := range []string{"dev", "~/alice/journal"} {
		for name, torn := range map[string]bool{"killed after the repair": true, "an old history": false} {
			t.Run(to+" "+name, func(t *testing.T) {
				m := commitSavedHalf(t, to, torn)
				log := m.commitSavedStart()
				if old, moved, open := m.commitSavedPlaces(to); old != "" || moved != "# 1\n" || open != 0 {
					t.Errorf("the old place has %q, the new one %q, open %d; log %s", old, moved, open, log)
				}
				if entries, status := m.commitSavedEntries(to, m.made[to][0]); status != "" {
					t.Errorf("%s: %q, left %q", to, entries, status)
				}
			})
		}
	}
}

// commitSavedParentGone: a move of plans/p.md to dev with its first part
// placed, a power cut having taken its commit and the one before the last
// commit the move's record knows, but not that one, and the start's repair:
// git can't say whether that one is in the history (exit 128).
func commitSavedParentGone(t *testing.T) *mendStart {
	t.Helper()
	m := newMendStart(t)
	m.commitSavedLand(routedText("dev/a.md", "a\n"))
	known := m.head("dev")
	m.commitSavedMove("dev", func(step Step, _ Landing) error {
		if step == StepIntent {
			return errors.New("killed")
		}
		return nil
	})
	finishFirstPut(t, m.repoOf("dev"), "dev/moved.md", "# 1\n")
	finishFirstPut(t, m.repoOf("dev"), "dev/b.md", "b\n")
	m.cut("dev")
	_ = finishStderr(t, func() { m.mendHistories(time.Minute) })
	r := m.repoOf("dev").RunGit("merge-base", "--is-ancestor", known, "HEAD")
	if m.head("dev") != m.made["dev"][0] || r.Code != 128 {
		t.Fatalf("dev at %s, want it taken back to %s; git says exit %d: %s", m.head("dev"), m.made["dev"][0], r.Code, r.Stderr)
	}
	return m
}

// A move whose first part's commit a power cut took is finished though git
// fails on the commit it stood on, as that one's parent is gone: also once
// something else was committed in the new space, by Zonewiki or by hand,
// where the store's note no longer leads to the head.
func TestCommitSavedFinishesAMoveOnACommitWithoutItsParent(t *testing.T) {
	for name, do := range map[string]func(m *mendStart){
		"nothing since": func(*mendStart) {},
		"a save since":  func(m *mendStart) { m.commitSavedLand(routedText("dev/late.md", "late\n")) },
		"a commit by hand since": func(m *mendStart) {
			finishFirstPut(t, m.repoOf("dev"), "dev/hand.md", "hand\n")
			storeGit(t, m.Store, "dev", "add", "hand.md")
			storeGit(t, m.Store, "dev", "-c", "user.name=x", "-c", "user.email=x@example.org", "commit", "-qm", "By hand", "--", "hand.md")
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := commitSavedParentGone(t)
			do(m)
			log := m.commitSavedStart()
			if old, moved, open := m.commitSavedPlaces("dev"); old != "" || moved != "# 1\n" || open != 0 || m.whole() != "[dev plans]" {
				t.Errorf("the old place has %q, the new one %q, open %d, the mark names %s; log %s", old, moved, open, m.whole(), log)
			}
			for _, key := range []string{"dev", "plans"} {
				if entries, status := m.commitSavedEntries(key, m.made[key][0]); status != "" {
					t.Errorf("%s: %q, left %q", key, entries, status)
				}
			}
		})
	}
}

// Moved tasks whose new file was saved again, a power cut having taken that
// save and the commit before the part's own, but not that one: the old file
// isn't rewritten and the part is left for an admin, not asked at every
// start for ever, and the saves in both spaces are committed.
func TestCommitSavedLeavesMovedTasksOnACommitWithoutItsParent(t *testing.T) {
	m := newMendStart(t)
	m.Steps = func(step Step, _ Landing) error {
		if step == StepPart {
			return errors.New("killed")
		}
		return nil
	}
	_, _ = m.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{routedText("dev/moved.md", "# 1\n"), routedText("plans/p.md", "# rest\n")},
		Expect: []storage.Expect{{Rel: "dev/moved.md"}, {Rel: "plans/p.md", At: sequenceIntentStamp(t, m.Store, "plans/p.md")}}}, sequenceSays(SequenceTasks))
	m.Steps = nil
	part := m.head("dev")
	m.commitSavedLand(routedText("dev/moved.md", "# later\n"))
	m.commitSavedLose("dev", part)
	m.cut("dev")
	var log string
	for range 2 {
		log += m.commitSavedStart()
	}
	r := m.repoOf("dev").RunGit("merge-base", "--is-ancestor", part, "HEAD")
	_, f := sequenceIntentOf(t, m.Store)
	if len(f.Parts) != 2 || r.Code != 128 || f.Parts[1].State != partLeft {
		t.Fatalf("git says exit %d of the part's commit, the parts %+v, want the second left; log %s", r.Code, f.Parts, log)
	}
	if old, moved, _ := m.commitSavedPlaces("dev"); old != "# 1\n" || moved != "# later\n" || m.whole() != "[dev plans]" {
		t.Errorf("the old file has %q, the new one %q, the mark names %s; log %s", old, moved, m.whole(), log)
	}
	for _, key := range []string{"dev", "plans"} {
		if entries, status := m.commitSavedEntries(key, m.made[key][0]); status != "" {
			t.Errorf("%s: %q, left %q", key, entries, status)
		}
	}
}

// Where git can't walk the head's own history either, its failure is no
// answer, whatever the note says: nothing is taken away or committed, and
// the move stays open.
func TestCommitSavedKeepsAMoveGitCantTellOf(t *testing.T) {
	m := commitSavedParentGone(t)
	git := filepath.Join(m.bin, "git")
	if err := os.Rename(git, git+"-works"); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\ncase \"$*\" in *merge-base*|*rev-list*) echo 'fatal: failing on purpose' >&2; exit 128;; esac\nexec " + git + "-works \"$@\"\n"
	if err := os.WriteFile(git, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	at := m.head("dev")
	log := finishStderr(t, func() { _ = m.FinishSequences(t.Context()) })
	if old, moved, open := m.commitSavedPlaces("dev"); old != "# 1\n" || moved != "# 1\n" || open != 1 || m.head("dev") != at || !strings.Contains(log, "its commit can't be told") {
		t.Errorf("the old place has %q, the new one %q, open %d, dev from %s to %s; log %s", old, moved, open, at, m.head("dev"), log)
	}
}

// A half placed move a start can't finish for a passing reason, here an old
// space's folder it can't read, is finished by the next one: nothing was
// committed meanwhile in the store its first part stands in, though other
// saves there lost their commit, and the note is kept.
func TestCommitSavedKeepsAHalfPlacedMoveForTheNextStart(t *testing.T) {
	m := commitSavedHalf(t, "dev", false)
	plans, at := filepath.Join(m.Cfg.Data, "plans"), m.head("dev")
	_ = os.Chmod(plans, 0)
	t.Cleanup(func() { _ = os.Chmod(plans, 0o755) })
	if _, err := os.ReadDir(plans); err == nil {
		t.Skip("this user reads anything")
	}
	log := finishStderr(t, func() {
		m.mendHistories(time.Minute)
		_ = m.FinishSequences(t.Context())
		m.CommitSaved()
	})
	if m.head("dev") != at || !m.commitSavedNoted("dev") || strings.Contains(m.whole(), "dev") || !strings.Contains(log, "still open") {
		t.Errorf("not to be finished: dev from %s to %s, the note there %v, the mark names %s; log %s", at, m.head("dev"), m.commitSavedNoted("dev"), m.whole(), log)
	}
	_ = os.Chmod(plans, 0o755)
	log = m.commitSavedStart()
	if old, moved, open := m.commitSavedPlaces("dev"); old != "" || moved != "# 1\n" || open != 0 || m.whole() != "[dev plans]" {
		t.Errorf("the next start: the old place has %q, the new one %q, open %d, the mark names %s; log %s", old, moved, open, m.whole(), log)
	}
	if _, status := m.commitSavedEntries("dev", at); status != "" {
		t.Errorf("left %q", status)
	}
}

// commitSavedCut: a wiki as a power cut leaves it at a step of a move: a
// copy of its folder, and the files that lie another way by then.
type commitSavedCut struct {
	step   Step
	folder string
	old    map[string][]byte
}

// commitSavedCuts: a move of plans/p.md to dev, and the wiki at each of its
// steps: every file as it is then, but each saved note as last synced and
// each branch's log, never synced, as before the move.
func commitSavedCuts(t *testing.T) (*mendStart, []commitSavedCut) {
	t.Helper()
	var mu sync.Mutex
	old := map[string][]byte{}
	set(t, &atomicfile.SyncFile, func(f *os.File) error {
		if filepath.Base(f.Name()) != "zonewiki-saved" {
			return nil
		}
		b, err := os.ReadFile(f.Name())
		mu.Lock()
		defer mu.Unlock()
		old[f.Name()] = b
		return err
	})
	m := newMendStart(t)
	for _, key := range []string{"dev", "plans"} {
		ref, _ := gitrepo.HeadID(m.path(key, ""))
		b, err := os.ReadFile(m.path(key, "logs/"+ref))
		if err != nil {
			t.Fatal(err)
		}
		old[m.path(key, "logs/"+ref)] = b
	}
	time.Sleep(1100 * time.Millisecond) // the space's HEAD and first commit older than the move, by the second they are noted in
	var cuts []commitSavedCut
	top := t.TempDir()
	m.commitSavedMove("dev", func(step Step, _ Landing) error {
		mu.Lock()
		defer mu.Unlock()
		c := commitSavedCut{step, filepath.Join(top, fmt.Sprint(len(cuts))), maps.Clone(old)}
		if out, err := exec.Command("cp", "-a", m.Cfg.Data, c.folder).CombinedOutput(); err != nil {
			t.Errorf("%v: %s", err, out)
		}
		cuts = append(cuts, c)
		return nil
	})
	return m, cuts
}

// A move cut at any of its steps, or with its first part half placed, and
// with it all that wasn't synced of the notes and each commit since a
// space's first save, is finished by the next start, or none of it happened:
// the line that closed the last save before it can't be lost.
func TestCommitSavedFinishesAMoveCutAtAnyStep(t *testing.T) {
	m, cuts := commitSavedCuts(t)
	if len(cuts) < 8 || cuts[0].step != StepIntent {
		t.Fatalf("the move's steps: %+v", cuts)
	}
	for i := -1; i < len(cuts); i++ { // -1: the first, half placed
		c, half := cuts[max(i, 0)], i < 0
		t.Run(fmt.Sprintf("%d %s", i, c.step), func(t *testing.T) {
			err := errors.Join(os.Rename(m.Cfg.Data, filepath.Join(t.TempDir(), "was")), os.CopyFS(filepath.Join(t.TempDir(), "x"), os.DirFS(t.TempDir())))
			if out, cerr := exec.Command("cp", "-a", c.folder, m.Cfg.Data).CombinedOutput(); cerr != nil {
				t.Fatalf("%v: %s", cerr, out)
			}
			for path, b := range c.old {
				err = errors.Join(err, os.WriteFile(path, b, 0o600))
			}
			if err != nil {
				t.Fatal(err)
			}
			if half {
				finishFirstPut(t, m.repoOf("dev"), "dev/moved.md", "# 1\n")
			}
			m.commitSavedLose("dev", m.made["dev"][0])
			m.commitSavedLose("plans", m.made["plans"][0])
			log := m.commitSavedStart()
			want := [2]string{"", "# 1\n"}
			if c.step == StepIntent && !half {
				want = [2]string{"# 1\n", ""}
			}
			if old, moved, open := m.commitSavedPlaces("dev"); [2]string{old, moved} != want || open != 0 || m.whole() != "[dev plans]" {
				t.Fatalf("the old place has %q, the new one %q, open %d, the mark names %s; log %s", old, moved, open, m.whole(), log)
			}
			for _, key := range []string{"dev", "plans"} {
				if entries, status := m.commitSavedEntries(key, m.made[key][0]); status != "" {
					t.Errorf("%s: %q, left %q", key, entries, status)
				}
			}
		})
	}
}

// What the note doesn't tell from a person's work stays with the admin: a
// rewrite, a commit of theirs lost beneath the move, no note, one that
// can't be read, one without the line, and a branch without a commit.
func TestCommitSavedLeavesAHalfPlacedMoveItCantTell(t *testing.T) {
	note := func(do func(path string) error) func(m *mendStart) {
		return func(m *mendStart) {
			if err := do(m.path("dev", "zonewiki-saved")); err != nil {
				m.t.Fatal(err)
			}
		}
	}
	for name, do := range map[string]func(m *mendStart){
		"a rewrite": func(m *mendStart) {
			storeGit(m.t, m.Store, "dev", "-c", "user.name=h", "-c", "user.email=h@h", "commit", "-q", "-a", "--amend", "-m", "By hand")
		},
		"no note": note(os.Remove),
		"a note not to be read": note(func(path string) error {
			return errors.Join(os.Remove(path), os.Mkdir(path, 0o700))
		}),
		"no such line": note(func(path string) error {
			return os.WriteFile(path, []byte("{\"at\":1,\"files\":{\"p.md\":null}}\n{\"made\":\"\"}\n"), 0o600)
		}),
		"a branch without a commit": func(m *mendStart) { storeGit(m.t, m.Store, "dev", "symbolic-ref", "HEAD", "refs/heads/other") },
	} {
		t.Run(name, func(t *testing.T) {
			m := commitSavedHalf(t, "dev", false)
			do(m)
			at := m.head("dev")
			log := m.commitSavedStart()
			if old, moved, open := m.commitSavedPlaces("dev"); old != "# 1\n" || moved != "# 1\n" || open != 1 || at == "" && m.head("dev") != "" {
				t.Errorf("the old place has %q, the new one %q, open %d, dev from %s to %s; log %s", old, moved, open, at, m.head("dev"), log)
			}
		})
	}
}

// A half placed move finished after a cut leaves a file it only took along
// (Also) out: it may hold another's draft since.
func TestCommitSavedKeepsAnothersDraftOutOfAMove(t *testing.T) {
	m := commitSavedHalf(t, "dev", false)
	path := filepath.Join(sequenceIntentDirs(t, m.Store)[0], "part-1.json")
	var part partFile
	if err := readJSON(path, &part); err != nil {
		t.Fatal(err)
	}
	part.Also = []string{"dev/extra.md"}
	if err := writeJSONDurable(path, part); err != nil {
		t.Fatal(err)
	}
	finishFirstPut(t, m.repoOf("dev"), "dev/extra.md", "a draft\n")
	log := m.commitSavedStart()
	if _, status := m.commitSavedEntries("dev", m.made["dev"][0]); status != "?? extra.md" || len(sequenceIntentDirs(t, m.Store)) != 0 {
		t.Errorf("left %q, want extra.md alone; log %s", status, log)
	}
}
