package store

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// finishFirstKilled: a sequence of kind that puts dev/moved.md, dev/b.md
// and the upload dev/_uploads/p.png and takes main/index.md away, killed
// with its intent written; then of its first part the rels in placed put
// in dev, as a kill among them leaves it.
func finishFirstKilled(t *testing.T, st *Store, dev *repo, kind string, placed map[string]string) {
	t.Helper()
	st.Steps = func(step Step, _ Landing) error {
		if step == StepIntent {
			return errors.New("killed")
		}
		return nil
	}
	l := sequenceIntentMove(t, st)
	l.Writes = append(l.Writes, routedText("dev/b.md", "b\n"), sequenceUpload("dev/_uploads/p.png"))
	l.Expect = append(l.Expect, storage.Expect{Rel: "dev/b.md"}, storage.Expect{Rel: "dev/_uploads/p.png"})
	seq := sequenceSays(kind)
	if kind == SequenceMove {
		seq = sequenceIntentMoveSays()
	}
	_, _ = st.LandSequence(t.Context(), l, seq)
	st.Steps = nil
	for rel, text := range placed {
		finishFirstPut(t, dev, rel, text)
	}
}

// finishFirstPut: text in r's folder at the wiki's rel, by hand.
func finishFirstPut(t *testing.T, r *repo, rel, text string) {
	t.Helper()
	path := filepath.Join(r.dir(), filepath.FromSlash(strings.TrimPrefix(rel, string(r.key)+"/")))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// finishFirstWhole: the sequence is landed whole, once in each store by
// alice in its own words, both repositories clean and no intent left.
func finishFirstWhole(t *testing.T, st *Store, main, dev *repo) {
	t.Helper()
	if sequenceFile(main, "main/index.md") != "" || sequenceFile(dev, "dev/moved.md") != "# main\n" || sequenceFile(dev, "dev/b.md") != "b\n" || sequenceFile(dev, "dev/_uploads/p.png") != "png" {
		t.Error("not landed whole")
	}
	for r, say := range map[*repo]string{main: "main loses\n", dev: "dev gains\n"} {
		if s := r.RunGit("status", "--porcelain").Stdout; s != "" {
			t.Errorf("%s's status %q, want clean", r.key, s)
		}
		if m := sequenceLastMessage(r); !strings.HasPrefix(m, say) {
			t.Errorf("%s's message %q, want %q", r.key, m, say)
		}
		if n := strings.Count(r.RunGit("log", "--format=%B").Stdout, say); n != 1 {
			t.Errorf("%s has %d commits %q, want one", r.key, n, say)
		}
		if a := r.RunGit("log", "-1", "--format=%an").Stdout; strings.TrimSpace(a) != "alice" {
			t.Errorf("%s's commit by %q, want alice", r.key, a)
		}
	}
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
		t.Errorf("intents %v, want none", dirs)
	}
}

// finishFirstHalf: the part's files a kill after its second one leaves.
var finishFirstHalf = map[string]string{"dev/_uploads/p.png": "png", "dev/moved.md": "# main\n"}

// A sequence of each kind killed while its first part was being placed,
// each file as it was read or as put: the start lands it as recorded, and
// the part after it.
func TestFinishFirstLandsAHalfPlacedPart(t *testing.T) {
	for _, kind := range []string{SequenceMove, SequenceTasks, SequenceTag, SequenceUndo} {
		t.Run(kind, func(t *testing.T) {
			st, main, dev, _ := routedStore(t)
			finishFirstKilled(t, st, dev, kind, finishFirstHalf)
			finishStart(t, st)
			finishFirstWhole(t, st, main, dev)
		})
	}
}

// A stop with nothing of the first part placed, or among its uploads:
// nothing happened, so the start puts nothing, takes nothing away and
// keeps no record.
func TestFinishFirstNothingHappened(t *testing.T) {
	for name, placed := range map[string]map[string]string{
		"an upload not there":   {"dev/moved.md": "# main\n"},
		"an upload not whole":   {"dev/_uploads/p.png": "pn", "dev/moved.md": "# main\n"},
		"nothing placed at all": {},
	} {
		t.Run(name, func(t *testing.T) {
			st, main, dev, _ := routedStore(t)
			finishFirstKilled(t, st, dev, SequenceMove, placed)
			before := routedRepoState(t, main) + routedRepoState(t, dev)
			finishStart(t, st)
			if after := routedRepoState(t, main) + routedRepoState(t, dev); after != before {
				t.Errorf("the start changed\n%s\nto\n%s", before, after)
			}
			if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
				t.Errorf("intents %v, want none", dirs)
			}
		})
	}
}

// A file of the first part's place made or changed by hand since the stop:
// the part is left for an admin, both stores as they were.
func TestFinishFirstLeftWhereTheNewPlaceChanged(t *testing.T) {
	for name, placed := range map[string]map[string]string{
		"a file made by hand": {"dev/_uploads/p.png": "png", "dev/moved.md": "# main\n", "dev/b.md": "hand\n"},
		"a placed one edited": {"dev/_uploads/p.png": "png", "dev/moved.md": "# edited\n"},
	} {
		t.Run(name, func(t *testing.T) {
			st, main, dev, _ := routedStore(t)
			finishFirstKilled(t, st, dev, SequenceMove, placed)
			finishRestLeft(t, st, main, dev, "")
		})
	}
}

// Where git can't say whether a half placed first part was committed, the
// intent is kept, both stores as they were; landed once it can. Meanwhile
// no deletion of the store's space is begun.
func TestFinishFirstWaitsForGit(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	finishFirstKilled(t, st, dev, SequenceMove, finishFirstHalf)
	if _, err := st.WriteSpaceIntent(SpaceIntent{User: "dana", Key: "dev", Direction: SpaceErase, Erase: &SpaceErased{}}); !errors.Is(err, storage.ErrSequencePending) {
		t.Errorf("a deletion of dev beside the open move answers %v, want it refused", err)
	}
	head := filepath.Join(dev.dir(), ".git", "HEAD")
	if err := os.Rename(head, head+".away"); err != nil {
		t.Fatal(err)
	}
	finishStart(t, st)
	if err := os.Rename(head+".away", head); err != nil {
		t.Fatal(err)
	}
	if sequenceFile(main, "main/index.md") != "# main\n" || sequenceFile(dev, "dev/b.md") != "" || sequenceFile(dev, "dev/moved.md") != "# main\n" {
		t.Error("something landed or taken away")
	}
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 1 {
		t.Fatalf("intents %v, want it kept", dirs)
	}
	finishStart(t, st)
	finishFirstWhole(t, st, main, dev)
}

// A first part's uploads are placed before its texts, in their order, and
// its last write is the barrier: a kill among the texts finds every
// upload there, which the intent couldn't put again.
func TestSequencePutsUploadsBeforeTexts(t *testing.T) {
	st, _, _, _ := routedStore(t)
	parts, err := st.cutSequence(Landing{User: "alice", Writes: []storage.Write{
		routedText("dev/a.md", "a\n"), sequenceUpload("dev/_uploads/p.png"), routedText("dev/b.md", "b\n"), sequenceUpload("dev/_uploads/q.png"), {Rel: "main/index.md"}}})
	if err != nil {
		t.Fatal(err)
	}
	var rels []string
	for _, w := range parts[0].l.Writes {
		rels = append(rels, w.Rel)
	}
	if want := []string{"dev/_uploads/p.png", "dev/_uploads/q.png", "dev/a.md", "dev/b.md"}; !slices.Equal(rels, want) {
		t.Errorf("part 1 writes %q, want %q", rels, want)
	}
	if last := parts[0].l.Writes[len(rels)-1]; !last.Durable {
		t.Error("part 1 doesn't end at a barrier")
	}
}
