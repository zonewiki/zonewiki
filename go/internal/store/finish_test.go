package store

// The start's finish of the sequences an earlier run left open
// (FinishSequences) on two repositories, main and dev (routedStore):
// after a stop at every step of a move, the start leaves nothing or
// the whole move, each part's commit once, a part judged by its files
// alone; and it never lands a loss whose gain isn't proven in place,
// nor touches what it can't judge.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// finishSnapshot: the files of st's one open intent, by name.
func finishSnapshot(t *testing.T, st *Store) map[string][]byte {
	t.Helper()
	dir, _ := sequenceIntentOf(t, st)
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	snap := map[string][]byte{"": []byte(filepath.Base(dir))}
	for _, e := range es {
		if snap[e.Name()], err = os.ReadFile(filepath.Join(dir, e.Name())); err != nil {
			t.Fatal(err)
		}
	}
	return snap
}

// finishRestore: st's open intents replaced by snap alone, and no
// move's pairing (written after the last part, past every snapshot), as
// a kill at the snapshot would have left them.
func finishRestore(t *testing.T, st *Store, snap map[string][]byte) {
	t.Helper()
	for _, dir := range []string{st.StatePath(sequencesFolder), st.StatePath(movesFolder)} {
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
	}
	finishRestoreIntent(t, st, snap)
}

// finishRestoreIntent: the intent of snap written back into st's open
// intents, nothing else touched.
func finishRestoreIntent(t *testing.T, st *Store, snap map[string][]byte) {
	t.Helper()
	dir := st.StatePath(sequencesFolder, string(snap[""]))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, b := range snap {
		if name != "" {
			if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// finishMoveTrailers: the Zone-Move trailers of r's commits, newest
// first.
func finishMoveTrailers(r *repo) []string {
	return regexp.MustCompile(`Zone-Move: [0-9a-f]+`).FindAllString(r.RunGit("log", "--format=%B").Stdout, -1)
}

// finishStart: the start's finish, the steps no longer stopped; it
// lists the open sequences (no error).
func finishStart(t *testing.T, st *Store) {
	t.Helper()
	st.Steps = nil
	if err := st.FinishSequences(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// A move of main/index.md to dev/moved.md stopped after each step of
// design 3.2, then a start: nothing moved where part 1 hadn't landed,
// else the whole move, main's loss committed once with alice as author
// and the trailer dev's part has; the intent's folder gone each time.
func TestFinishSequencesStopAtEveryStep(t *testing.T) {
	killed := errors.New("killed")
	for _, c := range []struct {
		name  string
		moved bool
		stop  func(t *testing.T, st *Store, snap *map[string][]byte) func(Step, Landing) error
	}{
		{"part files, no intent.json", false, func(t *testing.T, st *Store, _ *map[string][]byte) func(Step, Landing) error {
			return func(step Step, _ Landing) error {
				if step != StepIntent {
					return nil
				}
				dir, _ := sequenceIntentOf(t, st)
				if err := os.Remove(filepath.Join(dir, "intent.json")); err != nil {
					t.Fatal(err)
				}
				return killed
			}
		}},
		{"intent", false, func(*testing.T, *Store, *map[string][]byte) func(Step, Landing) error {
			return func(step Step, _ Landing) error {
				if step == StepIntent {
					return killed
				}
				return nil
			}
		}},
		{"part 1 landed, not noted", true, func(t *testing.T, st *Store, snap *map[string][]byte) func(Step, Landing) error {
			return func(step Step, l Landing) error {
				switch {
				case step == StepTell && strings.HasPrefix(l.Message, "dev gains"):
					*snap = finishSnapshot(t, st)
				case step == StepPart:
					return killed
				}
				return nil
			}
		}},
		{"part 1 noted", true, func(*testing.T, *Store, *map[string][]byte) func(Step, Landing) error {
			return func(step Step, _ Landing) error {
				if step == StepPart {
					return killed
				}
				return nil
			}
		}},
		{"part 2 landed, not noted", true, func(t *testing.T, st *Store, snap *map[string][]byte) func(Step, Landing) error {
			return func(step Step, l Landing) error {
				if step == StepTell && strings.HasPrefix(l.Message, "main loses") {
					*snap = finishSnapshot(t, st)
				}
				return nil
			}
		}},
		{"all noted, folder kept", true, func(t *testing.T, st *Store, snap *map[string][]byte) func(Step, Landing) error {
			return func(step Step, l Landing) error {
				if step == StepPart && strings.HasPrefix(l.Message, "main loses") {
					*snap = finishSnapshot(t, st)
				}
				return nil
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			st, main, dev, _ := routedStore(t)
			var snap map[string][]byte
			st.Steps = c.stop(t, st, &snap)
			_, _ = st.LandSequence(t.Context(), sequenceIntentMove(t, st), sequenceIntentMoveSays())
			if snap != nil {
				finishRestore(t, st, snap)
			}
			if len(sequenceIntentDirs(t, st)) != 1 {
				t.Fatal("the stop left no intent")
			}
			finishStart(t, st)
			if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
				t.Errorf("intents %v after the start, want none", dirs)
			}
			devs, mains := finishMoveTrailers(dev), finishMoveTrailers(main)
			if !c.moved {
				if sequenceFile(main, "main/index.md") != "# main\n" || sequenceFile(dev, "dev/moved.md") != "" || len(devs)+len(mains) != 0 {
					t.Errorf("moved (%v, %v), want nothing", devs, mains)
				}
				return
			}
			if sequenceFile(main, "main/index.md") != "" || sequenceFile(dev, "dev/moved.md") != "# main\n" {
				t.Error("not moved")
			}
			if len(devs) != 1 || !slices.Equal(devs, mains) {
				t.Errorf("trailers dev %v, main %v, want one each, the same", devs, mains)
			}
			author := "--format=%an <%ae>"
			if a, b := main.RunGit("log", "-1", author).Stdout, dev.RunGit("log", "-1", author).Stdout; a != b {
				t.Errorf("main's loss by %q, dev's gain by %q", a, b)
			}
			if !strings.HasPrefix(sequenceLastMessage(main), "main loses\n") {
				t.Errorf("main's message %q", sequenceLastMessage(main))
			}
			id := strings.TrimPrefix(devs[0], "Zone-Move: ")
			from, to := MoveSide{Store: "main", Version: movePairingHead(main)}, MoveSide{Store: "dev", Version: movePairingHead(dev)}
			if p, ok := st.MovePairingOf("main", from.Version, id); !ok || p.From != from || p.To != to {
				t.Errorf("pairing %+v, %v; want from %+v, to %+v", p, ok, from, to)
			}
		})
	}
}

// main's loss placed but not committed when the run stopped, its
// intent still pending: the start counts it landed by its files, not
// landed again, commits them with its message once and removes the
// intent.
func TestFinishSequencesPartPlacedNotCommittedCountsLanded(t *testing.T) {
	st, main, _, _ := routedStore(t)
	var snap map[string][]byte
	st.Steps = func(step Step, l Landing) error {
		if step == StepCommit && strings.HasPrefix(l.Message, "main loses") {
			snap = finishSnapshot(t, st)
			return errors.New("stopped at commit")
		}
		return nil
	}
	_, _ = st.LandSequence(t.Context(), sequenceIntentMove(t, st), sequenceIntentMoveSays())
	finishRestore(t, st, snap)
	if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), []string{partLanded, partPending}) {
		t.Fatalf("intent %+v, want dev landed, main pending", f.Parts)
	}
	finishStart(t, st)
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
		t.Errorf("intents %v, want none", dirs)
	}
	if sequenceFile(main, "main/index.md") != "" || len(finishMoveTrailers(main)) != 1 {
		t.Error("main's loss not committed once")
	}
	if s := main.RunGit("status", "--porcelain").Stdout; s != "" {
		t.Errorf("main's status %q, want clean", s)
	}
}

// An upload moved to dev whose put (MayFail) failed, the run stopped
// before its note: part 1 records the upload by the sha256 of its
// bytes, not as a removal, so the start finds the gain not in place and main keeps
// p.png; nothing having happened, the intent is removed.
func TestFinishSequencesFailedUploadNeverLandsLoss(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	var snap map[string][]byte
	_, _ = sequenceIntentUploadMove(t, st, func(step Step, _ Landing) error {
		switch step {
		case StepIntent:
			snap = finishSnapshot(t, st)
		case StepPart:
			return errors.New("killed")
		}
		return nil
	})
	if sum := sha256.Sum256([]byte("png!")); !strings.Contains(string(snap["part-1.json"]), `"upload": "`+hex.EncodeToString(sum[:])+`"`) {
		t.Errorf("part 1 %s, want the sha256 of the upload's bytes", snap["part-1.json"])
	}
	finishRestore(t, st, snap)
	finishStart(t, st)
	if sequenceFile(main, "main/_uploads/p.png") != "png" || sequenceFile(dev, "dev/_uploads/p.png") != "" {
		t.Error("main's upload taken away while dev never got it")
	}
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
		t.Errorf("intents %v, want none", dirs)
	}
}

// finishBreakIntent: intent.json in st's open intent turned into a
// folder that isn't empty (its next write fails, as root too); its
// bytes before, to put back.
func finishBreakIntent(t *testing.T, st *Store) []byte {
	t.Helper()
	dir, _ := sequenceIntentOf(t, st)
	in := filepath.Join(dir, "intent.json")
	b, err := os.ReadFile(in)
	if err == nil {
		err = os.Remove(in)
	}
	if err == nil {
		err = os.MkdirAll(filepath.Join(in, "x"), 0o700)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// finishMendIntent: intent.json put back as b, as a rename that failed
// leaves it.
func finishMendIntent(t *testing.T, st *Store, b []byte) {
	t.Helper()
	dir := sequenceIntentDirs(t, st)[0]
	in := filepath.Join(dir, "intent.json")
	if err := os.RemoveAll(in); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(in, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// A gain whose MayFail write failed beside a text that landed, its
// note (which marks the loss left) failing: the answer says made in
// part, the intent still says pending, and the start lands no loss:
// main keeps p.png.
func TestFinishSequencesFailedGainsNoteFailedKeepsLoss(t *testing.T) {
	st, main, _, _ := routedStore(t)
	const from = "main/_uploads/p.png"
	if _, err := st.LandWrites(t.Context(), Landing{Message: "Add p", Writes: []storage.Write{routedText(from, "png")}}); err != nil {
		t.Fatal(err)
	}
	var before []byte
	st.Steps = func(step Step, _ Landing) error {
		if step == StepIntent {
			before = finishBreakIntent(t, st)
		}
		return nil
	}
	put := sequenceUpload("dev/_uploads/p.png")
	put.Size, put.MayFail = 4, true
	_, err := st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{{Rel: from}, put, routedText("dev/n.md", "n\n")}}, sequenceSays(SequenceMove))
	if err == nil || !pagefiles.WrittenAnyway(err) {
		t.Errorf("%v, want made in part", err)
	}
	finishMendIntent(t, st, before)
	finishStart(t, st)
	if sequenceFile(main, from) != "png" || len(finishMoveTrailers(main)) != 0 {
		t.Error("main's upload taken away after a gain not in place")
	}
}

// ended's note failing (a later gain refused as changed, the note that
// marks it and the loss after it left fails): both errors answered;
// the intent as before the note, the start lands no loss, the gain's
// file being neither as landed nor as read: it notes the gain left with
// the loss after it, and keeps the intent.
func TestFinishSequencesEndedNoteFailedKeepsLoss(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	var before []byte
	st.Steps = func(step Step, _ Landing) error {
		if step == StepPart && before == nil {
			before = finishBreakIntent(t, st)
			return os.WriteFile(filepath.Join(dev.dir(), "moved.md"), []byte("dev's\n"), 0o644)
		}
		return nil
	}
	_, err := st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{
		routedText("main/a.md", "a\n"), {Rel: "main/index.md"}, routedText("dev/moved.md", "# main\n"),
	}, Expect: []storage.Expect{{Rel: "dev/moved.md"}}}, sequenceSays(SequenceMove))
	if !errors.Is(err, storage.ErrChanged) || !strings.Contains(err.Error(), "noting its part") {
		t.Errorf("%v, want ErrChanged and the note's error", err)
	}
	finishMendIntent(t, st, before)
	finishStart(t, st)
	if sequenceFile(main, "main/index.md") != "# main\n" || sequenceFile(dev, "dev/moved.md") != "dev's\n" {
		t.Error("the start landed past a gain not in place")
	}
	if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), []string{partLanded, partLeft, partLeft}) {
		t.Errorf("intent %+v, want kept, dev's gain and main's loss left", f.Parts)
	}
}

// A later gain refused as changed, noted left with its loss: the start
// lands nothing after it and keeps the intent.
func TestFinishSequencesLeftGainStopsTheStart(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	st.Steps = func(step Step, _ Landing) error {
		if step == StepPart && sequenceFile(dev, "dev/moved.md") == "" {
			return os.WriteFile(filepath.Join(dev.dir(), "moved.md"), []byte("dev's\n"), 0o644)
		}
		return nil
	}
	_, _ = st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{
		routedText("main/a.md", "a\n"), {Rel: "main/index.md"}, routedText("dev/moved.md", "# main\n"),
	}, Expect: []storage.Expect{{Rel: "dev/moved.md"}}}, sequenceSays(SequenceMove))
	finishStart(t, st)
	if sequenceFile(main, "main/index.md") != "# main\n" || len(sequenceIntentDirs(t, st)) != 1 {
		t.Error("the start went past a gain left")
	}
}

// A loss Stopped after a failed MayFail gain whose intent can't be
// removed (.zone/sequences turned into a file, as root too): the
// answer names the removal's failure beside the stop.
func TestSequenceStoppedRemoveFailedSaysSo(t *testing.T) {
	st, main, _, _ := routedStore(t)
	s, err := sequenceIntentUploadMove(t, st, func(step Step, _ Landing) error {
		if step != StepPart {
			return nil
		}
		top := st.StatePath(sequencesFolder)
		if err := os.Rename(top, top+".aside"); err != nil {
			return err
		}
		return os.WriteFile(top, []byte("x"), 0o600)
	})
	if !s.Stopped || err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Errorf("%+v, %v, want Stopped and the removal's error", s, err)
	}
	if sequenceFile(main, "main/_uploads/p.png") != "png" {
		t.Error("main's upload taken away")
	}
}

// The intent's folder whose sync fails (SyncDirs: the folder not under
// the wiki's) writes no intent.json: the sequence refused.
func TestSequenceIntentSyncFailedWritesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "id")
	in := &sequenceIntent{top: t.TempDir(), dir: dir, f: intentFile{Format: intentFormat, Parts: []intentPart{{State: partPending}}}}
	if err := in.write([]partFile{{}}); err == nil {
		t.Error("written, want the sync's error")
	}
	if _, err := os.Stat(filepath.Join(dir, "intent.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("intent.json: %v, want none", err)
	}
}

// What the start can't judge it never lands, and deletes nothing: a
// part file it can't read, missing (an old build's part 1 too), with a
// field it doesn't know or no writes, an intent of a format it doesn't
// know, a part whose store isn't the wiki's or whose files aren't in
// it any more (noted left), a state it doesn't know, a part's file
// that can't be read, a part file naming another store than its
// intent's line.
// Every case after the gain landed, main's loss pending.
func TestFinishSequencesUnjudgedKeptNothingDeleted(t *testing.T) {
	for name, spoil := range map[string]func(t *testing.T, st *Store, main *repo, dir string){
		"part file": func(t *testing.T, _ *Store, _ *repo, dir string) {
			if err := os.WriteFile(filepath.Join(dir, "part-2.json"), []byte("{"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"format": func(t *testing.T, _ *Store, _ *repo, dir string) {
			finishRewrite(t, dir, `"format": 1`, `"format": 2`)
		},
		"store": func(t *testing.T, _ *Store, _ *repo, dir string) {
			finishRewrite(t, dir, `"store": "main"`, `"store": "ops"`)
		},
		"state": func(t *testing.T, _ *Store, _ *repo, dir string) {
			finishRewrite(t, dir, `"state": "pending"`, `"state": "odd"`)
		},
		"part file missing": func(t *testing.T, _ *Store, _ *repo, dir string) {
			if err := os.Remove(filepath.Join(dir, "part-2.json")); err != nil {
				t.Fatal(err)
			}
		},
		"an old build's, no part-1.json": func(t *testing.T, _ *Store, _ *repo, dir string) {
			if err := os.Remove(filepath.Join(dir, "part-1.json")); err != nil {
				t.Fatal(err)
			}
		},
		"unknown field": func(t *testing.T, _ *Store, _ *repo, dir string) {
			finishRewrite(t, dir, `"mayFail": false`, `"mayFail": false, "mode": 1`)
		},
		"two values": func(t *testing.T, _ *Store, _ *repo, dir string) {
			finishEditJSON(t, filepath.Join(dir, "part-2.json"), &partFile{}, func(any) {})
			f, err := os.OpenFile(filepath.Join(dir, "part-2.json"), os.O_APPEND|os.O_WRONLY, 0)
			if err == nil {
				_, err = f.WriteString("{}")
				err = errors.Join(err, f.Close())
			}
			if err != nil {
				t.Fatal(err)
			}
		},
		"a trailing brace": func(t *testing.T, _ *Store, _ *repo, dir string) {
			f, err := os.OpenFile(filepath.Join(dir, "part-2.json"), os.O_APPEND|os.O_WRONLY, 0)
			if err == nil {
				_, err = f.WriteString("}")
				err = errors.Join(err, f.Close())
			}
			if err != nil {
				t.Fatal(err)
			}
		},
		"no writes": func(t *testing.T, _ *Store, _ *repo, dir string) {
			finishEditJSON(t, filepath.Join(dir, "part-2.json"), &partFile{}, func(v any) { v.(*partFile).Writes = nil })
		},
		"part file's store": func(t *testing.T, _ *Store, _ *repo, dir string) {
			finishEditJSON(t, filepath.Join(dir, "part-2.json"), &partFile{}, func(v any) { v.(*partFile).Store = "dev" })
		},
		"store moved": func(t *testing.T, _ *Store, _ *repo, dir string) {
			finishRewrite(t, dir, `"store": "main"`, `"store": "dev"`)
		},
		"unreadable": func(t *testing.T, _ *Store, main *repo, _ string) {
			p := filepath.Join(main.dir(), "index.md")
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(p, "x"), 0o700); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			st, main, _, _ := routedStore(t)
			st.Steps = func(step Step, _ Landing) error {
				if step == StepPart {
					return errors.New("killed")
				}
				return nil
			}
			_, _ = st.LandSequence(t.Context(), sequenceIntentMove(t, st), sequenceIntentMoveSays())
			dir, _ := sequenceIntentOf(t, st)
			spoil(t, st, main, dir)
			before := routedRepoState(t, main)
			_, was := os.Stat(filepath.Join(dir, "intent.json"))
			finishStart(t, st)
			if _, is := os.Stat(filepath.Join(dir, "intent.json")); routedRepoState(t, main) != before || (was == nil) != (is == nil) {
				t.Error("the start changed main or dropped the intent")
			}
		})
	}
}

// finishRewrite: old replaced by new in the intent's files in dir.
func finishRewrite(t *testing.T, dir, old, new string) {
	t.Helper()
	for _, name := range []string{"intent.json", "part-2.json"} {
		p := filepath.Join(dir, name)
		b, err := os.ReadFile(p)
		if err == nil {
			err = os.WriteFile(p, []byte(strings.ReplaceAll(string(b), old, new)), 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

// main's loss whose landing at the start fails (its context ended)
// stays pending, nothing noted; the next start lands it, and a stop at
// its commit there counts it written: the intent removed.
func TestFinishSequencesFailedLandingRetried(t *testing.T) {
	st, main, _, _ := routedStore(t)
	st.Steps = func(step Step, _ Landing) error {
		if step == StepPart {
			return errors.New("killed")
		}
		return nil
	}
	_, _ = st.LandSequence(t.Context(), sequenceIntentMove(t, st), sequenceIntentMoveSays())
	st.Steps = nil
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := st.FinishSequences(ctx); err != nil {
		t.Fatal(err)
	}
	if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), []string{partLanded, partPending}) || sequenceFile(main, "main/index.md") != "# main\n" {
		t.Fatalf("intent %+v after a failed start, want main pending, its page there", f.Parts)
	}
	st.Steps = func(step Step, _ Landing) error {
		if step == StepCommit {
			return errors.New("stopped at commit")
		}
		return nil
	}
	if err := st.FinishSequences(t.Context()); err != nil {
		t.Fatal(err)
	}
	if sequenceFile(main, "main/index.md") != "" || len(sequenceIntentDirs(t, st)) != 0 {
		t.Error("the next start didn't finish the move")
	}
}

// finishEditJSON: the JSON file path read into v, edit applied, written
// back.
func finishEditJSON(t *testing.T, path string, v any, edit func(any)) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, v)
	}
	if err != nil {
		t.Fatal(err)
	}
	edit(v)
	if b, err = json.Marshal(v); err == nil {
		err = os.WriteFile(path, b, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// finishKilledAt: the move of main/index.md to dev/moved.md (and
// dev/b.md) killed at the step's first reach: its intent's folder.
func finishKilledAt(t *testing.T, st *Store, at Step) string {
	t.Helper()
	st.Steps = func(step Step, _ Landing) error {
		if step == at {
			return errors.New("killed")
		}
		return nil
	}
	l := sequenceIntentMove(t, st)
	l.Writes = append(l.Writes, routedText("dev/b.md", "b\n"))
	_, _ = st.LandSequence(t.Context(), l, sequenceIntentMoveSays())
	dir, _ := sequenceIntentOf(t, st)
	return dir
}

// Part 1 as read while a later part is noted landed (no intent
// landParts writes): the start never lands part 1 itself; the intent
// kept, dev untouched.
func TestFinishSequencesPartOneNotReplayedOutOfTurn(t *testing.T) {
	st, _, dev, _ := routedStore(t)
	dir := finishKilledAt(t, st, StepIntent)
	finishEditJSON(t, filepath.Join(dir, "intent.json"), &intentFile{}, func(v any) { v.(*intentFile).Parts[1].State = partLanded })
	finishStart(t, st)
	if sequenceFile(dev, "dev/moved.md") != "" || len(sequenceIntentDirs(t, st)) != 1 {
		t.Error("part 1 landed by the start, or the intent dropped")
	}
}

// Part 1 half placed (dev/moved.md there, dev/b.md not), every part
// pending: as design 3.2's row 3, the intent removed, the source and the
// placed file left as they are.
func TestFinishSequencesHalfPlacedPartOneRemoved(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	finishKilledAt(t, st, StepIntent)
	if err := os.WriteFile(filepath.Join(dev.dir(), "moved.md"), []byte("# main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	finishStart(t, st)
	if len(sequenceIntentDirs(t, st)) != 0 {
		t.Error("the intent kept")
	}
	if sequenceFile(main, "main/index.md") != "# main\n" || sequenceFile(dev, "dev/moved.md") != "# main\n" {
		t.Error("the source or the placed file touched")
	}
}

// dev's gain noted landed, then its file taken away while Zonewiki was
// stopped: the start lands no loss (the page would be in neither
// space) and keeps the intent.
func TestFinishSequencesGainGoneKeepsLoss(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	finishKilledAt(t, st, StepPart)
	if err := os.Remove(filepath.Join(dev.dir(), "moved.md")); err != nil {
		t.Fatal(err)
	}
	finishStart(t, st)
	if sequenceFile(main, "main/index.md") != "# main\n" || len(sequenceIntentDirs(t, st)) != 1 {
		t.Error("main's loss landed after its gain was gone, or the intent dropped")
	}
}

// finishUploadMoved: an upload moved from main/_uploads/p.png to
// dev/_uploads/p.png ("png", in part 1), the move of main's p.png left
// to part 2, killed at StepIntent; then dev's rel given bytes (none:
// left absent) and the start run.
func finishUploadMoved(t *testing.T, st *Store, dev *repo, bytes string) {
	t.Helper()
	const from = "main/_uploads/p.png"
	if _, err := st.LandWrites(t.Context(), Landing{Message: "Add p", Writes: []storage.Write{routedText(from, "png")}}); err != nil {
		t.Fatal(err)
	}
	st.Steps = func(step Step, _ Landing) error {
		if step == StepIntent {
			return errors.New("killed")
		}
		return nil
	}
	_, _ = st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{{Rel: from}, sequenceUpload("dev/_uploads/p.png")}}, sequenceSays(SequenceMove))
	if err := os.MkdirAll(filepath.Join(dev.dir(), "_uploads"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dev.dir(), "_uploads", "p.png"), []byte(bytes), 0o644); err != nil {
		t.Fatal(err)
	}
}

// An upload is judged by the sha256 of the bytes its write puts: at
// dev's rel with those bytes, part 1 is in place and main's loss lands;
// with other bytes of the same size it isn't, nothing is taken away and
// main keeps p.png.
func TestFinishSequencesUploadJudgedByBytes(t *testing.T) {
	for bytes, moved := range map[string]bool{"png": true, "xyz": false} {
		t.Run(bytes, func(t *testing.T) {
			st, main, dev, _ := routedStore(t)
			finishUploadMoved(t, st, dev, bytes)
			finishStart(t, st)
			if got := sequenceFile(main, "main/_uploads/p.png"); (got == "") != moved {
				t.Errorf("main's p.png %q, want it moved: %v", got, moved)
			}
			if len(sequenceIntentDirs(t, st)) != 0 {
				t.Error("the intent kept")
			}
		})
	}
}

// An upload write of part 1 without its sha256 (as an old build wrote
// it, by its size) can't be judged: the start keeps the intent and
// takes nothing away, though the file at dev's rel has the bytes.
func TestFinishSequencesUnjudgedUploadKeepsIntent(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	finishUploadMoved(t, st, dev, "png")
	dir, _ := sequenceIntentOf(t, st)
	finishEditJSON(t, filepath.Join(dir, "part-1.json"), &map[string]any{}, func(v any) {
		for _, w := range (*v.(*map[string]any))["writes"].([]any) {
			if w := w.(map[string]any); w["upload"] != nil {
				w["upload"] = 3
			}
		}
	})
	finishStart(t, st)
	if sequenceFile(main, "main/_uploads/p.png") != "png" || len(sequenceIntentDirs(t, st)) != 1 {
		t.Error("main's p.png taken away, or the intent dropped")
	}
}

// A page moved with an upload copied along (its source kept, as a page
// move's uploads are), stopped after part 1 landed, before its note and
// after it: the start finds the copy in place by its bytes, lands
// main's loss and removes the intent.
func TestFinishSequencesMoveWithUploadCopyFinished(t *testing.T) {
	for _, noted := range []bool{false, true} {
		t.Run(fmt.Sprint("noted ", noted), func(t *testing.T) {
			st, main, dev, _ := routedStore(t)
			if _, err := st.LandWrites(t.Context(), Landing{Message: "Add p", Writes: []storage.Write{routedText("main/_uploads/p.png", "png")}}); err != nil {
				t.Fatal(err)
			}
			var snap map[string][]byte
			st.Steps = func(step Step, l Landing) error {
				switch {
				case step == StepTell && !noted && strings.HasPrefix(l.Message, "dev gains"):
					snap = finishSnapshot(t, st)
				case step == StepPart:
					return errors.New("killed")
				}
				return nil
			}
			l := sequenceIntentMove(t, st)
			l.Writes = append(l.Writes, sequenceUpload("dev/_uploads/p.png"))
			_, _ = st.LandSequence(t.Context(), l, sequenceIntentMoveSays())
			if snap != nil {
				finishRestore(t, st, snap)
			}
			finishStart(t, st)
			if sequenceFile(main, "main/index.md") != "" || sequenceFile(dev, "dev/moved.md") != "# main\n" || sequenceFile(dev, "dev/_uploads/p.png") != "png" {
				t.Error("the move not finished")
			}
			if sequenceFile(main, "main/_uploads/p.png") != "png" || len(sequenceIntentDirs(t, st)) != 0 {
				t.Error("the upload's source taken away, or the intent kept")
			}
		})
	}
}

// A move whose pairing wasn't written (its folder blocked by a file)
// keeps its intent, every part landed: the start writes the pairing
// from the intent before removing it, the versions the parts landed as;
// where it still can't, the intent is kept for the next start.
func TestFinishSequencesWritesMovePairing(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	if err := os.MkdirAll(st.StatePath(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(st.StatePath(movesFolder), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	id := movePairingLand(t, st)
	finishStart(t, st)
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 1 || filepath.Base(dirs[0]) != id {
		t.Fatalf("intents %v after a start that couldn't pair, want %s kept", dirs, id)
	}
	if err := os.Remove(st.StatePath(movesFolder)); err != nil {
		t.Fatal(err)
	}
	finishStart(t, st)
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
		t.Errorf("intents %v, want none", dirs)
	}
	from, to := MoveSide{Store: "main", Version: movePairingHead(main)}, MoveSide{Store: "dev", Version: movePairingHead(dev)}
	if p, ok := st.MovePairingOf("main", from.Version, id); !ok || p.From != from || p.To != to || p.User != "alice" {
		t.Errorf("pairing %+v, %v; want from %+v, to %+v", p, ok, from, to)
	}
}

// finishLossUncommitted: a move of main/index.md to dev/moved.md, with
// more writes, killed at main's loss's commit (its files placed), the
// intent restored as the kill left it: the sequence's id.
func finishLossUncommitted(t *testing.T, st *Store, more ...storage.Write) string {
	t.Helper()
	var snap map[string][]byte
	st.Steps = func(step Step, l Landing) error {
		if step == StepCommit && strings.HasPrefix(l.Message, "main loses") {
			snap = finishSnapshot(t, st)
			return errors.New("killed")
		}
		return nil
	}
	l := sequenceIntentMove(t, st)
	l.Writes = append(l.Writes, more...)
	_, _ = st.LandSequence(t.Context(), l, sequenceIntentMoveSays())
	finishRestore(t, st, snap)
	return string(snap[""])
}

// finishPairingTakesLoss: that st's start removes the intent and writes
// the move id's pairing with main's version the commit the start made of
// its loss's files (placed without a commit of its own), dev's its head.
func finishPairingTakesLoss(t *testing.T, st *Store, main, dev *repo, id string) {
	t.Helper()
	finishStart(t, st)
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
		t.Fatalf("intents %v, want none", dirs)
	}
	finishCommitted(t, main, id, "")
	p, ok := st.MovePairingOf("dev", movePairingHead(dev), id)
	if want := (MoveSide{Store: "main", Version: movePairingHead(main)}); !ok || p.From != want {
		t.Errorf("pairing %+v, %v; want from %+v", p, ok, want)
	}
}

// finishCommitted: that r has nothing uncommitted but its status
// uncommitted (git status --porcelain, files not the part's) and its
// HEAD marks the sequence id (a part's files a kill left placed, taken
// into a version by the start).
func finishCommitted(t *testing.T, r *repo, id, uncommitted string) {
	t.Helper()
	if s := r.RunGit("status", "--porcelain").Stdout; s != uncommitted {
		t.Errorf("%s's status %q, want %q", r.key, s, uncommitted)
	}
	if m := history.CommitMarkOfMessage(r.RunGit("log", "-1", "--format=%B").Stdout); m.Move != id && m.Step != id {
		t.Errorf("%s's HEAD marks %+v, want the sequence %s", r.key, m, id)
	}
}

// A store with two parts of one move (main/a.md put, main/index.md
// taken away), killed after the loss placed its files, before its
// commit: main's head is then the put's commit, marked with the same
// id, so the loss is never noted as the put's: the start commits it.
func TestFinishSequencesTwoPartsOneStoreNoBorrowedCommit(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	id := finishLossUncommitted(t, st, routedText("main/a.md", "a\n"))
	if _, f := sequenceIntentOf(t, st); len(f.Parts) != 3 || f.Parts[1].Store != "main" || f.Parts[1].Version == "" {
		t.Fatalf("intent %+v, want main's put landed with a version as part 2", f.Parts)
	}
	finishPairingTakesLoss(t, st, main, dev, id)
	if sequenceFile(main, "main/index.md") != "" || sequenceFile(main, "main/a.md") != "a\n" {
		t.Error("main not as the move left it")
	}
}

// A commit made by hand in main that took the loss's files after they
// were placed, before the start: nothing left to commit, the loss noted
// without a version, the pairing naming none for main.
func TestFinishSequencesHandCommitTookPartFiles(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	id := finishLossUncommitted(t, st)
	main.RunGit("commit", "-q", "-a", "-m", "By hand")
	head := movePairingHead(main)
	finishStart(t, st)
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 || movePairingHead(main) != head {
		t.Fatalf("intents %v, main's head moved: %v", dirs, movePairingHead(main) != head)
	}
	p, ok := st.MovePairingOf("dev", movePairingHead(dev), id)
	if want := (MoveSide{Store: "main"}); !ok || p.From != want {
		t.Errorf("pairing %+v, %v; want from %+v", p, ok, want)
	}
}

// A move whose loss takes along main/extra.md (Also, never judged by
// its bytes), killed at the loss's commit, then a commit by hand of
// another file and extra.md edited: the start commits the loss's own
// file, never extra.md (head past the commit the intent knows: someone
// else's draft there now), and leaves an unrelated file uncommitted.
func TestFinishSequencesPlacedPartKeepsUnjudgedDrafts(t *testing.T) {
	st, main, _, _ := routedStore(t)
	extra := filepath.Join(main.dir(), "extra.md")
	if err := os.WriteFile(extra, []byte("extra\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var snap map[string][]byte
	st.Steps = func(step Step, l Landing) error {
		if step == StepCommit && strings.HasPrefix(l.Message, "main loses") {
			snap = finishSnapshot(t, st)
			return errors.New("killed")
		}
		return nil
	}
	l := sequenceIntentMove(t, st)
	l.Also = []string{extra}
	_, _ = st.LandSequence(t.Context(), l, sequenceIntentMoveSays())
	finishRestore(t, st, snap)
	for name, text := range map[string]string{"hand.md": "hand\n", "extra.md": "a draft\n", "other.md": "other\n"} {
		if err := os.WriteFile(filepath.Join(main.dir(), name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	main.RunGit("add", "hand.md")
	main.RunGit("commit", "-q", "-m", "By hand", "--", "hand.md")
	finishStart(t, st)
	if s := main.RunGit("status", "--porcelain").Stdout; s != "?? extra.md\n?? other.md\n" {
		t.Errorf("main's status %q, want extra.md and other.md uncommitted", s)
	}
	if len(finishMoveTrailers(main)) != 1 {
		t.Error("main's loss not committed once")
	}
}

// A commit made by hand in main after its loss placed its files, before
// the start: its message doesn't mark the move, so the loss isn't
// noted as it: the start commits the loss's files.
func TestFinishSequencesHandCommitAfterPartCommitsLoss(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	id := finishLossUncommitted(t, st)
	if err := os.WriteFile(filepath.Join(main.dir(), "hand.md"), []byte("hand\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	main.RunGit("add", "hand.md")
	main.RunGit("commit", "-q", "-m", "By hand", "--", "hand.md")
	finishPairingTakesLoss(t, st, main, dev, id)
}

// main's head can't be told when its loss is judged in place (its HEAD
// file garbled): the walk stops, the intent kept as noted; a
// start after the branch is mended finishes it.
func TestFinishSequencesHeadUnreadKeepsIntent(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	id := finishLossUncommitted(t, st)
	ref := strings.TrimSpace(main.RunGit("rev-parse", "--path-format=absolute", "--git-path", "HEAD").Stdout)
	good, err := os.ReadFile(ref)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ref, []byte("not a ref\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	finishStart(t, st)
	if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), []string{partLanded, partPending}) {
		t.Fatalf("intent %+v, want dev landed, main pending", f.Parts)
	}
	if err := os.WriteFile(ref, good, 0o644); err != nil {
		t.Fatal(err)
	}
	finishPairingTakesLoss(t, st, main, dev, id)
}

// finishStderr: what f writes on standard error, Zonewiki's log among
// it. It swaps os.Stderr, the process's: never from a test that runs in
// parallel.
func finishStderr(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stderr
	os.Stderr = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	defer func() { os.Stderr = was }() // also where f stops the test
	f()
	w.Close()
	return <-done
}

// A sequence whose first loss was left and whose second is pending
// ([landed, landed, left, pending], killed after the left loss's note):
// the start logs the left one, lands the pending one and keeps the
// intent for an admin; main's edited page stays.
func TestFinishSequencesLeftLossThenPendingLands(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	st.Steps = func(step Step, l Landing) error {
		switch {
		case step == StepPart && strings.HasPrefix(l.Message, "main loses"):
			return errors.New("killed")
		case step == StepPart && strings.HasPrefix(l.Message, "dev gains"):
			return os.WriteFile(filepath.Join(main.dir(), "index.md"), []byte("# edited meanwhile\n"), 0o644)
		}
		return nil
	}
	_, _ = st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{
		routedText("main/a.md", "a\n"), routedText("dev/b.md", "b\n"), {Rel: "main/index.md"}, {Rel: "dev/index.md"},
	}, Expect: []storage.Expect{{Rel: "main/index.md", At: sequenceIntentStamp(t, st, "main/index.md")},
		{Rel: "dev/index.md", At: sequenceIntentStamp(t, st, "dev/index.md")}}}, sequenceSays(SequenceTag))
	if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), []string{partLanded, partLanded, partLeft, partPending}) {
		t.Fatalf("intent %+v, want gains landed, main's loss left, dev's pending", f.Parts)
	}
	log := finishStderr(t, func() { finishStart(t, st) })
	if !strings.Contains(log, `in the store "main" left`) {
		t.Errorf("log %q, want main's loss named left", log)
	}
	if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), []string{partLanded, partLanded, partLeft, partLanded}) {
		t.Errorf("intent %+v, want kept, dev's loss landed", f.Parts)
	}
	if sequenceFile(dev, "dev/index.md") != "" || sequenceFile(main, "main/index.md") != "# edited meanwhile\n" {
		t.Error("want dev's index.md taken away, main's edited one kept")
	}
}

// A move whose loss was refused as changed ([landed, left]), the run
// killed after the loss's note: each start keeps the intent for an
// admin, writes no pairing (the move didn't complete) and logs the
// sequence with the store and the files left.
func TestFinishSequencesLeftLossKeepsIntent(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	st.Steps = func(step Step, l Landing) error {
		switch {
		case step == StepPart && strings.HasPrefix(l.Message, "main loses"):
			return errors.New("killed")
		case step == StepPart && sequenceFile(main, "main/index.md") == "# main\n":
			return os.WriteFile(filepath.Join(main.dir(), "index.md"), []byte("# edited meanwhile\n"), 0o644)
		}
		return nil
	}
	_, _ = st.LandSequence(t.Context(), sequenceIntentMove(t, st), sequenceIntentMoveSays())
	dir, f := sequenceIntentOf(t, st)
	if !slices.Equal(sequenceIntentStates(f), []string{partLanded, partLeft}) {
		t.Fatalf("intent %+v, want dev landed, main left", f.Parts)
	}
	id := filepath.Base(dir)
	for range 2 {
		log := finishStderr(t, func() { finishStart(t, st) })
		if want := fmt.Sprintf(`A sequence %s has its part in the store "main" left`, id); !strings.Contains(log, want) || !strings.Contains(log, "main/index.md") {
			t.Errorf("log %q, want %q and main/index.md", log, want)
		}
		if n := strings.Count(log, "main/index.md"); n != 1 {
			t.Errorf("log %q names main/index.md %d times, want once", log, n)
		}
		if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), []string{partLanded, partLeft}) {
			t.Errorf("intent %+v, want kept, dev landed, main left", f.Parts)
		}
	}
	if p, ok := st.MovePairingOf("dev", movePairingHead(dev), id); ok {
		t.Errorf("pairing %+v written for a move that didn't complete", p)
	}
	if sequenceFile(main, "main/index.md") != "# edited meanwhile\n" {
		t.Error("main's edited page taken away")
	}
}
