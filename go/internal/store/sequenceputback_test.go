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

	"zonewiki/internal/modetest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// putBackIn: while the landing in r that writes one of rels waits for a
// person's git, that git puts each of rels back at its text ("": takes it
// away), and holds the lock, always young, until undone is called.
func putBackIn(t *testing.T, r *repo, rels map[string]string) (step func(Step, Landing) error, undone func()) {
	t.Helper()
	lock := filepath.Join(r.dir(), ".git", "index.lock")
	stop, ended := make(chan bool), make(chan bool)
	held, over := false, false
	undone = func() {
		if held && !over {
			over = true
			close(stop)
			<-ended
			if err := os.Remove(lock); err != nil {
				t.Error(err)
			}
		}
	}
	t.Cleanup(undone)
	return func(step Step, l Landing) error {
		if held || step != StepCommit || !slices.ContainsFunc(l.Writes, func(w storage.Write) bool { _, ours := rels[w.Rel]; return ours }) {
			return nil
		}
		for rel, text := range rels {
			if text == "" {
				finishRestRemove(t, r, rel[len(r.key)+1:])
				continue
			}
			finishFirstPut(t, r, rel, text)
		}
		if err := os.WriteFile(lock, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		held = true
		go func() { // young however slow the machine is: it is waited for
			defer close(ended)
			for {
				select {
				case <-stop:
					return
				case <-time.After(20 * time.Millisecond):
					_ = os.Chtimes(lock, time.Now(), time.Now())
				}
			}
		}()
		return nil
	}, undone
}

// A move, of pages or of tasks, whose new files a person's git put back while
// their commit waited for it: no old copy is taken away, then or at a start
// after it, and no record stays, also where one of the new files lies there: the
// old pages may be moved again at once.
func TestSequenceFirstPartPutBackTakesNothingAway(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{SequenceMove, SequenceTasks} {
		for name, c := range map[string]struct {
			back map[string]string
			part bool
		}{
			"one of two, to another text": {map[string]string{"dev/two.md": "dev's older\n"}, true},
			"one of two":                  {map[string]string{"dev/two.md": "dev's own\n"}, true},
			"both":                        {map[string]string{"dev/one.md": "", "dev/two.md": "dev's own\n"}, false},
		} {
			t.Run(kind+", "+name, func(t *testing.T) {
				t.Parallel()
				st, main, dev, l := takenBackMove(t, "dev's own\n", false)
				step, undone := putBackIn(t, dev, c.back)
				st.Steps = step
				s, err := st.LandSequence(t.Context(), l, sequenceSays(kind))
				undone()
				if !errors.Is(err, storage.ErrPutBack) || len(s.Parts) != 1 || s.InPart(err) ||
					pagefiles.WrittenAnyway(err) != c.part || errors.Is(err, storage.ErrChanged) == c.part {
					t.Errorf("%+v, %v; want the first part's ErrPutBack alone", s, err)
				}
				var names []string
				for rel := range c.back {
					names = append(names, rel[len("dev/"):])
				}
				slices.Sort(names)
				if said := fmt.Sprint(err); !strings.Contains(said, "told: "+strings.Join(names, ", ")+";") || strings.Contains(said, storage.ErrNotCommitted.Error()) != c.part {
					t.Errorf("says %q, want it to name %q, and no version where some lie there", said, names)
				}
				takenBackOld(t, "after the move", main)
				if s := takenBackStates(t, st); s != nil {
					t.Errorf("states %q, want no intent", s)
				}
				finishStart(t, st)
				takenBackOld(t, "after the start", main)
				if _, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Move", Writes: []storage.Write{{Rel: "main/three.md", From: "main/two.md"}}}); err != nil {
					t.Errorf("the old page moved again: %v", err)
				}
			})
		}
	}
}

// putBackAsGitCommits: file is taken away as the next git commit starts,
// after the landing's last look at its files.
func putBackAsGitCommits(t *testing.T, file string) {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\ncase \" $* \" in *\" commit \"*) [ -e '%[1]s/done' ] || rm -f '%[2]s'; : > '%[1]s/done';; esac\nexec '%[3]s' \"$@\"\n", bin, file, git)
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// A move one of whose new files is taken away as git commits them: the
// commit holds the others alone, and no old copy is taken away, or that
// page's text would be in neither space.
func TestSequenceCommittedWithoutAFileTakesNothingAway(t *testing.T) {
	st, main, dev, l := takenBackMove(t, "", false)
	putBackAsGitCommits(t, filepath.Join(dev.dir(), "two.md"))
	s, err := st.LandSequence(t.Context(), l, sequenceSays(SequenceMove))
	if !errors.Is(err, storage.ErrPutBack) || !pagefiles.WrittenAnyway(err) || len(s.Parts) != 1 {
		t.Errorf("%+v, %v; want the first part's ErrPutBack, in part", s, err)
	}
	takenBackOld(t, "after the move", main)
	if s := takenBackStates(t, st); s != nil {
		t.Errorf("states %q, want no intent", s)
	}
	finishStart(t, st)
	takenBackOld(t, "after the start", main)
}

// Such a move killed right after that commit, the file as the move left it again
// before the start: the start finds the part's commit, and commits what isn't in it, so
// the move ends whole with nothing uncommitted.
func TestSequenceKilledAfterACommitWithoutAFileIsCommittedAtTheStart(t *testing.T) {
	for _, kind := range []string{SequenceMove, SequenceTasks} {
		t.Run(kind, func(t *testing.T) {
			st, main, dev, l := takenBackMove(t, "", false)
			putBackAsGitCommits(t, filepath.Join(dev.dir(), "two.md"))
			var snap map[string][]byte
			st.Steps = func(step Step, _ Landing) error {
				if step == StepCommit && snap == nil {
					snap = finishSnapshot(t, st)
				}
				return nil
			}
			if _, err := st.LandSequence(t.Context(), l, sequenceSays(kind)); !errors.Is(err, storage.ErrPutBack) {
				t.Fatalf("%v, want ErrPutBack", err)
			}
			finishRestore(t, st, snap)                   // the kill: nothing noted since the first part's commit
			dev.RunGit("rm", "-q", "--cached", "one.md") // a person's, as in the test below
			dev.RunGit("commit", "-q", "-m", "Not in the history")
			finishFirstPut(t, dev, "dev/two.md", "two\n")
			finishStart(t, st)
			finishRestore(t, st, snap)                    // that start killed too, before it noted its commits
			main.RunGit("reset", "-q", "--soft", "HEAD^") // the loss's commit made without one of its files
			main.RunGit("reset", "-q", "HEAD", "--", "two.md")
			main.RunGit("commit", "-q", "-m", "Move\n\nZone-Move: "+string(snap[""]))
			finishStart(t, st)
			takenBackMoved(t, st, main, dev)
			finishCommitted(t, main, string(snap[""]), "")
			finishCommitted(t, dev, string(snap[""]), "?? one.md\n")
			if made := finishMoveTrailers(dev); len(made) != 2 {
				t.Errorf("dev's commits of the move: %q, want the cut one and the start's", made)
			}
		})
	}
}

// A move killed after its parts' commits, which hold all of it, then changed by a
// person's commits, their files left as the move put them: the start commits
// nothing of that under the mover's name, neither a page taken out of the new
// space's history alone nor an old page's removal. While git can't say
// what a commit holds, the move stays pending.
func TestSequenceStartLeavesWhatAPersonHasUncommittedSince(t *testing.T) {
	for _, kind := range []string{SequenceMove, SequenceTasks} {
		t.Run(kind, func(t *testing.T) {
			st, main, dev, l := takenBackMove(t, "", false)
			var snap map[string][]byte
			st.Steps = func(step Step, _ Landing) error {
				if step == StepCommit && snap == nil {
					snap = finishSnapshot(t, st)
				}
				return nil
			}
			if _, err := st.LandSequence(t.Context(), l, sequenceSays(kind)); err != nil {
				t.Fatal(err)
			}
			finishRestore(t, st, snap) // the kill: neither part noted
			dev.RunGit("rm", "-q", "--cached", "two.md")
			dev.RunGit("commit", "-q", "-m", "Not in the history")
			finishFirstPut(t, main, "main/two.md", "a person's\n")
			main.RunGit("add", "two.md")
			main.RunGit("commit", "-q", "-m", "Two again")
			finishRestRemove(t, main, "two.md")
			heads := movePairingHead(dev) + movePairingHead(main)

			path := os.Getenv("PATH")
			gitFailsAt(t, "hash-object")
			finishStart(t, st)
			if s := takenBackStates(t, st); !slices.Equal(s, []string{partPending, partPending}) {
				t.Errorf("states %q while git can't say, want both pending", s)
			}
			t.Setenv("PATH", path)
			finishStart(t, st)
			takenBackMoved(t, st, main, dev)
			for r, want := range map[*repo]string{dev: "?? two.md\n", main: " D two.md\n"} {
				if s := r.RunGit("status", "--porcelain").Stdout; s != want {
					t.Errorf("%s's status %q, want the person's %q", r.key, s, want)
				}
			}
			if movePairingHead(dev)+movePairingHead(main) != heads {
				t.Error("the start made a commit of what a person left uncommitted")
			}
		})
	}
}

// gitFailsAt: git's command fails from now on.
func gitFailsAt(t *testing.T, command string) {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\ncase \" $* \" in *\" %s \"*) exit 128;; esac\nexec '%s' \"$@\"\n", command, git)
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// A later part put back so, a gain or a loss, whole or in part, is left as one
// refused as changed: no old copy is taken away after a gain.
func TestSequenceLaterPartPutBackIsLeft(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		loss bool
		back map[string]string
	}{
		"a gain, one of two": {false, map[string]string{"dev/two.md": "dev's own\n"}},
		"a gain, both":       {false, map[string]string{"dev/one.md": "", "dev/two.md": "dev's own\n"}},
		"a loss, one of two": {true, map[string]string{"main/two.md": "two\n"}},
		"a loss, both":       {true, map[string]string{"main/one.md": "one\n", "main/two.md": "two\n"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, main, dev, l := takenBackMove(t, "dev's own\n", !c.loss)
			in, want, left := dev, []string{partLanded, partLeft, partLeft}, 0
			if c.loss {
				in, want, left = main, []string{partLanded, partLeft}, 1
			}
			step, undone := putBackIn(t, in, c.back)
			st.Steps = step
			s, err := st.LandSequence(t.Context(), l, sequenceSays(SequenceMove))
			undone()
			if !errors.Is(err, storage.ErrChanged) || errors.Is(err, storage.ErrPutBack) || errors.Is(err, storage.ErrNotCommitted) ||
				!s.InPart(err) || len(s.Left) != left || len(s.Pending) != 0 {
				t.Errorf("%+v, %v; want made in part, that part left", s, err)
			}
			for _, when := range []string{"after the move", "after the start"} {
				if s := takenBackStates(t, st); !slices.Equal(s, want) {
					t.Errorf("%s: states %q, want %q", when, s, want)
				}
				if !c.loss {
					takenBackOld(t, when, main)
				}
				finishStart(t, st)
			}
		})
	}
}

// unseenAt: the landing that writes rel can't look at its files before its
// commit, as the git store says it (storage.ErrUnsure), beside what also (nil:
// nothing) does and says then;
// with fault, its sync fails instead, once fault did what it does.
func unseenAt(rel string, also, fault func() error) func(Step, Landing) error {
	at := StepCommit
	if fault != nil {
		at = StepSync
	}
	return func(step Step, l Landing) error {
		if step != at || !slices.ContainsFunc(l.Writes, func(w storage.Write) bool { return w.Rel == rel }) {
			return nil
		}
		if fault != nil {
			return errors.Join(fault(), errors.New("the disk refused the sync"))
		}
		err := fmt.Errorf("%w: %s", storage.ErrUnsure, rel)
		if also != nil {
			err = errors.Join(err, also())
		}
		return err
	}
}

// A part whose files aren't known to be there for good, as they can't be looked
// at before its commit or their sync failed: one that gains ends
// the change, every old copy kept, then and at a start after it, the first with
// its record removed, a later one left; one that loses is in place and not committed, and
// the change goes on to its end, no record left. None is said to be saved.
// So it is where the sync failed and the new file lies there fine, can't be
// looked at or was taken away by hand meanwhile; and a loss seen changed too is
// not in place.
func TestSequenceAnUnsurePartKeepsTheOldCopiesOfWhatItGains(t *testing.T) {
	t.Parallel()
	gone := []storage.Write{{Rel: "main/one.md"}, {Rel: "dev/two.md"}}
	goneDevFirst := []storage.Write{{Rel: "dev/two.md"}, {Rel: "main/one.md"}}
	notWhole := []error{storage.ErrTakeBack, storage.ErrPutBack}
	for name, c := range map[string]struct {
		rel    string
		later  bool            // the gain is a later part
		writes []storage.Write // nil: the move's
		says   []error
		never  []error
		part   bool                   // answered as made in part
		states []string               // nil: no record
		moved  bool                   // the old copies taken away
		also   func(dev string) error // beside the part's failed look, dev's folder
		none   bool                   // nothing is written
		fault  func(dev string) error // at the part's sync, dev's folder
	}{
		"the first gain": {rel: "dev/two.md", says: notWhole, never: []error{storage.ErrChanged}},
		"the first gain, its sync failed": {rel: "dev/two.md", says: append(notWhole, storage.ErrUnsure), never: []error{storage.ErrChanged},
			fault: func(string) error { return nil }},
		"the first gain, its sync failed, unseen": {rel: "dev/two.md", says: notWhole, never: []error{storage.ErrChanged},
			fault: func(dev string) error { return os.Chmod(dev, 0) }},
		"the first gain, its sync failed, taken away": {rel: "dev/two.md", says: notWhole, never: []error{storage.ErrChanged, storage.ErrUnsure},
			fault: func(dev string) error { return os.Remove(filepath.Join(dev, "two.md")) }},
		"the first of losses, put back too": {rel: "dev/two.md", writes: goneDevFirst, none: true, says: []error{storage.ErrPutBack, storage.ErrChanged, storage.ErrUnsure}, never: []error{storage.ErrTakeBack, storage.ErrNotCommitted},
			also: func(dev string) error {
				return os.WriteFile(filepath.Join(dev, "two.md"), []byte("dev's own\n"), 0o644)
			}},
		"the first of losses, taken back": {rel: "dev/two.md", writes: goneDevFirst, also: func(string) error { return storage.ErrTakeBack }, says: notWhole[:1], never: []error{storage.ErrChanged}},
		"a later gain": {rel: "dev/two.md", later: true, part: true, says: []error{storage.ErrChanged, storage.ErrUnsure},
			never: []error{storage.ErrPutBack, storage.ErrTakeBack, storage.ErrNotCommitted}, states: []string{partLanded, partLeft, partLeft}},
		"a later gain, its sync failed": {rel: "dev/two.md", later: true, part: true, says: []error{storage.ErrChanged, storage.ErrUnsure},
			never: []error{storage.ErrPutBack, storage.ErrTakeBack, storage.ErrNotCommitted}, states: []string{partLanded, partLeft, partLeft},
			fault: func(string) error { return nil }},
		"a loss, its sync failed": {rel: "main/two.md", moved: true, says: []error{storage.ErrNotCommitted, storage.ErrUnsure},
			never: []error{storage.ErrPutBack, storage.ErrTakeBack, storage.ErrChanged},
			fault: func(string) error { return nil }},
		"a loss": {rel: "main/two.md", moved: true, says: []error{storage.ErrNotCommitted, storage.ErrUnsure},
			never: []error{storage.ErrPutBack, storage.ErrTakeBack, storage.ErrChanged}},
		"the first of losses alone": {rel: "main/one.md", writes: gone, moved: true, says: []error{storage.ErrNotCommitted, storage.ErrUnsure},
			never: []error{storage.ErrPutBack, storage.ErrTakeBack, storage.ErrChanged}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, main, dev, l := takenBackMove(t, "dev's own\n", c.later)
			if c.writes != nil {
				l.Writes = c.writes
			}
			var also, fault func() error
			if c.also != nil {
				also = func() error { return c.also(dev.dir()) }
			}
			if c.fault != nil {
				if !modetest.FolderModeHolds(t) {
					t.Skip("this process looks into a folder it may not")
				}
				fault = func() error { return c.fault(dev.dir()) }
				t.Cleanup(func() { _ = os.Chmod(dev.dir(), 0o755) })
			}
			st.Steps = unseenAt(c.rel, also, fault)
			s, err := st.LandSequence(t.Context(), l, sequenceSays(SequenceMove))
			st.Steps = nil
			if err := os.Chmod(dev.dir(), 0o755); err != nil {
				t.Fatal(err)
			}
			if pagefiles.WrittenAnyway(err) == c.none || s.InPart(err) != c.part || len(s.Left)+len(s.Pending) > 0 ||
				slices.ContainsFunc(c.says, func(e error) bool { return !errors.Is(err, e) }) ||
				slices.ContainsFunc(c.never, func(e error) bool { return errors.Is(err, e) }) {
				t.Errorf("%+v, %v; want %v, never %v, in part %v", s, err, c.says, c.never, c.part)
			}
			for _, when := range []string{"after the move", "after the start"} {
				if got := takenBackStates(t, st); !slices.Equal(got, c.states) {
					t.Errorf("%s: states %q, want %q", when, got, c.states)
				}
				switch {
				case !c.moved:
					takenBackOld(t, when, main)
				case c.writes == nil:
					takenBackMoved(t, st, main, dev)
				case sequenceFile(main, "main/one.md")+sequenceFile(dev, "dev/two.md") != "":
					t.Errorf("%s: a file to go is there", when)
				}
				finishStart(t, st)
			}
		})
	}
}

// A move killed once its first part's files were placed, the new space's folder
// not to be synced at the start: a power cut may still take the new files, so the
// part waits and the old copies stay; the next start that syncs it finishes the move.
func TestSequenceStartThatCantSyncAGainKeepsTheOldCopies(t *testing.T) {
	for _, kind := range []string{SequenceMove, SequenceTasks} {
		t.Run(kind, func(t *testing.T) {
			st, main, dev, l := takenBackMove(t, "", false)
			st.Cfg.Sync = true
			var snap map[string][]byte
			st.Steps = func(step Step, _ Landing) error {
				if step == StepSync && snap == nil {
					snap = finishSnapshot(t, st)
				}
				if snap != nil {
					return errors.New("killed")
				}
				return nil
			}
			if _, err := st.LandSequence(t.Context(), l, sequenceSays(kind)); err == nil {
				t.Fatal("the move wasn't stopped")
			}
			finishRestore(t, st, snap)
			broken := true
			syncNamesFailing(t, func(path string) bool { return broken && path == dev.dir() })
			finishSays(t, "the start", finishStderr(t, func() { finishStart(t, st) }), storage.ErrUnsure.Error(), "the disk refuses")
			takenBackOld(t, "after the start", main)
			if s := takenBackStates(t, st); !slices.Equal(s, []string{partPending, partPending}) {
				t.Errorf("states %q, want both pending", s)
			}
			broken = false
			finishStart(t, st)
			takenBackMoved(t, st, main, dev)
		})
	}
}

// A save alone whose text a person's git took away while its commit waited
// isn't said to be written: it is refused as changed meanwhile.
func TestLandWritesPutBackIsChangedNotWritten(t *testing.T) {
	t.Parallel()
	st, _, dev, _ := takenBackMove(t, "dev's own\n", false)
	step, undone := putBackIn(t, dev, map[string]string{"dev/two.md": "dev's own\n"})
	st.Steps = step
	d, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Save", Writes: []storage.Write{routedText("dev/two.md", "new\n")}})
	undone()
	if !errors.Is(err, storage.ErrPutBack) || !errors.Is(err, storage.ErrChanged) || errors.Is(err, storage.ErrNotCommitted) ||
		pagefiles.WrittenAnyway(err) || len(d.Written) != 0 {
		t.Errorf("%+v, %v; want ErrPutBack, nothing written", d, err)
	}
}

// The same with no lock met: the new files are gone before the new space's
// commit first looks. The pages, or tasks, are still at their old place.
func TestSequencePutBackBeforeTheFirstTryTakesNothingAway(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{SequenceMove, SequenceTasks} {
		t.Run(kind, func(t *testing.T) {
			st, main, dev, l := takenBackMove(t, "", false)
			st.Steps = func(step Step, l Landing) error {
				if step == StepCommit && l.Writes[0].Rel == "dev/one.md" {
					finishRestRemove(t, dev, "one.md")
					finishRestRemove(t, dev, "two.md")
				}
				return nil
			}
			_, err := st.LandSequence(t.Context(), l, sequenceSays(kind))
			if !errors.Is(err, storage.ErrPutBack) || !errors.Is(err, storage.ErrChanged) || pagefiles.WrittenAnyway(err) {
				t.Errorf("%v; want ErrPutBack, nothing written", err)
			}
			takenBackOld(t, "after the move", main)
			finishStart(t, st)
			takenBackOld(t, "after the start", main)
			if _, err := st.LandSequence(t.Context(), l, sequenceSays(kind)); err != nil {
				t.Errorf("the move again: %v", err)
			}
			takenBackMoved(t, st, main, dev)
		})
	}
}
