package store

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
)

// spaceIntentOfDev: the open deletion of dev, whose repository
// (routedStore's) is put on the list of those made first.
func spaceIntentOfDev(t *testing.T, st *Store) SpaceIntent {
	t.Helper()
	if err := ListRepos(st.Cfg.Data, true, RepoMade{Key: "dev", How: RepoByFormat, Sha: "abc"}); err != nil {
		t.Fatal(err)
	}
	return spaceEraseWritten(t, st, "dev")
}

// spaceIntentLand: text written to rel by alice (LandWrites).
func spaceIntentLand(t *testing.T, st *Store, rel string) error {
	t.Helper()
	_, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: commitwords.Subject("Write " + rel), AsksNoRoom: true, Writes: []storage.Write{routedText(rel, "# x\n")}})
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

// The start of the sequences leaves a space's intent as it is at each
// stage, readable by its owner alone; no task move's call takes it for its
// own; removed, its folder is gone.
func TestSpaceIntentLeftByTheSequences(t *testing.T) {
	t.Parallel()
	st, _ := spaceEraseWiki(t)
	si := spaceEraseWritten(t, st, "plans")
	dir := st.StatePath(sequencesFolder, si.ID)
	if fi, err := os.Stat(filepath.Join(dir, "intent.json")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("intent.json: %v, %v", fi, err)
	}
	for _, stage := range eraseStages {
		must(0, st.StageSpaceIntent(si.ID, stage))
		must(0, st.FinishSequences(t.Context()))
		if got, err := st.SpaceIntentNow(si.ID); err != nil || got.Stage != stage {
			t.Errorf("%q: read %+v, %v", stage, got, err)
		}
		if st.CloseGivenBack(si.ID) == nil || st.GiveBack(si.ID, []string{"t1"}, true) == nil {
			t.Errorf("%q: taken for a task move's", stage)
		}
	}
	must(0, st.RemoveSpaceIntent(si.ID))
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("its folder after removal: %v", err)
	}
}

// A space's intent not whole (a field missing or not known, a stage not
// known), of a direction not known (an older version's share and private
// too), or an intent.json whose kind can't be read, is missing or is
// none known, refuses every landing and sequence as unread, is listed
// Unreadable, named by SequencesNaming as unread, and the start keeps
// it; so does a folder of the sequences that can't be listed.
func TestSpaceIntentUnreadRefuses(t *testing.T) {
	t.Parallel()
	const erase = `{"format": 2, "id": "00000000000000bb", "kind": "space", "user": "alice", "at": "", "key": "dev", "direction": "erase", "erase": {"owner": ""}, "stage": ""}`
	const older = `{"format": 1, "id": "00000000000000bb", "kind": "space", "user": "alice", "at": "", "rename": ["dev", "~/alice/plans"], "direction": "private", "file": {"title": "Dev"}, "stage": ""}`
	const olderErase = `{"format": 1, "id": "00000000000000bb", "kind": "space", "user": "alice", "at": "", "rename": ["dev", ""], "direction": "erase", "erase": {"owner": "", "half": "", "lists": null, "archives": null}, "stage": ""}`
	with := func(old, new string) string {
		if !strings.Contains(erase, old) {
			t.Fatalf("%s isn't in the intent", old)
		}
		return strings.Replace(erase, old, new, 1)
	}
	st, _, _, _ := routedStore(t)
	for _, text := range []string{erase, with(`"owner": ""`, `"owner": "", "lists": ["todo", "a,b"], "archives": []`), // as this one writes it, and as 0.10.0 does
		with(`"owner": ""`, `"owner": "", "lists": []`), with(`"owner": ""`, `"owner": "", "lists": null`)} {
		spaceIntentFileAt(t, st, "00000000000000bb", text)
		if open, err := st.OpenSpaceIntents(); err != nil || len(open) != 1 {
			t.Fatalf("the whole intent %s reads as %+v, %v", text, open, err)
		}
	}
	for name, text := range map[string]string{
		"cut":             erase[:90],
		"no key":          with(`"key": "dev", `, ""),
		"two keys":        with(`"key": "dev"`, `"key": ["dev", "plans"]`),
		"field":           with(`"stage"`, `"more": 1, "stage"`),
		"stage":           with(`"stage": ""`, `"stage": "later"`),
		"a move's stage":  with(`"stage": ""`, `"stage": "renamed"`),
		"other id":        with("bb", "cc"),
		"no json":         `not json`,
		"empty":           `{}`,
		"null":            `null`,
		"other kind":      with(`"space"`, `"spaces"`),
		"direction":       with(`"direction": "erase"`, `"direction": "burn"`),
		"no direction":    with(`"direction": "erase", `, ""),
		"nothing erased":  with(`"erase": {"owner": ""}, `, ""),
		"new format":      with(`"format": 2`, `"format": 3`),
		"no format":       with(`"format": 2, `, ""),
		"a half":          with(`"owner"`, `"half": "", "owner"`),
		"older, private":  older,
		"older, share":    strings.Replace(older, `"private"`, `"share"`, 1),
		"older, rename":   strings.Replace(older, `"private"`, `"rename"`, 1),
		"older, its last": strings.Replace(older, `"stage": ""`, `"stage": "own"`, 1),
		"older, erase":    olderErase,
		"older, clean":    strings.Replace(olderErase, `"stage": ""`, `"stage": "clean"`, 1),
		"older, its past": strings.Replace(olderErase, `null}`, `null, "past": {"key": "dev", "head": "4", "stretches": [{"key": "~/alice/dev", "after": "", "before": ""}], "passed": null}}`, 1),
		"older, its key":  with(`"format": 2`, `"format": 1`),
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
			if open, err := st.OpenSpaceIntents(); !errors.Is(err, storage.ErrSequenceUnread) || len(open) != 0 ||
				strings.HasPrefix(name, "older") && !strings.Contains(err.Error(), "an older version of Zonewiki began it") {
				t.Errorf("the open intents %+v, %v, want unread, an older one said as that", open, err)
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
		if _, err := st.WriteSpaceIntent(spaceEraseOf("dev")); err == nil {
			t.Error("an intent written beside sequences that can't be listed")
		}
	})
}

// While an intent can't be read, a space's or a move's, a landing that
// takes a page away and a sequence are refused in plain words, as a
// conflict that names neither the intent nor a store; the log names it.
func TestSequenceUnreadIsSaidInPlainWords(t *testing.T) {
	for name, text := range map[string]string{"a space's": "{}", "a move's": `{"kind": "move"}`} {
		t.Run(name, func(t *testing.T) {
			st, _, _, _ := routedStore(t)
			spaceIntentFileAt(t, st, "00000000000000bb", text)
			var landed, moved error
			l, seq := sequenceWaitsMove(t, st, "index", "again")
			if said := finishStderr(t, func() {
				_, landed = st.LandWrites(t.Context(), Landing{User: "alice", Message: "Rename", Writes: []storage.Write{{Rel: "main/again.md", From: "main/index.md"}}})
				_, moved = st.LandSequence(t.Context(), l, seq)
			}); strings.Count(said, "a write refused: the open sequence 00000000000000bb can't be read") != 2 {
				t.Errorf("the log %q, want the intent named for each", said)
			}
			for what, err := range map[string]error{"a landing": landed, "a sequence": moved} {
				if re, ok := refusal.RefusalOf(err); !errors.Is(err, storage.ErrSequenceUnread) || !ok || re.Kind != refusal.RefusedConflict || err.Error() != msgSequenceUnreadText {
					t.Errorf("%s answers %v, want refused as the conflict %q", what, err, msgSequenceUnreadText)
				}
			}
		})
	}
}

// While a space's deletion is open a write in it is refused in plain words,
// as a conflict, nothing written; a write in main lands.
func TestSpaceIntentHoldsItsKey(t *testing.T) {
	t.Parallel()
	st, _, dev, _ := routedStore(t)
	spaceIntentOfDev(t, st)
	before := routedRepoState(t, dev)
	err := spaceIntentLand(t, st, "dev/p.md")
	if re, ok := refusal.RefusalOf(err); !errors.Is(err, storage.ErrSpaceErasing) || !ok || re.Kind != refusal.RefusedConflict || err.Error() != msgSpaceErasingText {
		t.Errorf("a write in dev answers %v, want refused as the conflict %q", err, msgSpaceErasingText)
	}
	if routedRepoState(t, dev) != before {
		t.Error("the refused write wrote in dev")
	}
	if err := spaceIntentLand(t, st, "main/p.md"); err != nil {
		t.Errorf("a write in main: %v", err)
	}
}

// While the deletion of a space never written in is open a write in it
// lands nothing and the maker makes no store, at any stage; dev is made and
// takes a write as before.
func TestSpaceIntentMakesNoStore(t *testing.T) {
	t.Parallel()
	st := scannedStore(t, true)
	si := spaceEraseWritten(t, st, "~/alice/journal")
	for _, stage := range eraseStages {
		must(0, st.StageSpaceIntent(si.ID, stage))
		if _, err := landText(t, st, "~/alice/journal/p.md", "# p\n"); !errors.Is(err, storage.ErrSpaceErasing) {
			t.Errorf("%q: answers %v, want refused", stage, err)
		}
		if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "~", "alice", "journal")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%q: its folder is there: %v", stage, err)
		}
		if keys := takeFolderKeys(st); slices.Contains(keys, "~/alice/journal") {
			t.Errorf("%q: keys %q", stage, keys)
		}
		tmpEmpty(t, st)
	}
	if _, err := madeLand(t, st, "dev/p.md", "# p\n"); err != nil {
		t.Errorf("a write to dev: %v", err)
	}
}

// A move across stores naming the key of a space's open deletion is
// refused, nothing written; one naming another lands.
func TestSpaceIntentRefusesASequence(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	spaceIntentOfDev(t, st)
	sequenceWaitsRefused(t, st, main, dev, storage.ErrSpaceErasing)
	st, _, _, _ = routedStore(t)
	must(0, ListRepos(st.Cfg.Data, false, RepoMade{Key: "main", How: RepoByImport})) // the list whole, plans never written in
	spaceEraseWritten(t, st, "plans")
	l, seq := sequenceWaitsMove(t, st, "index", "again")
	if _, err := st.LandSequence(t.Context(), l, seq); err != nil {
		t.Errorf("a move not naming its key: %v", err)
	}
}

// SequencesNaming refuses a key a part of an open sequence lands in (a
// move stopped after its first part, any state) or a space's intent
// deletes, and lets another go; a second space's intent
// naming a key so held is refused, nothing written.
func TestSpaceIntentSequencesNaming(t *testing.T) {
	t.Parallel()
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
	if _, err := st.WriteSpaceIntent(spaceEraseOf("dev")); !errors.Is(err, storage.ErrSequencePending) {
		t.Errorf("a space's intent from dev answers %v, want refused", err)
	}
	must(0, ListRepos(st.Cfg.Data, false, RepoMade{Key: "main", How: RepoByImport})) // the list whole, plans never written in
	spaceEraseWritten(t, st, "plans")
	if err := st.SequencesNaming("plans"); !errors.Is(err, storage.ErrSpaceErasing) {
		t.Errorf("plans: %v, want refused as a space's", err)
	}
	if _, err := st.WriteSpaceIntent(spaceEraseOf("plans")); !errors.Is(err, storage.ErrSpaceErasing) {
		t.Errorf("a second space's intent from plans answers %v, want refused", err)
	}
	if es, _ := os.ReadDir(st.StatePath(sequencesFolder)); len(es) != 2 {
		t.Errorf("intents %v, want the move's and the space's", es)
	}
}

// A space's intent without who asked, of another direction or not at its
// start is refused before anything is written.
func TestSpaceIntentWriteRefusesNotWhole(t *testing.T) {
	t.Parallel()
	for name, edit := range map[string]func(si *SpaceIntent){
		"no user":      func(si *SpaceIntent) { si.User = "" },
		"no direction": func(si *SpaceIntent) { si.Direction = "" },
		"share":        func(si *SpaceIntent) { si.Direction = "share" },
		"gone":         func(si *SpaceIntent) { si.Stage = SpaceStageGone },
	} {
		st, _, _, _ := routedStore(t)
		si := spaceEraseOf("dev")
		edit(&si)
		if _, err := st.WriteSpaceIntent(si); err == nil {
			t.Errorf("%s: written", name)
		}
		if _, err := os.Stat(st.StatePath(sequencesFolder)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: the sequences' folder: %v", name, err)
		}
	}
}

// A part sequence's intent of the format before the space's kind reads
// as before (OpenSequences lists its parts); one whose part file can't
// be read refuses moves (openLosses), not a write in a store no space's
// intent names (spaceWaits reads only what may be a space's).
func TestSpaceIntentOlderFormatReads(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	openSequenceWrite(t, st, "aaaaaaaaaaaaaaaa", [2]string{partLanded, partPending})
	open, err := st.OpenSequences()
	if err != nil || len(open) != 1 || open[0].Kind != "tag" || open[0].Unreadable || len(open[0].Parts) != 2 || open[0].Erase != "" {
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

// A file written on disk in the key of a space's open deletion is refused
// as a landing's Also and as its Paths, nothing committed.
func TestSpaceIntentHoldsFilesOnDisk(t *testing.T) {
	t.Parallel()
	for _, also := range []bool{true, false} {
		st, _, dev, _ := routedStore(t)
		spaceIntentOfDev(t, st)
		before, err := spaceIntentLandOnDisk(t, st, dev, also)
		if !errors.Is(err, storage.ErrSpaceErasing) {
			t.Errorf("also %v: answers %v, want refused", also, err)
		}
		if routedRepoState(t, dev) != before {
			t.Errorf("also %v: the refused landing committed in dev", also)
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
// refused in the key of a space's open deletion.
func TestSpaceIntentOneStoreSequence(t *testing.T) {
	t.Parallel()
	st, _, _, _ := routedStore(t)
	if err := spaceIntentTaskWrite(t, st); err != nil {
		t.Fatal(err)
	}
	spaceIntentOfDev(t, st)
	if err := spaceIntentTaskWrite(t, st); !errors.Is(err, storage.ErrSpaceErasing) {
		t.Errorf("answers %v, want refused", err)
	}
}

// A file in .zone/sequences is no sequence: skipped, so a write lands
// and SequencesNaming lets a key go; an intent beside it still holds.
func TestSpaceIntentStrayFileSkipped(t *testing.T) {
	t.Parallel()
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
	spaceIntentOfDev(t, st)
	if err := spaceIntentLand(t, st, "dev/p.md"); !errors.Is(err, storage.ErrSpaceErasing) {
		t.Errorf("a write in dev answers %v, want refused", err)
	}
}

// A space's intent is written at the store's clock.
func TestSpaceIntentAtStoreClock(t *testing.T) {
	t.Parallel()
	st, _, _, _ := routedStore(t)
	at := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	set(t, &st.Clock, func() time.Time { return at })
	if si := spaceIntentOfDev(t, st); si.At != "2026-03-04T05:06:07Z" {
		t.Errorf("written at %q", si.At)
	}
}

// The settings carry the places whose deletion is open, at each stage, from
// the start and each reading on; a damaged intent hides no other place, is
// named in the log once, and one known before goes on being hidden while its
// folder is there.
func TestTheSettingsCarryThePlacesGoing(t *testing.T) {
	st, _ := spaceEraseWiki(t)
	going := func() []place.Place {
		s := st.WithSpacesOf(st.Settings(), st.Settings())
		st.Current.Store(s)
		return slices.Collect(maps.Keys(s.Spaces().Going()))
	}
	if got := going(); len(got) > 0 {
		t.Fatalf("none is open: %v", got)
	}
	journal, dev := spaceEraseWritten(t, st, spaceEraseJournal), spaceEraseWritten(t, st, "dev")
	places := []place.Place{{Kind: place.OfUser, Name: "alice", Space: "journal"}, {Kind: place.OfSpace, Name: "dev"}}
	both := func(what string) {
		t.Helper()
		if got := going(); len(got) != 2 || !slices.Contains(got, places[0]) || !slices.Contains(got, places[1]) {
			t.Errorf("%s: %v", what, got)
		}
	}
	both("written")
	file := st.StatePath(sequencesFolder, dev.ID, "intent.json")
	whole := must(os.ReadFile(file))
	must(0, os.WriteFile(file, []byte("{"), 0o600))
	said := openStoreStderr(t, func() { both("damaged"); both("damaged still") })
	if strings.Count(said, dev.ID) != 1 {
		t.Errorf("the log: %q", said)
	}
	gone := st.StatePath(sequencesFolder, journal.ID, "intent.json")
	journals := must(os.ReadFile(gone))
	must(0, os.Remove(gone))
	if got := going(); !slices.Equal(got, places[1:]) {
		t.Errorf("one removed beside a damaged one, its folder left: %v", got)
	}
	must(0, os.WriteFile(gone, journals, 0o600))
	both("put back")
	must(0, os.Chmod(st.StatePath(sequencesFolder), 0))
	both("their folder not to be listed")
	must(0, os.Chmod(st.StatePath(sequencesFolder), 0o700))
	st.StartSettings(must(SettingsIn(st.Cfg.Data)))
	if got := slices.Collect(maps.Keys(st.Settings().Spaces().Going())); !slices.Equal(got, places[:1]) {
		t.Errorf("a start beside a damaged one: %v", got)
	}
	must(0, os.WriteFile(file, whole, 0o600))
	both("mended")
	must(0, os.RemoveAll(st.StatePath(sequencesFolder, journal.ID)))
	if got := going(); !slices.Equal(got, places[1:]) {
		t.Errorf("one removed: %v", got)
	}
}
