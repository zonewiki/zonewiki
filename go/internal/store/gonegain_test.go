package store

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// goneGainOld: the task file the moves here take a task out of.
const goneGainOld = "main/_tasks/tasks.json"

// goneGainStopped: a task's move that puts the file into (in dev) and
// rewrites goneGainOld (made first, "# main", where it isn't there) to rest,
// killed once dev's part is noted landed.
func goneGainStopped(t *testing.T, st *Store, into, rest string) {
	t.Helper()
	if sequenceFile(st.repoOf("main"), goneGainOld) == "" {
		if _, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Add tasks", Writes: []storage.Write{routedText(goneGainOld, "# main\n")}}); err != nil {
			t.Fatal(err)
		}
	}
	st.Steps = func(step Step, _ Landing) error {
		if step == StepPart {
			return errors.New("killed")
		}
		return nil
	}
	_, _ = st.LandSequence(t.Context(), Landing{
		User:   "alice",
		Writes: []storage.Write{routedText(into, "# main\n"), routedText(goneGainOld, rest)},
		Expect: []storage.Expect{{Rel: into}, {Rel: goneGainOld, At: sequenceIntentStamp(t, st, goneGainOld)}},
	}, sequenceSays(SequenceTasks))
	st.Steps = nil
}

// goneGainIntent: change made to the text of the intent in dir.
func goneGainIntent(t *testing.T, dir string, change ...string) {
	t.Helper()
	path := filepath.Join(dir, "intent.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	now := strings.NewReplacer(change...).Replace(string(b))
	if now == string(b) {
		t.Fatalf("%q changes nothing in %s", change, b)
	}
	if err := os.WriteFile(path, []byte(now), 0o600); err != nil {
		t.Fatal(err)
	}
}

// goneGainGit: git run in r, refused by none.
func goneGainGit(t *testing.T, r *repo, args ...string) {
	t.Helper()
	if c := r.RunGit(args...); c.Code != 0 {
		t.Fatalf("git %v: %s", args, c.Stderr)
	}
}

// A task's move whose new copy is noted landed, its old file still to be
// rewritten, and then the new copy goes, or not: the old file is rewritten
// only where the new copy is there or a commit after it took it away. Else
// its part is left, the new one marked lost, main as it was, at each start
// the same, also once a file is at the new name again.
func TestFinishMovedTaskWhoseNewFileIsGone(t *testing.T) {
	remove := func(t *testing.T, _ *Store, dev *repo) { finishRestRemove(t, dev, "moved.md") }
	back := func(t *testing.T, _ *Store, dev *repo) { goneGainGit(t, dev, "reset", "-q", "--hard", "HEAD~1") }
	unnoted := func(t *testing.T, st *Store) {
		_, f := sequenceIntentOf(t, st)
		goneGainIntent(t, sequenceIntentDirs(t, st)[0], `"landed"`, `"written"`, f.Parts[0].Version, "")
	}
	for name, c := range map[string]struct {
		hand func(t *testing.T, st *Store, dev *repo)
		lost string // what the new copy's part is marked with; "": the move is finished
	}{
		"as it was":      {func(*testing.T, *Store, *repo) {}, ""},
		"edited by hand": {func(t *testing.T, _ *Store, dev *repo) { finishFirstPut(t, dev, "dev/moved.md", "# edited\n") }, ""},
		"gone by hand":   {remove, whyCopyGone},
		"gone, git not asked": {func(t *testing.T, st *Store, dev *repo) {
			remove(t, st, dev)
			finishFirstPut(t, dev, ".git/config", "[broken\n")
		}, whyCopyGone},
		"gone, no version":  {func(t *testing.T, st *Store, dev *repo) { remove(t, st, dev); unnoted(t, st) }, whyCopyGone},
		"there, no version": {func(t *testing.T, st *Store, _ *repo) { unnoted(t, st) }, ""},
		"gone by a commit":  {func(t *testing.T, st *Store, dev *repo) { remove(t, st, dev); finishRestCommit(t, dev, "Delete it") }, ""},
		"history back":      {back, whyCopyGone},
		"history back, others": {func(t *testing.T, st *Store, dev *repo) {
			back(t, st, dev)
			finishFirstPut(t, dev, "dev/moved.md", "# others\n")
		}, whyCopyGone},
		"history back alone": {func(t *testing.T, _ *Store, dev *repo) { goneGainGit(t, dev, "reset", "-q", "--soft", "HEAD~1") }, ""},
		"edited in a commit, then gone": {func(t *testing.T, st *Store, dev *repo) {
			finishFirstPut(t, dev, "dev/moved.md", "# edited\n")
			finishRestCommit(t, dev, "Edit it")
			remove(t, st, dev)
		}, whyCopyGone},
		"space closed": {func(t *testing.T, st *Store, _ *repo) { finishRestSpace(t, st, "members = alice:owns\nended = yes\n") }, whyCopyClosed},
	} {
		t.Run(name, func(t *testing.T) {
			st, main, dev, _ := routedStore(t)
			goneGainStopped(t, st, "dev/moved.md", "# rest\n")
			c.hand(t, st, dev)
			finishStart(t, st)
			if c.lost == "" {
				if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 || sequenceFile(main, goneGainOld) != "# rest\n" {
					t.Errorf("intents %v, main's file %q; want the move finished", dirs, sequenceFile(main, goneGainOld))
				}
				return
			}
			check := func(when string) {
				t.Helper()
				if got := sequenceFile(main, goneGainOld); got != "# main\n" {
					t.Errorf("%s: main's file %q, want it as it was", when, got)
				}
				if _, f := sequenceIntentOf(t, st); f.Parts[1].State != partLeft || f.Parts[1].Why == "" || f.Parts[0].Why != c.lost {
					t.Errorf("%s: parts %+v, want main's left, dev's marked %q", when, f.Parts, c.lost)
				}
			}
			check("a start")
			finishFirstPut(t, dev, "dev/moved.md", "# another\n")
			finishStart(t, st)
			check("another file there, the second start")
		})
	}
}

// A moved task's old file left as its rewrite was taken back in part, whose
// new copy is then lost: the start notes that instead, as the old copy may
// be the only one.
func TestFinishLeftTakenBackWhoseNewFileIsGone(t *testing.T) {
	st, _, dev, _ := routedStore(t)
	goneGainStopped(t, st, "dev/moved.md", "# rest\n")
	_, f := sequenceIntentOf(t, st)
	f.Parts[1].State, f.Parts[1].Why = partLeft, whyTakenBack
	if err := writeJSONDurable(filepath.Join(sequenceIntentDirs(t, st)[0], "intent.json"), f); err != nil {
		t.Fatal(err)
	}
	finishRestRemove(t, dev, "moved.md")
	finishStart(t, st)
	if _, f := sequenceIntentOf(t, st); f.Parts[1].State != partLeft || f.Parts[1].Why == whyTakenBack || f.Parts[0].Why != whyCopyGone {
		t.Errorf("parts %+v, want main's left as dev's copy is gone", f.Parts)
	}
}

// The new copy is there with other bytes and git can't be asked whether its
// history still has the move: the move waits, main as it was; git mended, the
// next start finishes it.
func TestFinishMovedTaskWaitsWhereGitCantBeAsked(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	goneGainStopped(t, st, "dev/moved.md", "# rest\n")
	finishFirstPut(t, dev, "dev/moved.md", "# edited\n")
	config := filepath.Join(dev.dir(), ".git", "config")
	kept, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	finishFirstPut(t, dev, ".git/config", "[broken\n")
	finishStart(t, st)
	if _, f := sequenceIntentOf(t, st); sequenceFile(main, goneGainOld) != "# main\n" || !slices.Equal(sequenceIntentStates(f), []string{partLanded, partPending}) || f.Parts[0].Why != "" {
		t.Errorf("main's file %q, parts %+v; want main's pending", sequenceFile(main, goneGainOld), f.Parts)
	}
	finishFirstPut(t, dev, ".git/config", string(kept))
	finishStart(t, st)
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 || sequenceFile(main, goneGainOld) != "# rest\n" {
		t.Errorf("git mended: intents %v, main's file %q; want the move finished", dirs, sequenceFile(main, goneGainOld))
	}
}

// A part that takes files away after the one left stays too, as a moved
// task's old upload.
func TestFinishMovedTaskGoneKeepsWhatWasToGoAfter(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	finishGoneStopped(t, st, SequenceTasks, true, 1)
	finishRestRemove(t, dev, "moved.md")
	finishStart(t, st)
	finishStart(t, st)
	if _, f := sequenceIntentOf(t, st); sequenceFile(main, "main/index.md") != "# main\n" || !slices.Equal(sequenceIntentStates(f), []string{partLanded, partLeft, partLeft}) {
		t.Errorf("main/index.md %q, parts %+v; want both of main's left", sequenceFile(main, "main/index.md"), f.Parts)
	}
}

// Two moves out of one file, both stopped, the second planned while the
// first hid its old copy: the first's new copy gone, the second doesn't
// write its text, which lacks that copy, over the old file, whichever id
// is the lower, also where both were made within one second.
func TestFinishMovedTaskGoneHoldsALaterMoveBack(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	goneGainTwo(t, st)
	finishRestRemove(t, dev, "moved.md")
	for range 2 {
		finishStart(t, st)
		if dirs := sequenceIntentDirs(t, st); len(dirs) != 2 || sequenceFile(main, goneGainOld) != "# main\n" {
			t.Errorf("intents %v, main's file %q; want both kept, main as it was", dirs, sequenceFile(main, goneGainOld))
		}
	}
}

// Two moves out of one file, both stopped, their new copies there: neither
// waits for the other for good. The first lands; the second, whose old file is
// then no longer as it read it, is left.
func TestFinishMovedTasksOfOneFileDontWaitForEachOther(t *testing.T) {
	st, main, _, _ := routedStore(t)
	goneGainTwo(t, st)
	finishStart(t, st)
	dir, f := sequenceIntentOf(t, st)
	if filepath.Base(dir) != "0000000000000001" || f.Parts[1].State != partLeft || sequenceFile(main, goneGainOld) != "# rest\n" {
		t.Errorf("intent %s, parts %+v, main's file %q; want the first landed, the second left", dir, f.Parts, sequenceFile(main, goneGainOld))
	}
}

// A first part half in place that would write such a file is left too: a
// task moved into the old file while the first move's copy was hidden there.
func TestFinishMovedTaskGoneHoldsALaterMoveIn(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	goneGainStopped(t, st, "dev/moved.md", "# rest\n")
	id := filepath.Base(sequenceIntentDirs(t, st)[0])
	st.Steps = func(step Step, _ Landing) error {
		if step == StepIntent {
			return errors.New("killed")
		}
		return nil
	}
	_, _ = st.LandSequence(t.Context(), Landing{
		User:   "alice",
		Writes: []storage.Write{routedText("main/b.md", "b\n"), routedText(goneGainOld, "# rest and dev\n"), routedText("dev/index.md", "# rest\n")},
		Expect: []storage.Expect{{Rel: "main/b.md"}, {Rel: goneGainOld, At: sequenceIntentStamp(t, st, goneGainOld)}, {Rel: "dev/index.md", At: sequenceIntentStamp(t, st, "dev/index.md")}},
	}, sequenceSays(SequenceTasks))
	st.Steps = nil
	for _, dir := range sequenceIntentDirs(t, st) {
		if filepath.Base(dir) == id {
			goneGainIntent(t, dir, `"at": "`, `"at": "0`) // the older one, though both of one second
		}
	}
	finishFirstPut(t, main, "main/b.md", "b\n")
	finishRestRemove(t, dev, "moved.md")
	finishStart(t, st)
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 2 || sequenceFile(main, goneGainOld) != "# main\n" {
		t.Errorf("intents %v, main's file %q; want both kept, main as it was", dirs, sequenceFile(main, goneGainOld))
	}
}

// Of a moved task only its upload gone in the new space: the old file is
// left as it was, but the new copy, still there, isn't marked lost, so the
// old one stays hidden.
func TestFinishMovedTaskWhoseUploadIsGoneStaysHidden(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	st.Steps = func(step Step, _ Landing) error {
		if step == StepPart {
			return errors.New("killed")
		}
		return nil
	}
	_, _ = st.LandSequence(t.Context(), Landing{
		User: "alice",
		Writes: []storage.Write{{Rel: "dev/p.png", Body: func(w io.Writer) error { _, err := io.WriteString(w, "png"); return err }, Size: 3},
			routedText("dev/moved.md", "# main\n"), routedText("main/index.md", "# rest\n")},
		Expect: []storage.Expect{{Rel: "dev/moved.md"}, {Rel: "main/index.md", At: sequenceIntentStamp(t, st, "main/index.md")}},
	}, sequenceSays(SequenceTasks))
	st.Steps = nil
	finishRestRemove(t, dev, "p.png")
	finishStart(t, st)
	if _, f := sequenceIntentOf(t, st); f.Parts[len(f.Parts)-1].State != partLeft || slices.ContainsFunc(f.Parts, func(p intentPart) bool { return p.Why == whyCopyGone }) || sequenceFile(main, "main/index.md") != "# main\n" {
		t.Errorf("parts %+v, main's file %q; want main's left, no new copy marked", f.Parts, sequenceFile(main, "main/index.md"))
	}
}

// goneGainTwo: two moves out of goneGainOld, both stopped once dev's part
// is noted landed, the first's id made the higher.
func goneGainTwo(t *testing.T, st *Store) {
	t.Helper()
	goneGainStopped(t, st, "dev/moved.md", "# rest\n")
	first := sequenceIntentDirs(t, st)[0]
	goneGainStopped(t, st, "dev/second.md", "# rest of the rest\n")
	for _, dir := range sequenceIntentDirs(t, st) {
		id := "0000000000000001"
		if dir == first {
			id = "ffffffffffffffff"
		}
		goneGainIntent(t, dir, filepath.Base(dir), id)
		if err := os.Rename(dir, filepath.Join(filepath.Dir(dir), id)); err != nil {
			t.Fatal(err)
		}
	}
}

// Of two such moves the first waits, as git can't tell what became of its
// new copy: the second waits for it, main's file as it was; the first's copy
// then found lost, the second is left.
func TestFinishMovedTaskWaitsForAnEarlierOne(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	goneGainTwo(t, st)
	finishFirstPut(t, dev, "dev/moved.md", "# others\n")
	config := filepath.Join(dev.dir(), ".git", "config")
	kept, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	finishFirstPut(t, dev, ".git/config", "[broken\n")
	for _, step := range []struct{ when, state string }{{"git broken", partPending}, {"git mended, history back", partLeft}} {
		if step.state == partLeft {
			finishFirstPut(t, dev, ".git/config", string(kept))
			goneGainGit(t, dev, "reset", "-q", "--soft", "HEAD~2")
		}
		finishStart(t, st)
		open, err := st.OpenSequences()
		if err != nil || len(open) != 2 || sequenceFile(main, goneGainOld) != "# main\n" {
			t.Fatalf("%s: open %+v, %v, main's file %q; want both kept, main as it was", step.when, open, err, sequenceFile(main, goneGainOld))
		}
		for _, o := range open {
			if o.Parts[1].State != step.state {
				t.Errorf("%s: %s's part in main is %s, want %s", step.when, o.ID, o.Parts[1].State, step.state)
			}
		}
	}
}

// Beside a record that can't be read a page's stopped move is finished; a
// moved task's waits, as that record may keep an old copy its file holds.
func TestFinishMovedTaskWaitsBesideAnUnreadableRecord(t *testing.T) {
	for _, kind := range []string{SequenceMove, SequenceTasks} {
		st, main, _, _ := routedStore(t)
		rel, want := goneGainOld, "# main\n"
		if kind == SequenceMove {
			rel, want = "main/index.md", ""
			finishGoneStopped(t, st, kind, false, 1)
		} else {
			goneGainStopped(t, st, "dev/moved.md", "# rest\n")
		}
		bad := st.StatePath(sequencesFolder, "00000000000000aa")
		if err := os.MkdirAll(bad, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(bad, "intent.json"), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		finishStart(t, st)
		if got := sequenceFile(main, rel); got != want {
			t.Errorf("%s: %s holds %q, want %q", kind, rel, got, want)
		}
	}
}

// The open sequences that can't be listed are never none to a part that
// writes a task file.
func TestOverShownListsOrRefuses(t *testing.T) {
	st, _, _, _ := routedStore(t)
	goneGainStopped(t, st, "dev/moved.md", "# rest\n")
	in, files, err := readSequence(st.Cfg.Data, sequenceIntentDirs(t, st)[0])
	if err != nil {
		t.Fatal(err)
	}
	if why, err := st.overShown(in, files[1]); why != "" || err != nil {
		t.Errorf("no other move: %q, %v", why, err)
	}
	if err := os.Rename(st.StatePath(sequencesFolder), st.StatePath("away")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(st.StatePath(sequencesFolder), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if why, err := st.overShown(in, files[1]); err == nil {
		t.Errorf("not listed: %q and no error", why)
	}
}

// Whether the new space is closed can't be told: a moved task's old file
// waits; the space's file mended, the move is finished.
func TestFinishMovedTaskWaitsWhereItsSpaceCantBeTold(t *testing.T) {
	st, main, _, _ := routedStore(t)
	goneGainStopped(t, st, "dev/moved.md", "# rest\n")
	finishRestSpace(t, st, "ended = maybe\n")
	finishStart(t, st)
	if _, f := sequenceIntentOf(t, st); sequenceFile(main, goneGainOld) != "# main\n" || f.Parts[1].State != partPending {
		t.Errorf("main's file %q, parts %+v; want main's pending", sequenceFile(main, goneGainOld), f.Parts)
	}
	finishRestSpace(t, st, "members = alice:owns\n")
	finishStart(t, st)
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 || sequenceFile(main, goneGainOld) != "# rest\n" {
		t.Errorf("mended: intents %v, main's file %q; want the move finished", dirs, sequenceFile(main, goneGainOld))
	}
}

// A moved task's old file, left as it was edited, then taken away by hand:
// the record is cleared only while the new copy is there and its space open.
func TestFinishMovedTaskLeftIsClearedOnlyBesideItsNewCopy(t *testing.T) {
	for name, c := range map[string]struct {
		hand    func(t *testing.T, st *Store, dev *repo)
		records int
	}{
		"there":    {func(*testing.T, *Store, *repo) {}, 0},
		"gone":     {func(t *testing.T, _ *Store, dev *repo) { finishRestRemove(t, dev, "moved.md") }, 1},
		"closed":   {func(t *testing.T, st *Store, _ *repo) { finishRestSpace(t, st, "members = alice:owns\nended = yes\n") }, 1},
		"not told": {func(t *testing.T, st *Store, _ *repo) { finishRestSpace(t, st, "ended = maybe\n") }, 1},
	} {
		t.Run(name, func(t *testing.T) {
			st, main, dev, _ := routedStore(t)
			finishGoneStopped(t, st, SequenceTasks, false, 1)
			finishFirstPut(t, main, "main/index.md", "# edited\n")
			finishStart(t, st)
			finishRestRemove(t, main, "index.md")
			c.hand(t, st, dev)
			finishStart(t, st)
			if dirs := sequenceIntentDirs(t, st); len(dirs) != c.records {
				t.Errorf("intents %v, want %d", dirs, c.records)
			}
		})
	}
}

// A task's move whose old file is rewritten already, uncommitted, the new
// space's history without the move's commit and its file saved over since:
// nothing is left to take away, so the move is finished, but only where the
// new space holds every task that part names now. Where that can't be told the
// part waits; else it is left, as where the old file isn't rewritten yet, or
// the new one is gone.
func TestFinishMovedTaskInPlaceWhoseHistoryIsLost(t *testing.T) {
	const one, two = "585172ce-c8e5-429e-913b-2520df3c9b13", "687b65e3-daee-4af9-9d0e-55ee3c51d7d0"
	holds := func(ids ...string) func([]string, string) (bool, bool) {
		return func(rels []string, id string) (bool, bool) {
			return slices.Equal(rels, []string{"dev/moved.md"}) && slices.Contains(ids, id), true
		}
	}
	untold := func(_ []string, id string) (bool, bool) { return id == one, id == one }
	for name, c := range map[string]struct {
		holds    func(rels []string, id string) (there, told bool)
		trailers string
		old, now string // main's file and dev's as the start finds them; "": gone
		state    string // main's part after it; "": the move is finished
	}{
		"found":                {holds(one), "Task: " + one, "# rest\n", "# later\n", ""},
		"both found":           {holds(one, two), "Task: " + one + "\nTask: " + two, "# rest\n", "# later\n", ""},
		"one not found":        {holds(one), "Task: " + one + "\nTask: " + two, "# rest\n", "# later\n", partLeft},
		"one can't be told":    {untold, "Task: " + one + "\nTask: " + two, "# rest\n", "# later\n", partPending},
		"more than it names":   {holds(one), "Task: " + one + "\nMore-Tasks: 2", "# rest\n", "# later\n", partLeft},
		"none named":           {holds(one), "", "# rest\n", "# later\n", partLeft},
		"nobody to ask":        {nil, "Task: " + one, "# rest\n", "# later\n", partLeft},
		"not rewritten yet":    {holds(one), "Task: " + one, "# main\n", "# later\n", partLeft},
		"the new file is gone": {holds(one), "Task: " + one, "# rest\n", "", partLeft},
	} {
		t.Run(name, func(t *testing.T) {
			st, main, dev, _ := routedStore(t)
			goneGainStopped(t, st, "dev/moved.md", "# rest\n")
			st.HoldsTask = c.holds
			dir := sequenceIntentDirs(t, st)[0]
			_, files, err := readSequence(st.Cfg.Data, dir)
			if err != nil {
				t.Fatal(err)
			}
			files[1].Message += "\n\n" + c.trailers
			if err := writeJSONDurable(filepath.Join(dir, "part-2.json"), files[1]); err != nil {
				t.Fatal(err)
			}
			goneGainGit(t, dev, "reset", "-q", "--hard", "HEAD~1")
			if c.now != "" {
				finishFirstPut(t, dev, "dev/moved.md", c.now)
			}
			finishFirstPut(t, main, goneGainOld, c.old)
			at := main.RunGit("rev-parse", "HEAD").Stdout
			finishStart(t, st)
			if got := sequenceFile(main, goneGainOld); got != c.old {
				t.Errorf("main's file %q, want %q as it was", got, c.old)
			}
			if c.state == "" {
				if dirs, status := sequenceIntentDirs(t, st), main.RunGit("status", "--porcelain").Stdout; len(dirs) != 0 || string(status) != "" {
					t.Errorf("intents %v, main's status %q; want the move finished and committed", dirs, status)
				}
				return
			}
			if _, f := sequenceIntentOf(t, st); f.Parts[1].State != c.state || string(main.RunGit("rev-parse", "HEAD").Stdout) != string(at) {
				t.Errorf("parts %+v, main from %s; want its part %s, nothing committed", f.Parts, at, c.state)
			}
		})
	}
}
