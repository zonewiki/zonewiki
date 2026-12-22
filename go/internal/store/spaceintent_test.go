package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
)

// spaceIntentWrite: a space's intent from old to new written by alice
// (Share… from a private key, else Make private), its space file a title; fatal where it is refused.
func spaceIntentWrite(t *testing.T, st *Store, old, new storage.StoreKey) SpaceIntent {
	t.Helper()
	dir := SpacePrivate
	if privateKey(old) {
		dir = SpaceShare
	}
	si, err := st.WriteSpaceIntent(SpaceIntent{User: "alice", Old: old, New: new, Direction: dir, File: json.RawMessage(`{"title":"Journal"}`)})
	if err != nil {
		t.Fatal(err)
	}
	return si
}

// spaceIntentCompact: raw without its spaces (the intent is written
// indented).
func spaceIntentCompact(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var b bytes.Buffer
	if err := json.Compact(&b, raw); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// spaceIntentLand: text written to rel by alice (LandWrites).
func spaceIntentLand(t *testing.T, st *Store, rel string) error {
	t.Helper()
	_, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Write " + rel, AsksNoRoom: true, Writes: []storage.Write{routedText(rel, "# x\n")}})
	return err
}

// spaceIntentFileAt: a hand-written intent.json of the folder id with
// text.
func spaceIntentFileAt(t *testing.T, st *Store, id, text string) {
	t.Helper()
	dir := st.StatePath(sequencesFolder, id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "intent.json"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A space's intent reads back as written at each stage (its own read,
// no parts), listed by OpenSequences with its keys and stage, forward
// only; the start of the sequences leaves it as it is; it is removed
// only at the stage "own"; no task move's call takes it for its own.
func TestSpaceIntentRoundTripPerStage(t *testing.T) {
	st, _, _, _ := routedStore(t)
	si := spaceIntentWrite(t, st, "dev", "~/alice/plans")
	if si.ID == "" || si.At == "" || si.Stage != SpaceStageStart {
		t.Fatalf("written %+v", si)
	}
	dir := st.StatePath(sequencesFolder, si.ID)
	if fi, err := os.Stat(filepath.Join(dir, "intent.json")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("intent.json: %v, %v", fi, err)
	}
	for _, stage := range spaceStages {
		if err := st.StageSpaceIntent(si.ID, stage); err != nil {
			t.Fatalf("%q: %v", stage, err)
		}
		if err := st.FinishSequences(t.Context()); err != nil {
			t.Fatal(err)
		}
		got, err := st.SpaceIntentNow(si.ID)
		want := si
		want.Stage = stage
		if err != nil || got.ID != want.ID || got.User != "alice" || got.At != want.At || got.Old != "dev" || got.New != "~/alice/plans" ||
			got.Direction != SpacePrivate || spaceIntentCompact(t, got.File) != `{"title":"Journal"}` || got.Stage != stage {
			t.Errorf("%q: read %+v, %v, want %+v", stage, got, err, want)
		}
		open, err := st.OpenSequences()
		if err != nil || len(open) != 1 || open[0].Kind != SequenceSpace || open[0].Unreadable || !slices.Equal(open[0].Rename, []string{"dev", "~/alice/plans"}) || open[0].Stage != stage || len(open[0].Parts) != 0 {
			t.Errorf("%q: listed %+v, %v", stage, open, err)
		}
		if stage != SpaceStageOwn {
			if err := st.RemoveSpaceIntent(si.ID); err == nil {
				t.Errorf("%q: removed before its stage own", stage)
			}
		}
	}
	if err := st.StageSpaceIntent(si.ID, SpaceStageRenamed); err == nil {
		t.Error("staged back from own to renamed")
	}
	if err := st.CloseGivenBack(si.ID); err == nil {
		t.Error("closed as a task move's")
	}
	if err := st.GiveBack(si.ID, []string{"t1"}, true); err == nil {
		t.Error("given back as a task move's")
	}
	if err := st.RemoveSpaceIntent(si.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("its folder after removal: %v", err)
	}
}

// A space's intent not whole (a field missing or not known, a stage not
// known), or an intent.json whose kind can't be read, is missing or is
// none known, refuses every landing and sequence as unread, is listed
// Unreadable, named by SequencesNaming as unread, and the start keeps
// it; so does a folder of the sequences that can't be listed.
func TestSpaceIntentUnreadRefuses(t *testing.T) {
	for name, text := range map[string]string{
		"cut":        `{"format": 1, "id": "00000000000000bb", "kind": "space", "rename": ["dev"`,
		"no rename":  `{"format": 1, "id": "00000000000000bb", "kind": "space", "user": "alice", "at": "", "direction": "share", "file": {}, "stage": ""}`,
		"field":      `{"format": 1, "id": "00000000000000bb", "kind": "space", "user": "alice", "at": "", "rename": ["dev", "~/alice/plans"], "direction": "private", "file": {}, "stage": "", "more": 1}`,
		"stage":      `{"format": 1, "id": "00000000000000bb", "kind": "space", "user": "alice", "at": "", "rename": ["dev", "~/alice/plans"], "direction": "private", "file": {}, "stage": "later"}`,
		"other id":   `{"format": 1, "id": "00000000000000cc", "kind": "space", "user": "alice", "at": "", "rename": ["dev", "~/alice/plans"], "direction": "private", "file": {}, "stage": ""}`,
		"no json":    `not json`,
		"empty":      `{}`,
		"null":       `null`,
		"other kind": `{"format": 1, "id": "00000000000000bb", "kind": "spaces", "user": "alice", "at": "", "rename": ["dev", "~/alice/plans"], "direction": "private", "file": {}, "stage": ""}`,
		"direction":  `{"format": 1, "id": "00000000000000bb", "kind": "space", "user": "alice", "at": "", "rename": ["dev", ""], "direction": "burn", "erase": {}, "stage": ""}`,
		"erased":     `{"format": 1, "id": "00000000000000bb", "kind": "space", "user": "alice", "at": "", "rename": ["dev", "~/alice/plans"], "direction": "private", "file": {}, "erase": {}, "stage": ""}`,
		"new format": `{"format": 2, "id": "00000000000000bb", "kind": "space", "user": "alice", "at": "", "rename": ["dev", "~/alice/plans"], "direction": "private", "file": {}, "stage": ""}`,
	} {
		t.Run(name, func(t *testing.T) {
			st, main, dev, _ := routedStore(t)
			spaceIntentFileAt(t, st, "00000000000000bb", text)
			if err := spaceIntentLand(t, st, "main/p.md"); !errors.Is(err, storage.ErrSequenceUnread) {
				t.Errorf("a write in main answers %v, want unread", err)
			}
			sequenceWaitsRefused(t, st, main, dev, storage.ErrSequenceUnread)
			if err := st.SequencesNaming("plans"); !errors.Is(err, storage.ErrSequenceUnread) {
				t.Errorf("SequencesNaming answers %v, want unread", err)
			}
			if open, err := st.OpenSequences(); err != nil || len(open) != 1 || !open[0].Unreadable {
				t.Errorf("listed %+v, %v", open, err)
			}
			if err := st.FinishSequences(t.Context()); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(st.StatePath(sequencesFolder, "00000000000000bb", "intent.json")); err != nil {
				t.Errorf("the start took it away: %v", err)
			}
		})
	}
	t.Run("folder", func(t *testing.T) {
		st, _, _, _ := routedStore(t)
		top := st.StatePath(sequencesFolder)
		if err := os.MkdirAll(filepath.Dir(top), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(top, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := spaceIntentLand(t, st, "main/p.md"); !errors.Is(err, storage.ErrSequenceUnread) {
			t.Errorf("a write in main answers %v, want unread", err)
		}
		if err := st.SequencesNaming("plans"); !errors.Is(err, storage.ErrSequenceUnread) {
			t.Errorf("SequencesNaming answers %v, want unread", err)
		}
		if _, err := st.WriteSpaceIntent(SpaceIntent{User: "alice", Old: "dev", New: "~/alice/plans", Direction: SpacePrivate, File: json.RawMessage(`{}`)}); err == nil {
			t.Error("an intent written beside sequences that can't be listed")
		}
	})
}

// While a space's intent from dev is open a write in dev is refused at
// every stage, nothing written; a write in main lands; once the intent
// is removed dev takes writes again.
func TestSpaceIntentHoldsTheOldKey(t *testing.T) {
	st, _, dev, _ := routedStore(t)
	si := spaceIntentWrite(t, st, "dev", "~/alice/plans")
	for _, stage := range spaceStages {
		if err := st.StageSpaceIntent(si.ID, stage); err != nil {
			t.Fatal(err)
		}
		before := routedRepoState(t, dev)
		err := spaceIntentLand(t, st, "dev/p.md")
		if re, ok := refusal.RefusalOf(err); !errors.Is(err, storage.ErrSpaceMoving) || !ok || re.Kind != refusal.RefusedConflict || err.Error() != msgSpaceMovingText {
			t.Errorf("%q: a write in dev answers %v, want refused as the conflict %q", stage, err, msgSpaceMovingText)
		}
		if routedRepoState(t, dev) != before {
			t.Errorf("%q: the refused write wrote in dev", stage)
		}
	}
	if err := spaceIntentLand(t, st, "main/p.md"); err != nil {
		t.Errorf("a write in main: %v", err)
	}
	if err := st.RemoveSpaceIntent(si.ID); err != nil {
		t.Fatal(err)
	}
	if err := spaceIntentLand(t, st, "dev/p.md"); err != nil {
		t.Errorf("a write in dev after the move: %v", err)
	}
}

// While a space's intent from ~/alice/journal to plans (both listed,
// neither made) is open, a write to either makes no store and lands
// nothing: refused at the start, and plans still made by no write
// after "renamed" (the rename's to place it); a write to dev makes its
// store as before.
func TestSpaceIntentMakesNoStore(t *testing.T) {
	st := firstWriteStore(t, true)
	si := spaceIntentWrite(t, st, "~/alice/journal", "plans")
	check := func(stage string) {
		t.Helper()
		for _, rel := range []string{"~/alice/journal/p.md", "plans/p.md"} {
			if _, err := firstWriteLand(t, st, rel, "# p\n"); !errors.Is(err, storage.ErrSpaceMoving) {
				t.Errorf("%q: %s answers %v, want refused", stage, rel, err)
			}
			if _, err := os.Lstat(filepath.Join(st.Cfg.Data, filepath.FromSlash(filepath.Dir(rel)))); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("%q: %s: its folder is there: %v", stage, rel, err)
			}
		}
		if keys := takeFolderKeys(st); slices.Contains(keys, "plans") || slices.Contains(keys, "~/alice/journal") {
			t.Errorf("%q: keys %q", stage, keys)
		}
		firstWriteTmpEmpty(t, st)
	}
	check(SpaceStageStart)
	spaceIntentStagedTo(t, st, si.ID, SpaceStageRenamed)
	check(SpaceStageRenamed)
	if _, err := firstWriteLand(t, st, "dev/p.md", "# p\n"); err != nil {
		t.Errorf("a write to dev: %v", err)
	}
}

// A write in the key a space's intent moves to is refused before the
// stage "renamed" (at "start" and "files", the spaces' files written but
// not yet taken up) and lands from it on (the space's own commit, step 4).
func TestSpaceIntentHoldsTheNewKeyUntilRenamed(t *testing.T) {
	st, _, dev, _ := routedStore(t)
	si := spaceIntentWrite(t, st, "~/alice/journal", "dev")
	before := routedRepoState(t, dev)
	for _, stage := range []string{SpaceStageStart, SpaceStageFiles} {
		spaceIntentStagedTo(t, st, si.ID, stage)
		if err := spaceIntentLand(t, st, "dev/p.md"); !errors.Is(err, storage.ErrSpaceMoving) {
			t.Errorf("a write in dev at the stage %q answers %v, want refused", stage, err)
		}
		if routedRepoState(t, dev) != before {
			t.Errorf("the refused write at the stage %q wrote in dev", stage)
		}
	}
	spaceIntentStagedTo(t, st, si.ID, SpaceStageRenamed)
	if err := spaceIntentLand(t, st, "dev/p.md"); err != nil {
		t.Errorf("a write in dev after renamed: %v", err)
	}
}

// A move across stores naming either key of an open space's intent is
// refused at every stage, nothing written; one naming neither lands.
func TestSpaceIntentRefusesASequence(t *testing.T) {
	for _, keys := range [][2]storage.StoreKey{{"dev", "~/alice/plans"}, {"~/alice/plans", "dev"}} {
		st, main, dev, _ := routedStore(t)
		si := spaceIntentWrite(t, st, keys[0], keys[1])
		for _, stage := range spaceStages {
			if err := st.StageSpaceIntent(si.ID, stage); err != nil {
				t.Fatal(err)
			}
			sequenceWaitsRefused(t, st, main, dev, storage.ErrSpaceMoving)
		}
	}
	st, _, _, _ := routedStore(t)
	spaceIntentWrite(t, st, "~/alice/journal", "plans")
	l, seq := sequenceWaitsMove(t, st, "index", "again")
	if _, err := st.LandSequence(t.Context(), l, seq); err != nil {
		t.Errorf("a move naming neither key: %v", err)
	}
}

// SequencesNaming refuses a key a part of an open sequence lands in (a
// move stopped after its first part, any state) or a space's intent
// renames from or to, and lets another go; a second space's intent
// naming a key so held is refused, nothing written.
func TestSpaceIntentSequencesNaming(t *testing.T) {
	st, _, _, _ := routedStore(t)
	if _, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Add d", Writes: []storage.Write{routedText("dev/d.md", "# d\n")}}); err != nil {
		t.Fatal(err)
	}
	ctx := sequenceIntentCancelAt(t, st, StepPart, 1)
	if _, err := st.LandSequence(ctx, sequenceIntentMove(t, st), sequenceIntentMoveSays()); !errors.Is(err, context.Canceled) {
		t.Fatalf("the move answers %v, want stopped", err)
	}
	st.Steps = nil
	for _, key := range []storage.StoreKey{"main", "dev"} {
		if err := st.SequencesNaming("x", key); !errors.Is(err, storage.ErrSequencePending) {
			t.Errorf("%s: %v, want refused as pending", key, err)
		}
	}
	if err := st.SequencesNaming("plans", "~/alice/journal"); err != nil {
		t.Errorf("keys no intent names: %v", err)
	}
	if _, err := st.WriteSpaceIntent(SpaceIntent{User: "alice", Old: "dev", New: "~/alice/plans", Direction: SpacePrivate, File: json.RawMessage(`{}`)}); !errors.Is(err, storage.ErrSequencePending) {
		t.Errorf("a space's intent from dev answers %v, want refused", err)
	}
	spaceIntentWrite(t, st, "~/alice/journal", "plans")
	for _, key := range []storage.StoreKey{"plans", "~/alice/journal"} {
		if err := st.SequencesNaming(key); !errors.Is(err, storage.ErrSpaceMoving) {
			t.Errorf("%s: %v, want refused as a space's", key, err)
		}
	}
	if _, err := st.WriteSpaceIntent(SpaceIntent{User: "alice", Old: "plans", New: "~/alice/plans", Direction: SpacePrivate, File: json.RawMessage(`{}`)}); !errors.Is(err, storage.ErrSpaceMoving) {
		t.Errorf("a second space's intent from plans answers %v, want refused", err)
	}
	if es, _ := os.ReadDir(st.StatePath(sequencesFolder)); len(es) != 2 {
		t.Errorf("intents %v, want the move's and the space's", es)
	}
}

// A space's intent not whole, naming main, or whose keys don't go the
// way its direction says (Share: private to shared, Make private: shared
// to private) is refused before anything is written.
func TestSpaceIntentWriteRefusesNotWhole(t *testing.T) {
	for _, si := range []SpaceIntent{
		{User: "alice", Old: "dev", New: "dev", Direction: SpaceShare, File: json.RawMessage(`{}`)},
		{User: "alice", Old: "dev", New: "", Direction: SpaceShare, File: json.RawMessage(`{}`)},
		{User: "alice", Old: "dev", New: "../../x", Direction: SpaceShare, File: json.RawMessage(`{}`)},
		{User: "alice", Old: "~/alice", New: "dev", Direction: SpaceShare, File: json.RawMessage(`{}`)},
		{User: "", Old: "dev", New: "~/alice/plans", Direction: SpacePrivate, File: json.RawMessage(`{}`)},
		{User: "alice", Old: "dev", New: "~/alice/plans", Direction: "sideways", File: json.RawMessage(`{}`)},
		{User: "alice", Old: "dev", New: "~/alice/plans", Direction: SpacePrivate, File: json.RawMessage(`{`)},
		{User: "alice", Old: "dev", New: "~/alice/plans", Direction: SpacePrivate},
		{User: "alice", Old: "dev", New: "~/alice/plans", Direction: SpacePrivate, File: json.RawMessage(`{}`), Stage: SpaceStageRenamed},
		{User: "alice", Old: "main", New: "~/alice/x", Direction: SpacePrivate, File: json.RawMessage(`{}`)},
		{User: "alice", Old: "~/alice/x", New: "main", Direction: SpaceShare, File: json.RawMessage(`{}`)},
		{User: "alice", Old: "dev", New: "plans", Direction: SpaceShare, File: json.RawMessage(`{}`)},
		{User: "alice", Old: "dev", New: "~/alice/plans", Direction: SpaceShare, File: json.RawMessage(`{}`)},
		{User: "alice", Old: "~/alice/journal", New: "plans", Direction: SpacePrivate, File: json.RawMessage(`{}`)},
		{User: "alice", Old: "~/alice/journal", New: "~/bob/journal", Direction: SpaceShare, File: json.RawMessage(`{}`)},
	} {
		st, _, _, _ := routedStore(t)
		if _, err := st.WriteSpaceIntent(si); err == nil {
			t.Errorf("%+v written", si)
		}
		if _, err := os.Stat(st.StatePath(sequencesFolder)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%+v: the sequences' folder: %v", si, err)
		}
	}
}

// A part sequence's intent of the format before the space's kind reads
// as before (OpenSequences lists its parts); one whose part file can't
// be read refuses moves (openLosses), not a write in a store no space
// moves (spaceWaits reads only what may be a space's).
func TestSpaceIntentOlderFormatReads(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	openSequenceWrite(t, st, "aaaaaaaaaaaaaaaa", [2]string{partLanded, partPending})
	open, err := st.OpenSequences()
	if err != nil || len(open) != 1 || open[0].Kind != "tag" || open[0].Unreadable || len(open[0].Parts) != 2 || open[0].Rename != nil {
		t.Fatalf("listed %+v, %v", open, err)
	}
	if err := os.Remove(filepath.Join(st.StatePath(sequencesFolder, "aaaaaaaaaaaaaaaa"), "part-2.json")); err != nil {
		t.Fatal(err)
	}
	if err := spaceIntentLand(t, st, "main/p.md"); err != nil {
		t.Errorf("a write in main beside a part file not there: %v", err)
	}
	sequenceWaitsRefused(t, st, main, dev, storage.ErrSequenceUnread)
}

// spaceIntentLandOnDisk: dev/q.md written on disk by hand, then landed
// by alice as one of the Landing's Paths, or as its Also; dev's state
// with the file written, before the landing.
func spaceIntentLandOnDisk(t *testing.T, st *Store, dev *repo, also bool) (string, error) {
	t.Helper()
	p := filepath.Join(st.Cfg.Data, "dev", "q.md")
	if err := os.WriteFile(p, []byte("# q\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := routedRepoState(t, dev)
	l := Landing{User: "alice", Message: "Write dev/q.md", AsksNoRoom: true, Paths: []string{p}}
	if also {
		l = Landing{User: "alice", Message: "Write dev/q.md", AsksNoRoom: true, Also: []string{p}}
	}
	_, err := st.LandWrites(t.Context(), l)
	return before, err
}

// A file written on disk in a key an open space's intent holds (the
// old at any stage, the new before "renamed") is refused as its Also
// and as its Paths, nothing committed; the new takes it from "renamed".
func TestSpaceIntentHoldsFilesOnDisk(t *testing.T) {
	for _, also := range []bool{true, false} {
		for _, old := range []bool{true, false} {
			st, _, dev, _ := routedStore(t)
			keys := [2]storage.StoreKey{"~/alice/journal", "dev"}
			if old {
				keys = [2]storage.StoreKey{"dev", "~/alice/plans"}
			}
			si := spaceIntentWrite(t, st, keys[0], keys[1])
			before, err := spaceIntentLandOnDisk(t, st, dev, also)
			if !errors.Is(err, storage.ErrSpaceMoving) {
				t.Errorf("also %v, old %v: answers %v, want refused", also, old, err)
			}
			if routedRepoState(t, dev) != before {
				t.Errorf("also %v, old %v: the refused landing committed in dev", also, old)
			}
			spaceIntentStagedTo(t, st, si.ID, SpaceStageRenamed)
			if _, err := spaceIntentLandOnDisk(t, st, dev, also); old != errors.Is(err, storage.ErrSpaceMoving) || !old && err != nil {
				t.Errorf("also %v, old %v: after renamed answers %v", also, old, err)
			}
		}
	}
}

// spaceIntentTaskWrite: a write of dev/tasks.md alone handed to
// LandSequence, as a task write is (one store, no sequence cut).
func spaceIntentTaskWrite(t *testing.T, st *Store) error {
	t.Helper()
	_, err := st.LandSequence(t.Context(), Landing{User: "alice", Message: "Write dev/tasks.md", AsksNoRoom: true,
		Writes: []storage.Write{routedText("dev/tasks.md", "- [ ] t\n")}}, sequenceSays(SequenceTasks))
	return err
}

// A write in one store handed to LandSequence takes LandWrites' rule:
// in the new key refused before "renamed" and landed from it on, in the
// old refused at every stage.
func TestSpaceIntentOneStoreSequence(t *testing.T) {
	st, _, _, _ := routedStore(t)
	si := spaceIntentWrite(t, st, "~/alice/journal", "dev")
	if err := spaceIntentTaskWrite(t, st); !errors.Is(err, storage.ErrSpaceMoving) {
		t.Errorf("in the new key before renamed: %v, want refused", err)
	}
	spaceIntentStagedTo(t, st, si.ID, SpaceStageRenamed)
	if err := spaceIntentTaskWrite(t, st); err != nil {
		t.Errorf("in the new key after renamed: %v", err)
	}
	st, _, _, _ = routedStore(t)
	si = spaceIntentWrite(t, st, "dev", "~/alice/plans")
	for _, stage := range spaceStages {
		if err := st.StageSpaceIntent(si.ID, stage); err != nil {
			t.Fatal(err)
		}
		if err := spaceIntentTaskWrite(t, st); !errors.Is(err, storage.ErrSpaceMoving) {
			t.Errorf("in the old key at %q: %v, want refused", stage, err)
		}
	}
}

// A space's intent goes one stage at a time: "" never straight to "own".
func TestSpaceIntentStageSkipRefused(t *testing.T) {
	st, _, _, _ := routedStore(t)
	si := spaceIntentWrite(t, st, "dev", "~/alice/plans")
	if err := st.StageSpaceIntent(si.ID, SpaceStageOwn); err == nil {
		t.Error("staged from the start straight to own")
	}
	if got, err := st.SpaceIntentNow(si.ID); err != nil || got.Stage != SpaceStageStart {
		t.Errorf("after the skip: %+v, %v", got, err)
	}
}

// A file in .zone/sequences is no sequence: skipped, so a write lands
// and SequencesNaming lets a key go; an intent beside it still holds.
func TestSpaceIntentStrayFileSkipped(t *testing.T) {
	st, _, _, _ := routedStore(t)
	top := st.StatePath(sequencesFolder)
	if err := os.MkdirAll(top, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(top, ".DS_Store"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := spaceIntentLand(t, st, "main/p.md"); err != nil {
		t.Errorf("a write in main beside a stray file: %v", err)
	}
	if err := st.SequencesNaming("plans"); err != nil {
		t.Errorf("SequencesNaming beside a stray file: %v", err)
	}
	spaceIntentWrite(t, st, "dev", "~/alice/plans")
	if err := spaceIntentLand(t, st, "dev/p.md"); !errors.Is(err, storage.ErrSpaceMoving) {
		t.Errorf("a write in dev answers %v, want refused", err)
	}
}

// A space's intent is written at the store's clock.
func TestSpaceIntentAtStoreClock(t *testing.T) {
	st, _, _, _ := routedStore(t)
	at := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	set(t, &st.Clock, func() time.Time { return at })
	if si := spaceIntentWrite(t, st, "dev", "~/alice/plans"); si.At != "2026-03-04T05:06:07Z" {
		t.Errorf("written at %q", si.At)
	}
}

// spaceIntentStagedTo: the space's intent id taken one stage at a time
// from the one it is at to stage.
func spaceIntentStagedTo(t *testing.T, st *Store, id, stage string) {
	t.Helper()
	si, err := st.SpaceIntentNow(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range spaceStages[slices.Index(spaceStages, si.Stage)+1 : slices.Index(spaceStages, stage)+1] {
		if err := st.StageSpaceIntent(id, s); err != nil {
			t.Fatalf("%q: %v", s, err)
		}
	}
}

// A space's intent takes another space file at its start alone, the rest
// kept; past it, or where the file is no JSON, it stays as it was.
func TestSpaceIntentRefiledAtItsStartAlone(t *testing.T) {
	st, _, _, _ := routedStore(t)
	si := spaceIntentWrite(t, st, "dev", "~/alice/plans")
	if err := st.RefileSpaceIntent(si.ID, json.RawMessage(`{`)); err == nil {
		t.Error("no JSON taken")
	}
	if err := st.RefileSpaceIntent(si.ID, json.RawMessage(`{"title":"Diary"}`)); err != nil {
		t.Fatal(err)
	}
	spaceIntentStagedTo(t, st, si.ID, SpaceStageFiles)
	if err := st.RefileSpaceIntent(si.ID, json.RawMessage(`{"title":"Late"}`)); err == nil {
		t.Error("taken past its start")
	}
	got, err := st.SpaceIntentNow(si.ID)
	if err != nil || spaceIntentCompact(t, got.File) != `{"title":"Diary"}` || got.Old != si.Old || got.New != si.New || got.At != si.At {
		t.Errorf("read %+v, %v", got, err)
	}
}
