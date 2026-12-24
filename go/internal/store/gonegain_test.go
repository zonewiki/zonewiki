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

// goneGainStopped: a task's move that puts the file into (in dev) and
// rewrites main/index.md, killed once dev's part is noted landed.
func goneGainStopped(t *testing.T, st *Store, into, rest string) {
	t.Helper()
	st.Steps = func(step Step, _ Landing) error {
		if step == StepPart {
			return errors.New("killed")
		}
		return nil
	}
	_, _ = st.LandSequence(t.Context(), Landing{
		User:   "alice",
		Writes: []storage.Write{routedText(into, "# main\n"), routedText("main/index.md", rest)},
		Expect: []storage.Expect{{Rel: into}, {Rel: "main/index.md", At: sequenceIntentStamp(t, st, "main/index.md")}},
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
				if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 || sequenceFile(main, "main/index.md") != "# rest\n" {
					t.Errorf("intents %v, main/index.md %q; want the move finished", dirs, sequenceFile(main, "main/index.md"))
				}
				return
			}
			check := func(when string) {
				t.Helper()
				if got := sequenceFile(main, "main/index.md"); got != "# main\n" {
					t.Errorf("%s: main/index.md %q, want it as it was", when, got)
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
	if _, f := sequenceIntentOf(t, st); sequenceFile(main, "main/index.md") != "# main\n" || !slices.Equal(sequenceIntentStates(f), []string{partLanded, partPending}) || f.Parts[0].Why != "" {
		t.Errorf("main/index.md %q, parts %+v; want main's pending", sequenceFile(main, "main/index.md"), f.Parts)
	}
	finishFirstPut(t, dev, ".git/config", string(kept))
	finishStart(t, st)
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 || sequenceFile(main, "main/index.md") != "# rest\n" {
		t.Errorf("git mended: intents %v, main/index.md %q; want the move finished", dirs, sequenceFile(main, "main/index.md"))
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
// is the lower.
func TestFinishMovedTaskGoneHoldsALaterMoveBack(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	goneGainStopped(t, st, "dev/moved.md", "# rest\n")
	first := sequenceIntentDirs(t, st)[0]
	goneGainStopped(t, st, "dev/second.md", "# rest of the rest\n")
	for _, dir := range sequenceIntentDirs(t, st) {
		id, at := "0000000000000001", "2026-12-24T10:00:01Z"
		if dir == first {
			id, at = "ffffffffffffffff", "2026-12-24T10:00:00Z"
		}
		var f intentFile
		if err := readJSON(filepath.Join(dir, "intent.json"), &f); err != nil {
			t.Fatal(err)
		}
		goneGainIntent(t, dir, f.ID, id, f.At, at)
		if err := os.Rename(dir, filepath.Join(filepath.Dir(dir), id)); err != nil {
			t.Fatal(err)
		}
	}
	finishRestRemove(t, dev, "moved.md")
	for range 2 {
		finishStart(t, st)
		if dirs := sequenceIntentDirs(t, st); len(dirs) != 2 || sequenceFile(main, "main/index.md") != "# main\n" {
			t.Errorf("intents %v, main/index.md %q; want both kept, main as it was", dirs, sequenceFile(main, "main/index.md"))
		}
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
		Writes: []storage.Write{routedText("main/b.md", "b\n"), routedText("main/index.md", "# rest and dev\n"), routedText("dev/index.md", "# rest\n")},
		Expect: []storage.Expect{{Rel: "main/b.md"}, {Rel: "main/index.md", At: sequenceIntentStamp(t, st, "main/index.md")}, {Rel: "dev/index.md", At: sequenceIntentStamp(t, st, "dev/index.md")}},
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
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 2 || sequenceFile(main, "main/index.md") != "# main\n" {
		t.Errorf("intents %v, main/index.md %q; want both kept, main as it was", dirs, sequenceFile(main, "main/index.md"))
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
		t.Errorf("parts %+v, main/index.md %q; want main's left, no new copy marked", f.Parts, sequenceFile(main, "main/index.md"))
	}
}
