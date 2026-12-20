package store

// The start's refusals (design 3.2 as settled in 13.2): a part whose
// file isn't as recorded, or whose store is gone, noted left and logged,
// never tried again; an intent of a format not known kept as it is; what
// it can't tell (a git error, no history) kept, nothing taken away; the
// open sequences that can't be listed refuse the start.

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// finishRefusedStart: finishStart, what it logged.
func finishRefusedStart(t *testing.T, st *Store) string {
	t.Helper()
	return finishStderr(t, func() { finishStart(t, st) })
}

// finishRefusedNoWhy: the reason the start logs for a part left in a
// store still the wiki's with no reason noted (an intent written before
// reasons were, or a file not as recorded).
const finishRefusedNoWhy = "no reason noted: a file not as recorded or a write that failed"

// finishRefusedLeft: that two starts of st each note the intent's parts
// as states, log the part in the store key left with why, naming rel
// once, and leave r as it was.
func finishRefusedLeft(t *testing.T, st *Store, r *repo, states []string, key, why, rel string) {
	t.Helper()
	before := routedRepoState(t, r)
	for range 2 {
		log := finishRefusedStart(t, st)
		dir, f := sequenceIntentOf(t, st)
		if !slices.Equal(sequenceIntentStates(f), states) {
			t.Errorf("intent %+v, want %v", f.Parts, states)
		}
		want := fmt.Sprintf("A sequence %s has its part in the store %q left (%s, never tried again), kept for an admin (check both stores before taking anything away)", filepath.Base(dir), key, why)
		if strings.Count(log, want) != 1 || strings.Count(log, rel) != 1 {
			t.Errorf("log %q, want %q once and %s once", log, want, rel)
		}
		if routedRepoState(t, r) != before {
			t.Errorf("the start changed %s", key)
		}
	}
}

// main's loss pending, main/index.md edited while Zonewiki was stopped:
// the start notes it left, logs it and keeps the edit and the intent,
// writing no pairing; the next start lands it no more.
func TestFinishSequencesLeftWhenFileChanged(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	dir := finishKilledAt(t, st, StepPart)
	if err := os.WriteFile(filepath.Join(main.dir(), "index.md"), []byte("# edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	finishRefusedLeft(t, st, main, []string{partLanded, partLeft}, "main", finishRefusedNoWhy, "main/index.md")
	if sequenceFile(main, "main/index.md") != "# edited\n" {
		t.Error("main's edited page taken away")
	}
	if _, ok := st.MovePairingOf("dev", movePairingHead(dev), filepath.Base(dir)); ok {
		t.Error("a pairing written for a move left")
	}
}

// dev's gain pending, dev/moved.md made by hand while stopped: the
// start notes it left with main's loss after it (in one write), lands
// nothing after it, main's page stays.
func TestFinishSequencesLeftGainLeavesItsLosses(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	st.Steps = func(step Step, _ Landing) error {
		if step == StepPart && sequenceFile(dev, "dev/moved.md") == "" {
			return errors.New("killed")
		}
		return nil
	}
	_, _ = st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{
		routedText("main/a.md", "a\n"), {Rel: "main/index.md"}, routedText("dev/moved.md", "# main\n"),
	}, Expect: []storage.Expect{{Rel: "main/index.md", At: sequenceIntentStamp(t, st, "main/index.md")}, {Rel: "dev/moved.md"}}}, sequenceSays(SequenceMove))
	if err := os.WriteFile(filepath.Join(dev.dir(), "moved.md"), []byte("dev's\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	finishRefusedLeft(t, st, main, []string{partLanded, partLeft, partLeft}, "dev", finishRefusedNoWhy, "dev/moved.md")
	if _, f := sequenceIntentOf(t, st); f.Parts[2].Why != whyGainFailed {
		t.Errorf("intent %+v, want main's loss noted as maybe the only copy", f.Parts)
	}
	if sequenceFile(main, "main/index.md") != "# main\n" || sequenceFile(dev, "dev/moved.md") != "dev's\n" {
		t.Error("main's page or dev's own file touched")
	}
}

// main's loss pending in a store no longer one of the wiki's (its key
// rewritten to ops): noted left, logged as such, nothing landed.
func TestFinishSequencesLeftWhenStoreGone(t *testing.T) {
	st, main, _, _ := routedStore(t)
	dir := finishKilledAt(t, st, StepPart)
	finishRewrite(t, dir, `"store": "main"`, `"store": "ops"`)
	finishRefusedLeft(t, st, main, []string{partLanded, partLeft}, "ops", "its store no longer the wiki's", "main/index.md")
	if sequenceFile(main, "main/index.md") != "# main\n" {
		t.Error("main's page taken away")
	}
}

// An intent.json of a format the start doesn't know: its folder kept
// byte for byte, one log line, main untouched.
func TestFinishSequencesUnknownFormatKept(t *testing.T) {
	st, main, _, _ := routedStore(t)
	dir := finishKilledAt(t, st, StepPart)
	finishRewrite(t, dir, `"format": 1`, `"format": 2`)
	snap, before := finishSnapshot(t, st), routedRepoState(t, main)
	log := finishRefusedStart(t, st)
	if !maps.EqualFunc(finishSnapshot(t, st), snap, bytes.Equal) || routedRepoState(t, main) != before {
		t.Error("the start changed the intent or main")
	}
	if strings.Count(log, "A sequence") != 1 || !strings.Contains(log, "format 2") {
		t.Errorf("log %q, want one line naming the format 2", log)
	}
}

// What the start can't tell it keeps byte for byte, taking nothing
// away: with no history (Caps.History off) an intent stopped before part
// 1 (else removed) and one whose loss is pending (else landed); dev's
// head unreadable where part 1 is in place, not noted. Told again (the
// history back), the start finishes each as it would have.
func TestFinishSequencesCannotTellKeepsIntent(t *testing.T) {
	for _, c := range []struct {
		name  string
		stop  func(t *testing.T, st *Store, dev *repo) (mend func())
		moved bool
		says  string
	}{
		{"no history, part 1 not landed", func(t *testing.T, st *Store, _ *repo) func() {
			finishKilledAt(t, st, StepIntent)
			st.Cfg.Caps.History = false
			return func() { st.Cfg.Caps.History = true }
		}, false, "no history"},
		{"no history, loss pending", func(t *testing.T, st *Store, _ *repo) func() {
			finishKilledAt(t, st, StepPart)
			st.Cfg.Caps.History = false
			return func() { st.Cfg.Caps.History = true }
		}, true, "no history"},
		{"git error", func(t *testing.T, st *Store, dev *repo) func() {
			var snap map[string][]byte
			st.Steps = func(step Step, l Landing) error {
				switch {
				case step == StepTell && strings.HasPrefix(l.Message, "dev gains"):
					snap = finishSnapshot(t, st)
				case step == StepPart:
					return errors.New("killed")
				}
				return nil
			}
			_, _ = st.LandSequence(t.Context(), sequenceIntentMove(t, st), sequenceIntentMoveSays())
			finishRestore(t, st, snap)
			ref := strings.TrimSpace(dev.RunGit("rev-parse", "--path-format=absolute", "--git-path", "HEAD").Stdout)
			good, err := os.ReadFile(ref)
			if err == nil {
				err = os.WriteFile(ref, []byte("not a ref\n"), 0o644)
			}
			if err != nil {
				t.Fatal(err)
			}
			return func() {
				if err := os.WriteFile(ref, good, 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}, true, "its commit can't be told"},
	} {
		t.Run(c.name, func(t *testing.T) {
			st, main, dev, _ := routedStore(t)
			mend := c.stop(t, st, dev)
			snap, before := finishSnapshot(t, st), routedRepoState(t, main)
			log := finishRefusedStart(t, st)
			if !maps.EqualFunc(finishSnapshot(t, st), snap, bytes.Equal) || routedRepoState(t, main) != before {
				t.Error("the start changed the intent or main")
			}
			if strings.Count(log, "A sequence") != 1 || !strings.Contains(log, c.says) {
				t.Errorf("log %q, want one line saying %q", log, c.says)
			}
			mend()
			finishStart(t, st)
			if len(sequenceIntentDirs(t, st)) != 0 || (sequenceFile(main, "main/index.md") == "") != c.moved {
				t.Errorf("told again: intents %v, main's page %q; want none, moved %v", sequenceIntentDirs(t, st), sequenceFile(main, "main/index.md"), c.moved)
			}
		})
	}
}

// .zone/sequences that can't be listed (a file there, as root too): the
// start's finish answers its error, nothing taken away; listed again,
// the move is finished.
func TestFinishSequencesReadDirErrorRefuses(t *testing.T) {
	st, main, _, _ := routedStore(t)
	finishKilledAt(t, st, StepPart)
	top := st.StatePath(sequencesFolder)
	if err := os.Rename(top, top+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(top, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	st.Steps = nil
	if err := st.FinishSequences(t.Context()); err == nil || !strings.Contains(err.Error(), "can't be listed") {
		t.Errorf("%v, want the listing refused", err)
	}
	if sequenceFile(main, "main/index.md") != "# main\n" {
		t.Error("main's page taken away")
	}
	if err := os.Remove(top); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(top+".aside", top); err != nil {
		t.Fatal(err)
	}
	finishStart(t, st)
	if sequenceFile(main, "main/index.md") != "" || len(sequenceIntentDirs(t, st)) != 0 {
		t.Error("listed again, the move isn't finished")
	}
}

// A move stopped after its pairing was written, its intent still there
// (every part noted): the start rebuilds the same pairing from the
// intent, counts it done (no fs.ErrExist) and removes the intent; the
// pairing's bytes as written once.
func TestFinishSequencesPairingWrittenThenStopDone(t *testing.T) {
	st, _, _, _ := routedStore(t)
	var snap map[string][]byte
	st.Steps = func(step Step, l Landing) error {
		if step == StepPart && strings.HasPrefix(l.Message, "main loses") {
			snap = finishSnapshot(t, st)
		}
		return nil
	}
	if _, err := st.LandSequence(t.Context(), sequenceIntentMove(t, st), sequenceIntentMoveSays()); err != nil {
		t.Fatal(err)
	}
	path := st.StatePath(movesFolder, string(snap[""])+".json")
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	finishRestoreIntent(t, st, snap)
	if log := finishRefusedStart(t, st); strings.Contains(log, "A sequence") {
		t.Errorf("log %q, want nothing kept", log)
	}
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
		t.Errorf("intents %v, want none", dirs)
	}
	if now, err := os.ReadFile(path); err != nil || !bytes.Equal(now, written) {
		t.Errorf("pairing %q (%v), want as written once %q", now, err, written)
	}
}

// A loss of main/index.md and main/b.md, killed after b.md was taken
// away and before index.md (as a kill inside its landing leaves it):
// b.md, already as the loss leaves it, counts as done, index.md as read
// is landed, b.md's removal committed with it; the intent closed,
// nothing left.
func TestFinishSequencesHalfDoneLossFinished(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	if _, err := st.LandWrites(t.Context(), Landing{Message: "Add b", Writes: []storage.Write{routedText("main/b.md", "b\n")}}); err != nil {
		t.Fatal(err)
	}
	st.Steps = func(step Step, _ Landing) error {
		if step == StepPart {
			return errors.New("killed")
		}
		return nil
	}
	_, _ = st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{
		{Rel: "main/index.md"}, {Rel: "main/b.md"}, routedText("dev/moved.md", "# main\n"),
	}, Expect: []storage.Expect{{Rel: "main/index.md", At: sequenceIntentStamp(t, st, "main/index.md")},
		{Rel: "main/b.md", At: sequenceIntentStamp(t, st, "main/b.md")}, {Rel: "dev/moved.md"}}}, sequenceSays(SequenceMove))
	if err := os.Remove(filepath.Join(main.dir(), "b.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(main.dir(), "other.md"), []byte("other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, f := sequenceIntentOf(t, st)
	if log := finishRefusedStart(t, st); strings.Contains(log, "A sequence") {
		t.Errorf("log %q, want the sequence finished", log)
	}
	if sequenceFile(main, "main/index.md") != "" || sequenceFile(dev, "dev/moved.md") != "# main\n" || len(sequenceIntentDirs(t, st)) != 0 {
		t.Error("the half-done loss isn't finished")
	}
	finishCommitted(t, main, f.ID, "?? other.md\n")
}

// A gain in main that moves main/a.md to main/c.md with a new text and
// puts main/d.md, killed after the move and before d.md: a.md, gone as
// the move leaves it, counts as done with c.md (not "changed
// meanwhile"), d.md is landed, the move committed with it.
func TestFinishSequencesHalfDoneMoveWithTextFinished(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	if _, err := st.LandWrites(t.Context(), Landing{Message: "Add a", Writes: []storage.Write{routedText("main/a.md", "a\n")}}); err != nil {
		t.Fatal(err)
	}
	st.Steps = func(step Step, _ Landing) error {
		if step == StepPart {
			return errors.New("killed")
		}
		return nil
	}
	c := "c\n"
	_, _ = st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{
		routedText("dev/moved.md", "# main\n"), {Rel: "main/c.md", From: "main/a.md", Text: &c}, routedText("main/d.md", "d\n"),
	}, Expect: []storage.Expect{{Rel: "main/a.md", At: sequenceIntentStamp(t, st, "main/a.md")}, {Rel: "main/d.md"}}}, sequenceSays(SequenceMove))
	_, f := sequenceIntentOf(t, st)
	if !slices.Equal(sequenceIntentStates(f), []string{partLanded, partPending}) || f.Parts[1].Store != "main" {
		t.Fatalf("intent %+v, want dev landed, main pending", f.Parts)
	}
	if err := os.WriteFile(filepath.Join(main.dir(), "c.md"), []byte(c), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(main.dir(), "a.md")); err != nil {
		t.Fatal(err)
	}
	if log := finishRefusedStart(t, st); strings.Contains(log, "A sequence") {
		t.Errorf("log %q, want the sequence finished", log)
	}
	if sequenceFile(main, "main/d.md") != "d\n" || sequenceFile(dev, "dev/moved.md") != "# main\n" || len(sequenceIntentDirs(t, st)) != 0 {
		t.Error("the half-done move isn't finished")
	}
	finishCommitted(t, main, f.ID, "")
}

// A loss whose files now lie in another store's folder (a layout
// change: its rels routed to dev): noted left with its own reason, one
// line each start, nothing landed; a later start logs the reason it was
// left for, also once its files are in its store again.
func TestFinishSequencesLeftWhenFilesMovedStore(t *testing.T) {
	st, main, _, _ := routedStore(t)
	dir := finishKilledAt(t, st, StepPart)
	finishRewrite(t, dir, `"main/index.md"`, `"dev/index.md"`)
	finishRefusedLeft(t, st, main, []string{partLanded, partLeft}, "main", "its files no longer in its store", "dev/index.md")
	finishRewrite(t, dir, `"dev/index.md"`, `"main/index.md"`)
	finishRefusedLeft(t, st, main, []string{partLanded, partLeft}, "main", "its files no longer in its store", "main/index.md")
}

// A move whose loss takes along main/extra.md (Also: written above the
// store, uncommitted), killed before the loss: its part file records
// extra.md as a rel like its writes, so the start lands the loss with
// extra.md in its version, not left as a file of another store.
func TestFinishSequencesLossWithAlsoFinished(t *testing.T) {
	st, main, _, _ := routedStore(t)
	extra := filepath.Join(main.dir(), "extra.md")
	if err := os.WriteFile(extra, []byte("extra\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st.Steps = func(step Step, _ Landing) error {
		if step == StepPart {
			return errors.New("killed")
		}
		return nil
	}
	l := sequenceIntentMove(t, st)
	l.Also = []string{extra}
	_, _ = st.LandSequence(t.Context(), l, sequenceIntentMoveSays())
	_, f := sequenceIntentOf(t, st)
	if log := finishRefusedStart(t, st); strings.Contains(log, "A sequence") {
		t.Errorf("log %q, want the sequence finished", log)
	}
	if sequenceFile(main, "main/index.md") != "" || len(sequenceIntentDirs(t, st)) != 0 {
		t.Error("the loss isn't finished")
	}
	finishCommitted(t, main, f.ID, "")
}
