package store

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/storage"
)

// finishTaskKilled: a task's move (a rewrite at the old place, no removal)
// that puts dev/moved.md and dev/b.md and rewrites main/index.md, killed
// with its intent written; then of its first part the rels in placed put in
// dev, as a kill among them leaves it, and committed in the part's words
// where committed.
func finishTaskKilled(t *testing.T, st *Store, dev *repo, placed map[string]string, committed bool) {
	t.Helper()
	st.Steps = func(step Step, _ Landing) error {
		if step == StepIntent {
			return errors.New("killed")
		}
		return nil
	}
	_, _ = st.LandSequence(t.Context(), Landing{
		User:   "alice",
		Writes: []storage.Write{routedText("dev/moved.md", "# main\n"), routedText("dev/b.md", "b\n"), routedText("main/index.md", "# rest\n")},
		Expect: []storage.Expect{{Rel: "dev/moved.md"}, {Rel: "dev/b.md"}, {Rel: "main/index.md", At: sequenceIntentStamp(t, st, "main/index.md")}},
	}, sequenceSays(SequenceTasks))
	st.Steps = nil
	for rel, text := range placed {
		finishFirstPut(t, dev, rel, text)
	}
	f, err := readPartFile(sequenceIntentDirs(t, st)[0], 1)
	if err != nil {
		t.Fatal(err)
	}
	if committed {
		finishRestCommit(t, dev, f.Message)
	}
}

// A task's move stopped with its first part placed in half, whole or
// committed, and not noted, then the old file edited or deleted, or the new
// space closed: the first part is left and nothing changes in either store,
// as the old copy is hidden once that part counts as in place. Where the old
// file can't be read that part waits. With none of these the move is finished.
func TestFinishFirstLeavesAMovedTask(t *testing.T) {
	const edited, closed = `a file in the store "main" was changed since`, `the space of the store "dev" is closed`
	all := map[string]string{"dev/moved.md": "# main\n", "dev/b.md": "b\n"}
	for name, stop := range map[string]func(*testing.T, *Store, *repo){
		"half": func(t *testing.T, st *Store, dev *repo) {
			finishTaskKilled(t, st, dev, map[string]string{"dev/b.md": "b\n"}, false)
		},
		"whole":     func(t *testing.T, st *Store, dev *repo) { finishTaskKilled(t, st, dev, all, false) },
		"committed": func(t *testing.T, st *Store, dev *repo) { finishTaskKilled(t, st, dev, all, true) },
	} {
		for _, c := range []struct {
			name, why string
			hand      func(t *testing.T, st *Store, main *repo)
		}{
			{"as it was", "", func(*testing.T, *Store, *repo) {}},
			{"edited", edited, func(t *testing.T, _ *Store, main *repo) { finishFirstPut(t, main, "main/index.md", "# edited\n") }},
			{"deleted", edited, func(t *testing.T, _ *Store, main *repo) { finishRestRemove(t, main, "index.md") }},
			{"unreadable", "", func(t *testing.T, _ *Store, main *repo) {
				finishRestRemove(t, main, "index.md")
				if err := os.Mkdir(filepath.Join(main.dir(), "index.md"), 0o755); err != nil {
					t.Fatal(err)
				}
			}},
			{"closed", closed, func(t *testing.T, st *Store, _ *repo) { finishRestSpace(t, st, "members = alice:owns\nended = yes\n") }},
		} {
			t.Run(name+" "+c.name, func(t *testing.T) {
				st, main, dev, _ := routedStore(t)
				stop(t, st, dev)
				c.hand(t, st, main)
				before := routedRepoState(t, main) + routedRepoState(t, dev)
				finishStart(t, st)
				finishStart(t, st)
				if c.name == "as it was" {
					if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 || sequenceFile(main, "main/index.md") != "# rest\n" || sequenceFile(dev, "dev/moved.md") != "# main\n" {
						t.Errorf("intents %v, main/index.md %q; want the move finished", dirs, sequenceFile(main, "main/index.md"))
					}
					return
				}
				if after := routedRepoState(t, main) + routedRepoState(t, dev); after != before {
					t.Errorf("the start changed\n%s\nto\n%s", before, after)
				}
				first := partLeft
				if c.why == "" {
					first = partPending
				}
				if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), []string{first, partPending}) || f.Parts[0].Why != c.why {
					t.Errorf("parts %+v, want the first %s for %q", f.Parts, first, c.why)
				}
			})
		}
	}
}

// A first part placed in half that takes dev/extra.md along (Also, never
// judged by its bytes), then a commit by hand of another file: extra.md may
// hold another's draft since, so the start lands the part without it.
func TestFinishFirstKeepsAnothersDraftOut(t *testing.T) {
	st, _, dev, _ := routedStore(t)
	finishFirstKilled(t, st, dev, SequenceMove, finishFirstHalf)
	path := filepath.Join(sequenceIntentDirs(t, st)[0], "part-1.json")
	var part partFile
	if err := readJSON(path, &part); err != nil {
		t.Fatal(err)
	}
	part.Also = []string{"dev/extra.md"}
	if err := writeJSONDurable(path, part); err != nil {
		t.Fatal(err)
	}
	finishFirstPut(t, dev, "dev/extra.md", "a draft\n")
	if err := os.WriteFile(filepath.Join(dev.dir(), "hand.md"), []byte("hand\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dev.RunGit("add", "hand.md")
	if c := dev.RunGit("commit", "-q", "-m", "By hand", "--", "hand.md"); c.Code != 0 {
		t.Fatal(c.Stderr)
	}
	finishStart(t, st)
	if s := dev.RunGit("status", "--porcelain").Stdout; s != "?? extra.md\n" || sequenceFile(dev, "dev/b.md") != "b\n" || len(sequenceIntentDirs(t, st)) != 0 {
		t.Errorf("dev's status %q, dev/b.md %q, intents %v; want the move finished, extra.md alone uncommitted", s, sequenceFile(dev, "dev/b.md"), sequenceIntentDirs(t, st))
	}
}
