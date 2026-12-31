package store

// Where a change across stores stops (landParts): each part after the first
// lands only when every part before it is committed whole and its files are
// still as put. A stop takes no old copy away, says why, and leaves no record,
// so that a start after it changes nothing.

import (
	"cmp"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"zonewiki/internal/branchlocktest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
)

// sequenceStopOnce: do run at the first step that is at and lands into r.
func sequenceStopOnce(at Step, r *repo, do func() error) func(Step, Landing) error {
	done := false
	return func(step Step, l Landing) error {
		if done || step != at || !strings.HasPrefix(l.Writes[0].Rel, string(r.key)+"/") {
			return nil
		}
		done = true
		return do()
	}
}

// sequenceStopFiles: the text of every file of the two spaces but git's.
func sequenceStopFiles(t *testing.T, repos ...*repo) string {
	t.Helper()
	var out strings.Builder
	for _, r := range repos {
		err := filepath.WalkDir(r.dir(), func(p string, d os.DirEntry, err error) error {
			switch {
			case err != nil:
				return err
			case d.IsDir() && d.Name() == ".git":
				return filepath.SkipDir
			case d.IsDir():
				return nil
			}
			b, err := os.ReadFile(p)
			out.WriteString(string(r.key) + " " + p + ": " + string(b) + "\n")
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out.String()
}

// The move of main's one.md and two.md to dev, stopped at each place it can
// stop: both old copies stay (edited as a person left them), Stopped, Left and
// Why say so, no record is left, and a start changes no file and no commit.
func TestSequenceStopKeepsTheOldCopies(t *testing.T) {
	t.Parallel()
	full := errors.New("no space left on device")
	isMain := []storage.StoreKey{"main"}
	for name, c := range map[string]struct {
		gain  bool // main gains first, so dev's gain is a later part
		at    Step
		in    storage.StoreKey // the store whose part do is run at
		do    func(t *testing.T, main, dev *repo) error
		lock  storage.StoreKey // the store whose git refuses every commit
		fails bool             // a write beside dev's pages fails
		why   storage.LeftWhy
		left  []storage.StoreKey
		is    []error
		never []error
		old   string // main/two.md after it; "": as it was
		twice bool   // main/links.md is written again after the gains
		links string // main/links.md after it; "": not asked
	}{
		"the first commit refused": {lock: "dev", why: storage.LeftUncommitted, left: isMain, is: []error{storage.ErrNotCommitted}, never: []error{storage.ErrChanged}},
		"the first part not known to be synced": {at: StepSync, in: "dev", do: func(*testing.T, *repo, *repo) error { return errors.New("the disk refused the sync") },
			why: storage.LeftUncommitted, left: isMain, is: []error{storage.ErrNotCommitted, storage.ErrUnsure}, never: []error{storage.ErrTakeBack}},
		"the first part not to be looked at": {at: StepCommit, in: "dev", do: func(*testing.T, *repo, *repo) error { return storage.ErrUnsure },
			why: storage.LeftUncommitted, left: isMain, is: []error{storage.ErrNotCommitted, storage.ErrUnsure}, never: []error{storage.ErrTakeBack}},
		"a write beside the new copy failed": {fails: true, why: storage.LeftFailed, left: isMain, never: []error{storage.ErrNotCommitted}},
		"the new copy changed": {at: StepPart, in: "dev", do: func(t *testing.T, _, dev *repo) error {
			return os.WriteFile(filepath.Join(dev.dir(), "two.md"), []byte("dev's own\n"), 0o644)
		}, why: storage.LeftNewChanged, left: isMain, is: []error{storage.ErrChanged}},
		"the new copy changed as the old was to go": {at: StepPart, in: "dev", do: func(t *testing.T, _, dev *repo) error {
			return os.Chtimes(filepath.Join(dev.dir(), "one.md"), time.Time{}, time.Now().Add(-time.Hour))
		}, why: storage.LeftNewChanged, left: isMain, is: []error{storage.ErrChanged}},
		"the new copy gone": {at: StepPart, in: "dev", do: func(t *testing.T, _, dev *repo) error {
			return os.Remove(filepath.Join(dev.dir(), "one.md"))
		}, why: storage.LeftNewChanged, left: isMain, is: []error{storage.ErrChanged}},
		"the new copy unreadable": {at: StepPart, in: "dev", do: func(t *testing.T, _, dev *repo) error {
			if !modetest.FolderModeHolds(t) {
				t.Skip("this process reads what it may not")
			}
			t.Cleanup(func() { _ = os.Chmod(filepath.Join(dev.dir(), "one.md"), 0o644) })
			return os.Chmod(filepath.Join(dev.dir(), "one.md"), 0)
		}, why: storage.LeftNewChanged, left: isMain, never: []error{storage.ErrNotCommitted}},
		"the old copy edited": {at: StepLand, in: "main", do: func(t *testing.T, main, _ *repo) error {
			return os.WriteFile(filepath.Join(main.dir(), "two.md"), []byte("edited\n"), 0o644)
		}, why: storage.LeftOldChanged, left: isMain, is: []error{storage.ErrChanged}, old: "edited\n"},
		"the old copy not taken away": {at: StepLand, in: "main", do: func(*testing.T, *repo, *repo) error { return full },
			why: storage.LeftFailed, left: isMain, is: []error{full}, never: []error{storage.ErrChanged, storage.ErrNotCommitted}},
		"the first commit refused, a gain after it": {gain: true, lock: "main", why: storage.LeftUncommitted, left: []storage.StoreKey{"dev", "main"}, is: []error{storage.ErrNotCommitted}},
		"a later gain fails": {gain: true, at: StepLand, in: "dev", do: func(*testing.T, *repo, *repo) error { return full },
			why: storage.LeftFailed, left: []storage.StoreKey{"dev", "main"}, is: []error{full}, never: []error{storage.ErrChanged}},
		"a later gain's file changed": {gain: true, at: StepLand, in: "dev", do: func(t *testing.T, _, dev *repo) error {
			return os.WriteFile(filepath.Join(dev.dir(), "one.md"), []byte("dev's\n"), 0o644)
		}, why: storage.LeftOldChanged, left: []storage.StoreKey{"dev", "main"}, is: []error{storage.ErrChanged}},
		"a later gain's commit refused": {gain: true, lock: "dev", why: storage.LeftUncommitted, left: isMain, is: []error{storage.ErrNotCommitted}},
		"a later gain taken back in part": {gain: true, at: StepSync, in: "dev", do: func(t *testing.T, _, dev *repo) error {
			return errors.Join(storage.ErrTakeBack, os.Remove(filepath.Join(dev.dir(), "one.md")))
		}, why: storage.LeftUncommitted, left: []storage.StoreKey{"dev", "main"}, is: []error{storage.ErrChanged}, never: []error{storage.ErrTakeBack, storage.ErrNotCommitted}},
		"the first gain changed, after the second": {gain: true, at: StepPart, in: "dev", do: func(t *testing.T, main, _ *repo) error {
			return os.Remove(filepath.Join(main.dir(), "links.md"))
		}, why: storage.LeftNewChanged, left: isMain, is: []error{storage.ErrChanged}},
		// main/links.md, put by the first part, is written over in the last, as a swap's file is.
		"a file written twice edited between": {gain: true, twice: true, at: StepLand, in: "main", do: func(t *testing.T, main, _ *repo) error {
			return os.WriteFile(filepath.Join(main.dir(), "links.md"), []byte("by hand\n"), 0o644)
		}, why: storage.LeftOldChanged, left: isMain, is: []error{storage.ErrChanged}, links: "by hand\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, main, dev, l := takenBackMove(t, "", c.gain)
			if c.twice {
				l.Writes[2] = sequenceBarrier(l.Writes[2]) // dev/two.md, the last gain
				l.Writes = append(l.Writes, routedText("main/links.md", "links again\n"))
			}
			for i, w := range l.Writes {
				if w.Removes() {
					l.Expect = append(l.Expect, storage.Expect{Rel: w.Rel, At: sequenceIntentStamp(t, st, w.Rel)})
				} else if w.Rel == "dev/one.md" {
					l.Expect = append(l.Expect, storage.Expect{Rel: l.Writes[i].Rel})
				}
			}
			repos := map[storage.StoreKey]*repo{"main": main, "dev": dev}
			if c.fails {
				l.Writes = append([]storage.Write{{Rel: "dev/p.png", Size: 3, MayFail: true,
					Body: func(w io.Writer) error { _, err := w.Write([]byte("png!")); return err }}}, l.Writes...)
			}
			if c.do != nil {
				st.Steps = sequenceStopOnce(c.at, repos[c.in], func() error { return c.do(t, main, dev) })
			}
			if c.lock != "" {
				branchlocktest.Lock(t, repos[c.lock].dir())
			}
			s, err := st.LandSequence(t.Context(), l, sequenceSays(SequenceMove))
			st.Steps = nil
			if !s.Stopped || s.Why != c.why || !slices.Equal(s.Left, c.left) || !pagefiles.WrittenAnyway(err) ||
				slices.ContainsFunc(c.is, func(e error) bool { return !errors.Is(err, e) }) ||
				slices.ContainsFunc(c.never, func(e error) bool { return errors.Is(err, e) }) {
				t.Errorf("%+v, %v; want stopped, %q left, %q, %v and never %v", s, err, c.left, c.why, c.is, c.never)
			}
			if c.lock != "" {
				branchlocktest.Unlock(t, repos[c.lock].dir())
			}
			_ = os.Chmod(filepath.Join(dev.dir(), "one.md"), 0o644)
			if one, two := sequenceFile(main, "main/one.md"), sequenceFile(main, "main/two.md"); one != "one\n" || two != cmp.Or(c.old, "two\n") {
				t.Errorf("the old copies are %q and %q", one, two)
			}
			if links := sequenceFile(main, "main/links.md"); c.links != "" && links != c.links {
				t.Errorf("main/links.md is %q, want %q", links, c.links)
			}
			if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
				t.Errorf("records %v, want none", dirs)
			}
			files, heads := sequenceStopFiles(t, main, dev), main.RunGit("rev-parse", "HEAD").Stdout+dev.RunGit("rev-parse", "HEAD").Stdout
			finishStart(t, st)
			if got := sequenceStopFiles(t, main, dev); got != files {
				t.Errorf("a start changed the files:\n%s\nwere\n%s", got, files)
			}
			if got := main.RunGit("rev-parse", "HEAD").Stdout + dev.RunGit("rev-parse", "HEAD").Stdout; got != heads {
				t.Errorf("a start committed: %s, was %s", got, heads)
			}
		})
	}
}

// The last part in place without a version ends the change whole: the old
// copies gone, not Stopped, answered as one store's commit refused.
func TestSequenceLastPartNotCommittedIsWhole(t *testing.T) {
	t.Parallel()
	st, main, dev, l := takenBackMove(t, "", false)
	branchlocktest.Lock(t, main.dir())
	s, err := st.LandSequence(t.Context(), l, sequenceSays(SequenceMove))
	if !errors.Is(err, storage.ErrNotCommitted) || s.Stopped || len(s.Left) != 0 || len(sequenceIntentDirs(t, st)) != 0 {
		t.Errorf("%+v, %v; want whole, not committed, no record", s, err)
	}
	takenBackMoved(t, main, dev)
}

// A file git ignores in the new space, or whose git can't say, refuses the
// move before anything is written; one it tracks all the same doesn't. A
// .gitignore made after that look stops it before an old copy goes, as does a
// git that can't say then. A put of the bytes committed there already changes
// nothing in the new space, and the move is made.
func TestSequenceIgnoredFileRefused(t *testing.T) {
	ignore := func(t *testing.T, dev *repo) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dev.dir(), ".gitignore"), []byte("two.md\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		before  string // dev/two.md, tracked
		git     func(t *testing.T, dev *repo)
		during  Step // git is run at this step of dev's part; "": before
		same    bool // dev has both files committed, as the move puts them
		refused bool
	}{
		"ignored":                       {git: ignore, refused: true},
		"git can't say":                 {git: func(t *testing.T, _ *repo) { gitFailsAt(t, "check-ignore") }, refused: true},
		"tracked":                       {before: "dev's own\n", git: ignore},
		"ignored as made":               {git: ignore, during: StepSync},
		"there already, the same bytes": {same: true},
		// The commit asks git once itself, before the look that is to stop it.
		"there already, git can't say once made": {same: true, git: func(t *testing.T, _ *repo) { gitFailsAfter(t, 1, "check-ignore") }, during: StepSync},
	} {
		t.Run(name, func(t *testing.T) {
			st, main, dev, l := takenBackMove(t, c.before, false)
			if c.same {
				if _, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Add", Writes: slices.Clone(l.Writes[:2])}); err != nil {
					t.Fatal(err)
				}
			}
			before := routedRepoState(t, main) + sequenceStopFiles(t, main)
			switch {
			case c.during != "":
				st.Steps = sequenceStopOnce(c.during, dev, func() error { c.git(t, dev); return nil })
			case c.git != nil:
				c.git(t, dev)
			}
			files := sequenceStopFiles(t, dev)
			s, err := st.LandSequence(t.Context(), l, sequenceSays(SequenceMove))
			if c.before != "" || c.same && c.git == nil {
				if err != nil {
					t.Errorf("tracked, or there already: %v", err)
				}
				takenBackMoved(t, main, dev)
				return
			}
			if c.refused && (err == nil || len(s.Parts) != 0 || s.Stopped || sequenceStopFiles(t, dev) != files) {
				t.Errorf("%+v, %v; want refused, nothing written", s, err)
			}
			if name == "ignored" {
				if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedConflict || err.Error() != msgSequenceIgnored.With().String() {
					t.Errorf("%v; want the wiki's refusal", err)
				}
			}
			if c.during != "" && (!s.Stopped || s.Why != storage.LeftUncommitted || !errors.Is(err, storage.ErrNotCommitted)) {
				t.Errorf("%+v, %v; want stopped as not committed", s, err)
			}
			if got := routedRepoState(t, main) + sequenceStopFiles(t, main); got != before {
				t.Errorf("main changed:\n%s\nwas\n%s", got, before)
			}
			if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
				t.Errorf("records %v, want none", dirs)
			}
		})
	}
}

// A file git was told not to look at that the move takes away or writes over,
// or a git that can't say, refuses the move before its first part lands: the new space gets
// no copy. One of a file the old space only keeps doesn't.
func TestSequenceMarkedFileRefused(t *testing.T) {
	for name, c := range map[string]struct {
		marks   [2]string // the mark, and main's file
		in      string    // set: the mark is on dev's file, which holds this before the move
		within  bool      // main/two.md is moved inside main too, in place of its removal
		fails   bool
		refused bool
	}{
		"assume-unchanged": {marks: [2]string{"--assume-unchanged", "two.md"}, refused: true},
		"skip-worktree":    {marks: [2]string{"--skip-worktree", "two.md"}, refused: true},
		"moved within":     {marks: [2]string{"--assume-unchanged", "two.md"}, within: true, refused: true},
		"written over":     {marks: [2]string{"--assume-unchanged", "two.md"}, in: "dev's own\n", refused: true},
		"git can't say":    {fails: true, refused: true},
		"another file":     {marks: [2]string{"--assume-unchanged", "kept.md"}},
	} {
		t.Run(name, func(t *testing.T) {
			st, main, dev, l := takenBackMove(t, c.in, false)
			if c.within {
				l.Writes[len(l.Writes)-1] = storage.Write{Rel: "main/three.md", From: "main/two.md"}
			}
			at, rel := main, "main/two.md"
			if c.in != "" {
				at, rel = dev, "dev/two.md"
			}
			if _, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Add", Writes: []storage.Write{routedText("main/kept.md", "kept\n")}}); err != nil {
				t.Fatal(err)
			}
			if c.marks[0] != "" {
				if r := at.RunGit("update-index", c.marks[0], c.marks[1]); r.Code != 0 {
					t.Fatal(r.Stderr)
				}
			}
			if c.fails {
				gitFailsAt(t, "ls-files")
			}
			before := sequenceStopFiles(t, main) + sequenceStopFiles(t, dev)
			s, err := st.LandSequence(t.Context(), l, sequenceSays(SequenceMove))
			if !c.refused {
				if err != nil {
					t.Error(err)
				}
				return
			}
			if err == nil || len(s.Parts) != 0 || s.Stopped {
				t.Errorf("%+v, %v; want refused, nothing written", s, err)
			}
			if got := sequenceStopFiles(t, main) + sequenceStopFiles(t, dev); got != before {
				t.Errorf("the files changed:\n%s\nwere\n%s", got, before)
			}
			if marked := (*MarkedError)(nil); errors.As(err, &marked) == c.fails || marked != nil && marked.Rel != rel {
				t.Errorf("%v; want the wiki's refusal, %s in it", err, rel)
			}
		})
	}
}

// A store's removals and its other writes of a round are one part where no
// other store puts in that round, its puts first, and two where one does.
func TestSequenceRemovalsJoinTheirRoundsPuts(t *testing.T) {
	t.Parallel()
	st, _, _, _ := routedStore(t)
	losses := []storage.Write{{Rel: "main/_tasks/lists/b/tasks.json"}, routedText("main/_tasks/lists.json", "[]\n"), {Rel: "main/_tasks/files/x/_assets/p.png"}}
	rels := func(ps []seqPart) (out []string) {
		for _, p := range ps {
			out = append(out, string(p.Key)+": "+strings.Join(partRels(p.l.Writes), " "))
		}
		return out
	}
	gain := routedText("dev/_tasks/lists.json", "[]\n")
	merged := "main: main/_tasks/lists.json main/_tasks/lists/b/tasks.json main/_tasks/files/x/_assets/p.png"
	for name, c := range map[string]struct {
		writes []storage.Write
		want   []string
	}{
		"a round of its own": {append([]storage.Write{sequenceBarrier(gain)}, losses...), []string{"dev: dev/_tasks/lists.json", merged}},
		"another store only takes away": {append([]storage.Write{sequenceBarrier(gain), {Rel: "dev/old.md"}}, losses...),
			[]string{"dev: dev/_tasks/lists.json", merged, "dev: dev/old.md"}},
		"another store puts": {append([]storage.Write{gain}, losses...),
			[]string{"dev: dev/_tasks/lists.json", "main: main/_tasks/lists.json", "main: main/_tasks/lists/b/tasks.json main/_tasks/files/x/_assets/p.png"}},
	} {
		parts, err := st.cutSequence(Landing{User: "alice", Writes: c.writes})
		if got := rels(parts); err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, %v; want %q", name, got, err, c.want)
		}
	}
}
