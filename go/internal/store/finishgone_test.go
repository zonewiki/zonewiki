package store

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
)

// finishGoneStopped: main/index.md moved to dev/moved.md, main/links.md
// put beside (links; parts: dev's gain, main's gain, main's loss) or not
// (dev's gain, main's loss), killed once n parts are noted landed; 0: with
// the intent written.
func finishGoneStopped(t *testing.T, st *Store, kind string, links bool, n int) {
	t.Helper()
	st.Steps = func(step Step, _ Landing) error {
		if n == 0 && step == StepIntent {
			return errors.New("killed")
		}
		if step == StepPart {
			if n--; n == 0 {
				return errors.New("killed")
			}
		}
		return nil
	}
	l := sequenceIntentMove(t, st)
	if links {
		l.Writes = append(l.Writes, routedText("main/links.md", "to dev\n"))
		l.Expect = append(l.Expect, storage.Expect{Rel: "main/links.md"})
	}
	seq := sequenceSays(kind)
	if kind == SequenceMove {
		seq = sequenceIntentMoveSays()
	}
	_, _ = st.LandSequence(t.Context(), l, seq)
	st.Steps = nil
	sequenceIntentOf(t, st)
}

// finishGoneFolder: r's file name taken away by hand, a folder in its
// place: it can't be read.
func finishGoneFolder(t *testing.T, r *repo, name string) {
	t.Helper()
	finishRestRemove(t, r, name)
	if err := os.Mkdir(filepath.Join(r.dir(), name), 0o755); err != nil {
		t.Fatal(err)
	}
}

// finishFolderFor: a folder in place of the file at path, which can't be
// read then; back puts the file there again.
func finishFolderFor(t *testing.T, path string) (back func()) {
	t.Helper()
	lostStoreMust(t, os.Rename(path, path+".away"), os.Mkdir(path, 0o755))
	return func() {
		t.Helper()
		lostStoreMust(t, os.Remove(path), os.Rename(path+".away", path))
	}
}

// A new copy noted landed is gone at a start, then another file is made at
// its name: no start after it takes that one for the new copy. The old
// page stays, what follows the new one is left and the record is kept; so
// too where a second new file is the one gone, or something else couldn't
// be read at that start.
func TestFinishGoneCopyIsNeverAnotherFile(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		links  bool
		landed int // parts noted before the kill
		hand   func(main, dev *repo)
		mended func(main, dev *repo) // before the write between the starts
		again  string                // the file made anew
	}{
		"a page":                   {false, 1, func(_, dev *repo) { finishRestRemove(t, dev, "moved.md") }, nil, "dev/moved.md"},
		"a page and one beside it": {true, 1, func(_, dev *repo) { finishRestRemove(t, dev, "moved.md") }, nil, "dev/moved.md"},
		"the second new file":      {true, 2, func(main, _ *repo) { finishRestRemove(t, main, "links.md") }, nil, "main/links.md"},
		"the first can't be read": {true, 2, func(main, dev *repo) {
			finishRestRemove(t, main, "links.md")
			finishGoneFolder(t, dev, "moved.md")
		}, func(_, dev *repo) {
			finishRestRemove(t, dev, "moved.md")
			finishFirstPut(t, dev, "dev/moved.md", "# main\n")
		}, "main/links.md"},
		"the old page can't be read": {false, 1, func(main, dev *repo) {
			finishRestRemove(t, dev, "moved.md")
			finishGoneFolder(t, main, "index.md")
		}, func(main, _ *repo) {
			finishRestRemove(t, main, "index.md")
			finishFirstPut(t, main, "main/index.md", "# main\n")
		}, "dev/moved.md"},
	} {
		t.Run(name, func(t *testing.T) {
			st, main, dev, _ := routedStore(t)
			finishGoneStopped(t, st, SequenceMove, c.links, c.landed)
			c.hand(main, dev)
			finishStart(t, st)
			if c.mended != nil {
				c.mended(main, dev)
			}
			if _, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Add another", Writes: []storage.Write{routedText(c.again, "# another\n")}}); err != nil {
				t.Fatal(err)
			}
			before := routedRepoState(t, main) + routedRepoState(t, dev)
			for range 3 {
				finishStart(t, st)
			}
			if after := routedRepoState(t, main) + routedRepoState(t, dev); after != before || sequenceFile(main, "main/index.md") != "# main\n" {
				t.Errorf("the start changed\n%s\nto\n%s", before, after)
			}
			_, f := sequenceIntentOf(t, st)
			for i, p := range f.Parts {
				if want := map[bool]string{true: partLanded, false: partLeft}[i < c.landed]; p.State != want {
					t.Errorf("part %d is %s, want %s: %+v", i+1, p.State, want, f.Parts)
				}
			}
			if why := f.Parts[c.landed].Why; !strings.Contains(why, "is gone: the old copy stays") {
				t.Errorf("left for %q, want the new copy gone", why)
			}
		})
	}
}

// Moved tasks whose first part is placed, not noted, and a file of the
// last part, not the next one, edited since: nothing more is landed.
func TestFinishGoneAsksEveryLaterPartOfMovedTasks(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	finishGoneStopped(t, st, SequenceTasks, true, 0)
	finishFirstPut(t, dev, "dev/moved.md", "# main\n")
	finishFirstPut(t, main, "main/index.md", "# edited\n")
	before := routedRepoState(t, main) + routedRepoState(t, dev)
	finishStart(t, st)
	finishStart(t, st)
	if after := routedRepoState(t, main) + routedRepoState(t, dev); after != before {
		t.Errorf("the start changed\n%s\nto\n%s", before, after)
	}
	if _, f := sequenceIntentOf(t, st); f.Parts[0].State != partLeft || f.Parts[0].Why != `a file in the store "main" was changed since` {
		t.Errorf("parts %+v, want the first left for the edit", f.Parts)
	}
}

// A page's move into a made or a private space, noted landed there, whose
// space's file then can't be read whole, is no file or is gone: the space
// is no one's, so the old page stays and the record waits; the file
// mended, the start after it finishes the move.
func TestFinishGoneSpaceFileKeepsTheOldPage(t *testing.T) {
	t.Parallel()
	write := func(text string) func(string) error {
		return func(path string) error { return os.WriteFile(path, []byte(text), 0o600) }
	}
	hands := map[string]func(path string) error{
		"may be closed": write("ended = maybe\n"),
		"empty":         write(""),
		"a key unknown": write("title = J\nfuture = 1\n"),
		"gone":          func(string) error { return nil },
		"a folder":      func(path string) error { return os.Mkdir(path, 0o700) },
		"a link":        func(path string) error { return os.Symlink(filepath.Join(filepath.Dir(path), "away"), path) },
	}
	for key, file := range map[string]string{"dev": "dev", "~/alice/journal": "~alice/journal"} {
		for name, hand := range hands {
			t.Run(key+" "+name, func(t *testing.T) {
				st, main, _ := perRepoStore(t, false)
				st.SplitStores([]storage.StoreKey{"main", "dev", "~/alice/journal"})
				st.repos.namesRefused = false
				into := st.repoOf(storage.StoreKey(key))
				finishFirstPut(t, into, key+"/index.md", "# J\n")
				oneWaySetUp(t, st)
				st.OpenPages(storage.NameRules{Page: func(string) bool { return true }, File: func(string) bool { return true }})
				path := st.StatePath(people.SpaceFilesDir, filepath.FromSlash(file))
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				space := func(put func(string) error) {
					t.Helper()
					if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
						t.Fatal(err)
					}
					if err := put(path); err != nil {
						t.Fatal(err)
					}
					st.StartSettings(&Settings{Users: map[string]*people.User{"alice": {Name: "alice"}}})
				}
				open := write("title = J\n")
				space(open)
				finishKilledPart(t, st, key)
				space(hand)
				finishStart(t, st)
				finishStart(t, st)
				if _, f := sequenceIntentOf(t, st); sequenceFile(main, "main/index.md") != "# main\n" || !slices.Equal(sequenceIntentStates(f), []string{partLanded, partPending}) {
					t.Errorf("main/index.md %q, parts %+v; want the old page kept, its removal pending", sequenceFile(main, "main/index.md"), f.Parts)
				}
				space(open)
				finishStart(t, st)
				if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 || sequenceFile(main, "main/index.md") != "" || sequenceFile(into, key+"/moved.md") != "# main\n" {
					t.Errorf("intents %v, main/index.md %q; want the move finished", dirs, sequenceFile(main, "main/index.md"))
				}
			})
		}
	}
}

// finishKilledPart: main/index.md moved to moved.md in the store key,
// killed once that part is noted landed.
func finishKilledPart(t *testing.T, st *Store, key string) {
	t.Helper()
	st.Steps = sequenceStopAt(StepPart)
	_, _ = st.LandSequence(t.Context(), Landing{
		User:   "alice",
		Writes: []storage.Write{{Rel: "main/index.md"}, routedText(key+"/moved.md", "# main\n")},
		Expect: []storage.Expect{{Rel: "main/index.md", At: sequenceIntentStamp(t, st, "main/index.md")}, {Rel: key + "/moved.md"}},
	}, sequenceIntentMoveSays())
	st.Steps = nil
}
