package store

// A sequence's intent (intent.go) on two repositories, main and dev
// (routedStore): written before part 1 and gone after the last, its
// expects read first (refused, nothing written, where one changed or
// can't be read), a loss refused as changed left and one failing
// otherwise pending, a note that fails stopping before the next part;
// none with one store.

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
)

// sequenceIntentStamp: the stamp of the wiki's rel as an operation
// reads it before it writes: a page's Stat (rel without ".md"), else
// the file's (Files' Stat).
func sequenceIntentStamp(t *testing.T, st *Store, rel string) storage.Stamp {
	t.Helper()
	pages, err := st.openPagesNow()
	if err != nil {
		t.Fatal(err)
	}
	if slug, ok := strings.CutSuffix(rel, ".md"); ok {
		pi, err := pages.Stat(t.Context(), slug)
		if err != nil {
			t.Fatal(err)
		}
		return pi.At
	}
	fi, err := pages.Files().Stat(t.Context(), rel)
	if err != nil {
		t.Fatal(err)
	}
	return fi.At
}

// sequenceIntentDirs: the folders of the open intents in st's .zone.
func sequenceIntentDirs(t *testing.T, st *Store) []string {
	t.Helper()
	es, err := os.ReadDir(st.StatePath(sequencesFolder))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	var dirs []string
	for _, e := range es {
		dirs = append(dirs, filepath.Join(st.StatePath(sequencesFolder), e.Name()))
	}
	return dirs
}

// sequenceIntentMove: main/index.md moved to dev/moved.md, each expect
// at the stamp read now: dev's gain is part 1, main's loss part 2.
func sequenceIntentMove(t *testing.T, st *Store) Landing {
	return Landing{User: "alice", Writes: []storage.Write{{Rel: "main/index.md"}, routedText("dev/moved.md", "# main\n")},
		Expect: []storage.Expect{{Rel: "main/index.md", At: sequenceIntentStamp(t, st, "main/index.md")}, {Rel: "dev/moved.md"}}}
}

// sequenceIntentMoveSays: sequenceSays of a move, with its pairing.
func sequenceIntentMoveSays() Sequence {
	seq := sequenceSays(SequenceMove)
	seq.Pairs = [][2]string{{"main/index.md", "dev/moved.md"}}
	return seq
}

// A move across stores writes no record in .zone at any of its steps, and
// while it lands, no longer, the spaces it touches can't be deleted.
func TestSequenceKeepsNoRecord(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	var seen []Step
	st.Steps = func(step Step, _ Landing) error {
		if step != StepIntent && step != StepPart {
			return nil
		}
		seen = append(seen, step)
		if _, err := os.Lstat(st.StatePath(sequencesFolder)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: .zone/sequences: %v, want none", step, err)
		}
		for _, key := range []storage.StoreKey{"main", "dev"} {
			if err := st.SequencesNaming("plans", key); !st.SequenceRunning(key) || !errors.Is(err, storage.ErrSequencePending) {
				t.Errorf("%s: %s: %v, want refused as landing", step, key, err)
			}
		}
		if _, err := st.WriteSpaceIntent(spaceEraseOf("dev")); !errors.Is(err, storage.ErrSequencePending) {
			t.Errorf("%s: a deletion of dev: %v, want refused as landing", step, err)
		}
		if err := st.SequencesNaming("plans"); err != nil {
			t.Errorf("%s: a space it doesn't touch: %v", step, err)
		}
		return nil
	}
	s, err := st.LandSequence(t.Context(), sequenceIntentMove(t, st), sequenceIntentMoveSays())
	if err != nil || len(s.Parts) != 2 || s.Stopped || !slices.Equal(seen, []Step{StepIntent, StepPart, StepPart}) {
		t.Fatalf("%+v, %v, steps %v", s, err, seen)
	}
	if st.SequenceRunning("main") || st.SequenceRunning("dev") {
		t.Error("still noted as landing once done")
	}
	if sequenceFile(dev, "dev/moved.md") != "# main\n" || sequenceFile(main, "main/index.md") != "" {
		t.Error("not moved")
	}
}

// A change whose stores can't be told may touch any.
func TestSequenceRunningUntoldIsAny(t *testing.T) {
	t.Parallel()
	st, _, _, _ := routedStore(t)
	done := st.sequenceLanding("x", st.sequenceStores(Landing{Writes: []storage.Write{{Rel: "../out.md"}}}))
	if !st.SequenceRunning("plans") {
		t.Error("a space is free beside a change that can't be told")
	}
	if done(); st.SequenceRunning("plans") {
		t.Error("still noted once done")
	}
}

// An Expect that doesn't hold (a stamp not the file's now), or that
// can't be read (a folder at its name), refuses the sequence before
// anything is written: no intent, both repositories as they were, the
// first ErrChanged, the second an error that isn't "unchanged".
func TestSequenceExpectChangedRefusesNothingWritten(t *testing.T) {
	t.Parallel()
	st, main, dev, heard := routedStore(t)
	if err := os.Mkdir(filepath.Join(dev.dir(), "odd.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	befores := []string{routedRepoState(t, main), routedRepoState(t, dev)}
	stale := sequenceIntentMove(t, st)
	stale.Expect[0].At = storage.MakeStamp(1, 2, 3)
	unreadable := sequenceIntentMove(t, st)
	unreadable.Writes = append(unreadable.Writes, routedText("dev/odd.md", "x\n"))
	unreadable.Expect = append(unreadable.Expect, storage.Expect{Rel: "dev/odd.md"})
	for name, l := range map[string]Landing{"stale": stale, "unreadable": unreadable} {
		s, err := st.LandSequence(t.Context(), l, sequenceIntentMoveSays())
		switch {
		case err == nil || len(s.Parts) != 0:
			t.Errorf("%s: %+v, %v, want refused", name, s, err)
		case name == "stale" && !errors.Is(err, storage.ErrChanged):
			t.Errorf("stale: %v, want ErrChanged", err)
		case name == "unreadable" && errors.Is(err, storage.ErrChanged):
			t.Errorf("unreadable: %v, want the read's error", err)
		}
	}
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
		t.Errorf("intents %v, want none", dirs)
	}
	if routedRepoState(t, main) != befores[0] || routedRepoState(t, dev) != befores[1] || len(heard()) != 0 {
		t.Error("a refused sequence wrote something")
	}
}

// sequenceIntentUploadMove: main's upload p.png added, then its move to
// dev whose put (MayFail) fails, with the steps stop: the sequence's
// answer.
func sequenceIntentUploadMove(t *testing.T, st *Store, stop func(Step, Landing) error) (SequenceLanded, error) {
	t.Helper()
	const from, to = "main/_uploads/p.png", "dev/_uploads/p.png"
	if _, err := st.LandWrites(t.Context(), Landing{Message: "Add p", Writes: []storage.Write{routedText(from, "png")}}); err != nil {
		t.Fatal(err)
	}
	put := storage.Write{Rel: to, Size: 3, MayFail: true, Body: func(w io.Writer) error { _, err := w.Write([]byte("png!")); return err }}
	st.Steps = stop
	return st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{{Rel: from}, put}}, sequenceSays(SequenceMove))
}

// An Expect of an upload, at the stamp its Files' Stat gave, holds:
// the file is hashed through Files' Open and its stamp is the same.
func TestSequenceExpectOnAnUpload(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	const from, to = "main/_uploads/p.png", "dev/_uploads/p.png"
	if _, err := st.LandWrites(t.Context(), Landing{Message: "Add p", Writes: []storage.Write{routedText(from, "png")}}); err != nil {
		t.Fatal(err)
	}
	s, err := st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{{Rel: from}, sequenceUpload(to)},
		Expect: []storage.Expect{{Rel: from, At: sequenceIntentStamp(t, st, from)}, {Rel: to}}}, sequenceSays(SequenceMove))
	if err != nil || len(s.Parts) != 2 {
		t.Fatalf("%+v, %v", s, err)
	}
	if sequenceFile(main, from) != "" || sequenceFile(dev, to) != "png" {
		t.Error("not moved")
	}
}

// sequenceIntentCancelAt: a context, and Steps that end it at the n-th
// time step is reached (from 1): every landing after it is refused
// before anything is written (gitstore's landable), an error that isn't
// ErrChanged, as a disk's or git's failure would be.
func sequenceIntentCancelAt(t *testing.T, st *Store, step Step, n int) context.Context {
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	seen := 0
	st.Steps = func(s Step, _ Landing) error {
		if s == step {
			if seen++; seen == n {
				cancel()
			}
		}
		return nil
	}
	return ctx
}

// Part 1 failing ends the sequence with its error and removes the
// intent: nothing happened, neither store touched.
func TestSequencePartOneFailedRemovesIntent(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	befores := []string{routedRepoState(t, main), routedRepoState(t, dev)}
	ctx := sequenceIntentCancelAt(t, st, StepIntent, 1)
	s, err := st.LandSequence(ctx, sequenceIntentMove(t, st), sequenceIntentMoveSays())
	if !errors.Is(err, context.Canceled) || pagefiles.WrittenAnyway(err) || len(s.Parts) != 1 {
		t.Errorf("%+v, %v, want part 1's error, nothing made", s, err)
	}
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
		t.Errorf("intents %v, want none", dirs)
	}
	if routedRepoState(t, main) != befores[0] || routedRepoState(t, dev) != befores[1] {
		t.Error("a store changed")
	}
}

// A store whose head can't be read (its .git's HEAD broken) refuses the
// sequence before anything is written: the start couldn't tell.
func TestSequenceHeadUnreadableRefuses(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	l := sequenceIntentMove(t, st)
	before := routedRepoState(t, main)
	if err := os.WriteFile(filepath.Join(dev.dir(), ".git", "HEAD"), []byte("not a ref\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s, err := st.LandSequence(t.Context(), l, sequenceIntentMoveSays()); err == nil || !strings.Contains(err.Error(), "its head") || len(s.Parts) != 0 {
		t.Errorf("%+v, %v, want refused for dev's head", s, err)
	}
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
		t.Errorf("intents %v, want none", dirs)
	}
	if routedRepoState(t, main) != before || sequenceFile(dev, "dev/moved.md") != "" {
		t.Error("a refused sequence wrote something")
	}
}

// A sequence over a store that keeps no history is refused in
// beginSequence (SequenceHistoryRefused, the backstop for a caller that
// skips the move's checks), RefusedConflict in its words, before the
// intent is written: dev isn't set up (the start found no repository
// there), or the wiki keeps no history. Nothing is written.
func TestSequenceNoHistoryRefusedNothingWritten(t *testing.T) {
	t.Parallel()
	for name, keepNone := range map[string]func(*Store, *repo){
		"dev not set up": func(_ *Store, dev *repo) { dev.setUp.dir = "" },
		"history off":    func(st *Store, _ *repo) { st.Cfg.Caps.History = false },
	} {
		t.Run(name, func(t *testing.T) {
			st, main, dev, heard := routedStore(t)
			l := sequenceIntentMove(t, st)
			befores := []string{routedRepoState(t, main), routedRepoState(t, dev)}
			keepNone(st, dev)
			s, err := st.LandSequence(t.Context(), l, sequenceIntentMoveSays())
			if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedConflict || err.Error() != msgSequenceNoHistory.With().String() || len(s.Parts) != 0 {
				t.Errorf("%+v, %v, want refused as keeping no history", s, err)
			}
			if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
				t.Errorf("intents %v, want none", dirs)
			}
			if routedRepoState(t, main) != befores[0] || routedRepoState(t, dev) != befores[1] || len(heard()) != 0 {
				t.Error("a refused sequence wrote something")
			}
		})
	}
}

// A sequence one of whose folders can't be written in is refused before
// anything is written, whichever part it is of: else the first part would
// land and what moves be in both stores. So where only a write that may fail
// alone is there, but in the last part, where that stops nothing. A file to
// take away that isn't there is asked no folder; one that can't be looked at
// (its folder not searchable) is refused.
func TestSequenceFolderNotWritableRefusedNothingWritten(t *testing.T) {
	t.Parallel()
	if !modetest.FolderModeHolds(t) {
		t.Skip("this process writes past a folder's mode")
	}
	link := routedText("main/notes/link.md", "# linked\n")
	link.MayFail = true
	put, take := routedText("dev/moved.md", "# main\n"), storage.Write{Rel: "main/index.md"}
	for name, c := range map[string]struct {
		writes  []storage.Write
		dir     string
		mode    os.FileMode
		refused bool
		lands   bool
	}{
		"a loss":                          {[]storage.Write{put, take, {Rel: "main/notes/old.md"}}, "main/notes", 0o555, true, false},
		"a rewrite":                       {[]storage.Write{put, take, routedText("main/notes/old.md", "# new\n")}, "main/notes", 0o555, true, false},
		"a gain in a folder to make":      {[]storage.Write{put, take, routedText("dev/notes/deep/new.md", "# new\n")}, "dev/notes", 0o555, true, false},
		"one that may fail, a loss after": {[]storage.Write{put, take, link}, "main/notes", 0o555, true, false},
		"one that may fail, last":         {[]storage.Write{put, link}, "main/notes", 0o555, false, true},
		"a loss that can't be looked at":  {[]storage.Write{put, take, {Rel: "main/notes/old.md"}}, "main/notes", 0o600, true, false},
		"a move out of it in one store":   {[]storage.Write{put, take, {Rel: "main/moved.md", From: "main/notes/old.md"}}, "main/notes", 0o555, true, false},
		"a loss not there":                {[]storage.Write{put, take, {Rel: "main/notes/none.md"}}, "main/notes", 0o555, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, main, dev, _ := routedStore(t)
			for _, r := range []*repo{main, dev} {
				if err := errors.Join(os.MkdirAll(filepath.Join(r.dir(), "notes"), 0o755), os.WriteFile(filepath.Join(r.dir(), "notes", "old.md"), []byte("# old\n"), 0o644)); err != nil {
					t.Fatal(err)
				}
			}
			befores := []string{routedRepoState(t, main), routedRepoState(t, dev)}
			dir := filepath.Join(st.Cfg.Data, filepath.FromSlash(c.dir))
			if err := os.Chmod(dir, c.mode); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
			s, err := st.LandSequence(t.Context(), Landing{User: "alice", Writes: c.writes}, sequenceIntentMoveSays())
			if err := os.Chmod(dir, 0o755); err != nil { // to look at what is in it
				t.Fatal(err)
			}
			if errors.Is(err, FolderError{}) != c.refused || (err == nil) != c.lands {
				t.Fatalf("%+v, %v, want refused for the folder %v, landed %v", s, err, c.refused, c.lands)
			}
			if !c.refused {
				return
			}
			if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedConflict || err.Error() != msgSequenceFolder.With().String() || len(s.Parts) != 0 {
				t.Errorf("%+v, %v, want a conflict that names no folder, no part landed", s, err)
			}
			if open, _, err := st.OpenMoves(); err != nil || len(open) != 0 {
				t.Errorf("notes of moves %v, %v, want none", open, err)
			}
			if routedRepoState(t, main) != befores[0] || routedRepoState(t, dev) != befores[1] {
				t.Error("a refused sequence wrote something")
			}
		})
	}
}

// A key that is none of the wiki's stores is refused in words of its
// own (not "keeps no history"), and no repository is made for it.
func TestSequenceHistoryRefusedNoSuchStore(t *testing.T) {
	t.Parallel()
	st, _, _, _ := routedStore(t)
	err := st.SequenceHistoryRefused("nowhere")
	if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedInvalid || err.Error() != MsgSequenceNoStore.With().String() {
		t.Errorf("%v, want refused as no such store", err)
	}
	if _, made := st.repos.by["nowhere"]; made {
		t.Error("a repository was made for a key that is no store")
	}
	if err := st.SequenceHistoryRefused("dev"); err != nil {
		t.Errorf("dev: %v, want nil", err)
	}
}
