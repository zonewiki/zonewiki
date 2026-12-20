package store

// A sequence's intent (intent.go) on two repositories, main and dev
// (routedStore): written before part 1 and gone after the last, its
// expects read first (refused, nothing written, where one changed or
// can't be read), a loss refused as changed left and one failing
// otherwise pending, a note that fails stopping before the next part;
// none with one store.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// sequenceIntentStamp: the stamp of the wiki's rel as a sequence reads
// it (sequenceRead).
func sequenceIntentStamp(t *testing.T, st *Store, rel string) storage.Stamp {
	t.Helper()
	pages, err := st.openPagesNow()
	if err != nil {
		t.Fatal(err)
	}
	_, at, err := sequenceRead(t.Context(), pages, rel)
	if err != nil {
		t.Fatal(err)
	}
	return at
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

// sequenceIntentOf: the one open intent of st, its folder and
// intent.json; fails where there isn't exactly one.
func sequenceIntentOf(t *testing.T, st *Store) (string, intentFile) {
	t.Helper()
	dirs := sequenceIntentDirs(t, st)
	if len(dirs) != 1 {
		t.Fatalf("intents %v, want one", dirs)
	}
	var f intentFile
	b, err := os.ReadFile(filepath.Join(dirs[0], "intent.json"))
	if err == nil {
		err = json.Unmarshal(b, &f)
	}
	if err != nil {
		t.Fatal(err)
	}
	return dirs[0], f
}

// sequenceIntentStates: the state of each part of f, in order.
func sequenceIntentStates(f intentFile) []string {
	var states []string
	for _, p := range f.Parts {
		states = append(states, p.State)
	}
	return states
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

// The intent is in .zone/sequences/<id>/ (0700) before part 1 lands:
// part-2.json (0600: main's loss, its text null, its expect's sha256 of
// the bytes read) and intent.json (the kind, the pairing, each store's
// head before, all pending), no part-1.json; after part 1 it is noted
// landed with dev's version; after the last the folder is gone.
func TestSequenceIntentBeforePartOneGoneAfter(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	heads := []string{strings.TrimSpace(dev.RunGit("rev-parse", "HEAD").Stdout), strings.TrimSpace(main.RunGit("rev-parse", "HEAD").Stdout)}
	var seen []Step
	st.Steps = func(step Step, l Landing) error {
		switch step {
		case StepIntent:
			seen = append(seen, step)
			dir, f := sequenceIntentOf(t, st)
			if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
				t.Errorf("intent folder %v, %v, want 0700", fi, err)
			}
			for _, name := range []string{"intent.json", "part-2.json"} {
				if fi, err := os.Stat(filepath.Join(dir, name)); err != nil || fi.Mode().Perm() != 0o600 {
					t.Errorf("%s: %v, %v, want 0600", name, fi, err)
				}
			}
			if _, err := os.Stat(filepath.Join(dir, "part-1.json")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("part-1.json: %v, want none", err)
			}
			want := []intentPart{{Store: "dev", Before: heads[0], State: partPending}, {Store: "main", Before: heads[1], State: partPending}}
			if f.Format != intentFormat || f.Kind != SequenceMove || f.User != "alice" || f.At == "" ||
				!slices.Equal(f.Pairs, [][2]string{{"main/index.md", "dev/moved.md"}}) || !slices.Equal(f.Parts, want) {
				t.Errorf("intent %+v, want parts %+v", f, want)
			}
			var p partFile
			b, err := os.ReadFile(filepath.Join(dir, "part-2.json"))
			if err == nil {
				err = json.Unmarshal(b, &p)
			}
			sum := sha256.Sum256([]byte("# main\n"))
			if err != nil || p.Store != "main" || p.User != "alice" || !strings.HasPrefix(p.Message, "main loses") ||
				len(p.Writes) != 1 || p.Writes[0].Rel != "main/index.md" || p.Writes[0].Text != nil ||
				!slices.Equal(p.Expect, []partExpect{{Rel: "main/index.md", SHA256: hex.EncodeToString(sum[:])}}) {
				t.Errorf("part-2.json %+v, %v", p, err)
			}
		case StepPart:
			seen = append(seen, step)
			if len(seen) == 2 {
				_, f := sequenceIntentOf(t, st)
				if v := strings.TrimSpace(dev.RunGit("rev-parse", "HEAD").Stdout); !slices.Equal(sequenceIntentStates(f), []string{partLanded, partPending}) || f.Parts[0].Version != v {
					t.Errorf("after part 1: %+v, want dev landed as %s", f.Parts, v)
				}
			}
		}
		return nil
	}
	s, err := st.LandSequence(t.Context(), sequenceIntentMove(t, st), sequenceIntentMoveSays())
	if err != nil || len(s.Parts) != 2 || len(s.Left)+len(s.Pending) > 0 {
		t.Fatalf("%+v, %v", s, err)
	}
	if !slices.Equal(seen, []Step{StepIntent, StepPart, StepPart}) {
		t.Errorf("steps %v, want intent, part, part", seen)
	}
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
		t.Errorf("intents %v after the last part, want none", dirs)
	}
	if sequenceFile(dev, "dev/moved.md") != "# main\n" || sequenceFile(main, "main/index.md") != "" {
		t.Error("not moved")
	}
}

// An Expect that doesn't hold (a stamp not the file's now), or that
// can't be read (a folder at its name), refuses the sequence before
// anything is written: no intent, both repositories as they were, the
// first ErrChanged, the second an error that isn't "unchanged".
func TestSequenceExpectChangedRefusesNothingWritten(t *testing.T) {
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

// An intent that can't be written (a file where its folder goes)
// refuses the sequence before its first part: nothing landed.
func TestSequenceIntentWriteFailedNothingLanded(t *testing.T) {
	st, main, dev, heard := routedStore(t)
	if err := os.MkdirAll(filepath.Dir(st.StatePath(sequencesFolder)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(st.StatePath(sequencesFolder), []byte("in the way\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	befores := []string{routedRepoState(t, main), routedRepoState(t, dev)}
	if s, err := st.LandSequence(t.Context(), sequenceIntentMove(t, st), sequenceIntentMoveSays()); err == nil || len(s.Parts) != 0 {
		t.Errorf("%+v, %v, want refused", s, err)
	}
	if routedRepoState(t, main) != befores[0] || routedRepoState(t, dev) != befores[1] || len(heard()) != 0 {
		t.Error("a sequence whose intent wasn't written landed something")
	}
}

// main's index.md changed after dev's gain landed: main's loss is
// refused as changed, Left, the page in both stores (main's as edited),
// the intent kept with main's part left; the answer says the move is
// made (WrittenAnyway), ErrChanged to errors.Is.
func TestSequenceLossChangedLeavesBothAndLeft(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	st.Steps = func(step Step, _ Landing) error {
		if step == StepPart && sequenceFile(dev, "dev/moved.md") != "" && sequenceFile(main, "main/index.md") == "# main\n" {
			return os.WriteFile(filepath.Join(main.dir(), "index.md"), []byte("# edited meanwhile\n"), 0o644)
		}
		return nil
	}
	s, err := st.LandSequence(t.Context(), sequenceIntentMove(t, st), sequenceIntentMoveSays())
	if !errors.Is(err, storage.ErrChanged) || !pagefiles.WrittenAnyway(err) || !slices.Equal(s.Left, []storage.StoreKey{"main"}) || len(s.Pending) != 0 {
		t.Errorf("%+v, %v, want main left, written anyway", s, err)
	}
	if sequenceFile(dev, "dev/moved.md") != "# main\n" || sequenceFile(main, "main/index.md") != "# edited meanwhile\n" {
		t.Error("the page must be in both stores, main's as edited")
	}
	if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), []string{partLanded, partLeft}) {
		t.Errorf("intent %+v, want dev landed, main left", f.Parts)
	}
}

// main's loss failing for the disk (its folder not writable) after
// dev's gain landed: Pending, the page in both stores, the intent kept
// with main's part pending for the start; the move made (WrittenAnyway).
func TestSequenceLossFailedStaysPending(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes in a folder of mode 0555")
	}
	st, main, dev, _ := routedStore(t)
	t.Cleanup(func() { _ = os.Chmod(main.dir(), 0o755) })
	st.Steps = func(step Step, _ Landing) error {
		if step == StepPart && sequenceFile(dev, "dev/moved.md") != "" {
			return os.Chmod(main.dir(), 0o555)
		}
		return nil
	}
	s, err := st.LandSequence(t.Context(), sequenceIntentMove(t, st), sequenceIntentMoveSays())
	if err == nil || errors.Is(err, storage.ErrChanged) || !pagefiles.WrittenAnyway(err) || !slices.Equal(s.Pending, []storage.StoreKey{"main"}) || len(s.Left) != 0 {
		t.Errorf("%+v, %v, want main pending, written anyway", s, err)
	}
	if sequenceFile(dev, "dev/moved.md") != "# main\n" || sequenceFile(main, "main/index.md") != "# main\n" {
		t.Error("the page must be in both stores")
	}
	if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), []string{partLanded, partPending}) {
		t.Errorf("intent %+v, want dev landed, main pending", f.Parts)
	}
}

// A note of the intent that fails (its folder made read-only once
// written) stops the sequence before its next part: dev's gain landed,
// main's loss not, the change said made in part.
func TestSequenceNoteFailedStopsBeforeNextPart(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes in a folder of mode 0500")
	}
	st, main, dev, _ := routedStore(t)
	var dir string
	t.Cleanup(func() {
		if dir != "" {
			_ = os.Chmod(dir, 0o700)
		}
	})
	st.Steps = func(step Step, _ Landing) error {
		if step == StepIntent {
			dir, _ = sequenceIntentOf(t, st)
			return os.Chmod(dir, 0o500)
		}
		return nil
	}
	s, err := st.LandSequence(t.Context(), sequenceIntentMove(t, st), sequenceIntentMoveSays())
	if err == nil || !pagefiles.WrittenAnyway(err) || len(s.Parts) != 1 {
		t.Errorf("%+v, %v, want stopped after part 1", s, err)
	}
	if sequenceFile(dev, "dev/moved.md") != "# main\n" || sequenceFile(main, "main/index.md") != "# main\n" {
		t.Error("dev's gain must be landed, main's loss not")
	}
}

// With one store (OneStore) a sequence is LandWrites: no .zone/sequences
// folder is made.
func TestSequenceNoZoneDirUnderOneStore(t *testing.T) {
	if openStore != nil {
		t.Skip("the wiki kept in another store")
	}
	st := gitStoreRepo(t)
	gitStoreWrite(t, st, "index.md", "# index\n")
	if _, err := st.Land(Landing{Message: "Add index", Paths: []string{filepath.Join(st.Cfg.Data, "index.md")}}); err != nil {
		t.Fatal(err)
	}
	st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	text := "# moved\n"
	if _, err := st.LandSequence(t.Context(), Landing{User: "alice", Message: "Move", Writes: []storage.Write{
		{Rel: "moved.md", Text: &text}, {Rel: "index.md"},
	}}, sequenceIntentMoveSays()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(st.StatePath(sequencesFolder)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf(".zone/sequences: %v, want none", err)
	}
}
