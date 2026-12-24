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

// finishRestAll: every file of finishFirstKilled's first part placed.
var finishRestAll = map[string]string{"dev/_uploads/p.png": "png", "dev/moved.md": "# main\n", "dev/b.md": "b\n"}

// finishRestLeft: a start of st, and one more, leave both stores as they
// are, the record kept with both its parts left, the first for why.
func finishRestLeft(t *testing.T, st *Store, main, dev *repo, why string) {
	t.Helper()
	before := routedRepoState(t, main) + routedRepoState(t, dev)
	finishStart(t, st)
	finishStart(t, st)
	if after := routedRepoState(t, main) + routedRepoState(t, dev); after != before {
		t.Errorf("the start changed\n%s\nto\n%s", before, after)
	}
	if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), []string{partLeft, partLeft}) || !strings.Contains(f.Parts[0].Why, why) {
		t.Errorf("parts %+v, want both left, the first for %q", f.Parts, why)
	}
}

// finishRestOldKept: the first part landed whole in dev, main/index.md
// still there with text, its removal left.
func finishRestOldKept(t *testing.T, st *Store, main, dev *repo, text string) {
	t.Helper()
	if sequenceFile(main, "main/index.md") != text || sequenceFile(dev, "dev/moved.md") != "# main\n" || sequenceFile(dev, "dev/b.md") != "b\n" || !strings.HasPrefix(sequenceLastMessage(dev), "dev gains\n") {
		t.Errorf("main/index.md %q, dev/moved.md %q, dev/b.md %q; want the old page kept, the new ones landed", sequenceFile(main, "main/index.md"), sequenceFile(dev, "dev/moved.md"), sequenceFile(dev, "dev/b.md"))
	}
	if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), []string{partLanded, partLeft}) {
		t.Errorf("parts %+v, want the first landed, the removal left", f.Parts)
	}
}

// A first part placed in half or whole, not committed, and the page
// edited at its old place before the start: the part lands whole, the old
// page stays with its edit, its removal left until that page is taken away
// by hand: the start after it closes the record.
func TestFinishFirstKeepsAnEditedOldPage(t *testing.T) {
	for name, placed := range map[string]map[string]string{"half": finishFirstHalf, "whole": finishRestAll} {
		t.Run(name, func(t *testing.T) {
			st, main, dev, _ := routedStore(t)
			finishFirstKilled(t, st, dev, SequenceMove, placed)
			finishFirstPut(t, main, "main/index.md", "# edited\n")
			finishStart(t, st)
			finishRestOldKept(t, st, main, dev, "# edited\n")
			finishRestRemove(t, main, "index.md")
			finishStart(t, st)
			if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 || sequenceFile(dev, "dev/moved.md") != "# main\n" {
				t.Errorf("intents %v, dev/moved.md %q; want the record closed, the new page there", dirs, sequenceFile(dev, "dev/moved.md"))
			}
		})
	}
}

// Where a file of a later part can't be read, the first one isn't landed
// either: the intent is kept, both stores as they were, and the start
// after it can be read lands the whole.
func TestFinishFirstWaitsForALaterPartItCantRead(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	finishFirstKilled(t, st, dev, SequenceMove, finishFirstHalf)
	page := filepath.Join(main.dir(), "index.md")
	if err := os.Rename(page, page+".away"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(page, 0o755); err != nil {
		t.Fatal(err)
	}
	finishStart(t, st)
	if sequenceFile(dev, "dev/b.md") != "" || len(sequenceIntentDirs(t, st)) != 1 {
		t.Errorf("dev/b.md %q, intents %v; want nothing put and the intent kept", sequenceFile(dev, "dev/b.md"), sequenceIntentDirs(t, st))
	}
	if err := os.Remove(page); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(page+".away", page); err != nil {
		t.Fatal(err)
	}
	finishStart(t, st)
	finishFirstWhole(t, st, main, dev)
}

// finishRestCommitted: finishFirstKilled with its first part whole and
// committed in its own words, as a kill before the note leaves it.
func finishRestCommitted(t *testing.T, st *Store, dev *repo) {
	t.Helper()
	finishFirstKilled(t, st, dev, SequenceMove, finishRestAll)
	f, err := readPartFile(sequenceIntentDirs(t, st)[0], 1)
	if err != nil {
		t.Fatal(err)
	}
	finishRestCommit(t, dev, f.Message)
}

// finishRestCommit: all of r committed by hand with message, by alice.
func finishRestCommit(t *testing.T, r *repo, message string) {
	t.Helper()
	r.RunGit("add", "-A")
	if c := r.RunGit("-c", "user.name=alice", "commit", "-q", "-m", message); c.Code != 0 {
		t.Fatal(c.Stderr)
	}
}

// A first part committed, then a commit by hand after it, both before the
// start: its commit is found below the head. Where that hand took a file
// of it away, it isn't put again; where it didn't touch the part, the move
// goes on, the part committed once.
func TestFinishFirstFindsItsCommitBelowAnother(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	finishRestCommitted(t, st, dev)
	if err := os.Remove(filepath.Join(dev.dir(), "b.md")); err != nil {
		t.Fatal(err)
	}
	finishRestCommit(t, dev, "By hand")
	finishRestLeft(t, st, main, dev, "")

	st, main, dev, _ = routedStore(t)
	finishRestCommitted(t, st, dev)
	part := movePairingHead(dev)
	finishFirstPut(t, dev, "dev/hand.md", "hand\n")
	finishRestCommit(t, dev, "By hand")
	finishStart(t, st)
	if n := strings.Count(dev.RunGit("log", "--format=%B").Stdout, "dev gains"); n != 1 || sequenceFile(main, "main/index.md") != "" || len(sequenceIntentDirs(t, st)) != 0 {
		t.Errorf("%d commits of the part, main/index.md %q, intents %v; want the move ended", n, sequenceFile(main, "main/index.md"), sequenceIntentDirs(t, st))
	}
	if p, ok := st.MovePairingOf("dev", part, finishMoveID(t, dev, part)); !ok || p.To.Version != part {
		t.Errorf("the pairing %+v, %v; want the part's own commit %s in it", p, ok, part)
	}
}

// finishMoveID: the id the Zone-Move trailer of r's commit v has.
func finishMoveID(t *testing.T, r *repo, v storage.Version) string {
	t.Helper()
	return strings.TrimSpace(r.RunGit("log", "-1", "--format=%(trailers:key=Zone-Move,valueonly)", string(v)).Stdout)
}

// Where the store's history no longer has the version the intent knew,
// whether the half placed part was committed can't be told: it isn't
// landed again.
func TestFinishFirstStaysWhereTheHistoryWasRewritten(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	finishFirstKilled(t, st, dev, SequenceMove, finishFirstHalf)
	dev.RunGit("checkout", "-q", "--orphan", "new")
	if c := dev.RunGit("commit", "-q", "-m", "All anew", "--", "index.md"); c.Code != 0 {
		t.Fatal(c.Stderr)
	}
	finishRestLeft(t, st, main, dev, "")
}

// finishRestSpace: dev's file says text, read as at a start.
func finishRestSpace(t *testing.T, st *Store, text string) {
	t.Helper()
	path := st.StatePath(people.SpaceFilesDir, "dev")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	st.StartSettings(&Settings{})
}

// A move into a space whose file says it is closed, or deleted for good,
// isn't finished while its first part isn't noted landed, placed in half,
// whole or committed: the source stays whole, both parts left. Closed once
// that part is noted landed, the old place stays whole too, its parts left.
// An archived space takes the move; a file that may say it is closed and
// can't be read keeps the intent.
func TestFinishFirstStaysOutOfAClosedSpace(t *testing.T) {
	const members = "members = alice:owns\n"
	for _, ended := range []string{"yes", "private", "erased"} {
		for name, stop := range map[string]func(*testing.T, *Store, *repo){
			"half":      func(t *testing.T, st *Store, dev *repo) { finishFirstKilled(t, st, dev, SequenceMove, finishFirstHalf) },
			"whole":     func(t *testing.T, st *Store, dev *repo) { finishFirstKilled(t, st, dev, SequenceMove, finishRestAll) },
			"committed": finishRestCommitted,
		} {
			t.Run(ended+" "+name, func(t *testing.T) {
				st, main, dev, _ := routedStore(t)
				stop(t, st, dev)
				finishRestSpace(t, st, members+"ended = "+ended+"\n")
				finishRestLeft(t, st, main, dev, `the space of the store "dev" is closed`)
			})
		}
		for name, states := range map[string][]string{"a page": {partLanded, partLeft}, "a page and links": {partLanded, partLeft, partLeft}} {
			t.Run(ended+" noted landed, "+name, func(t *testing.T) {
				st, main, dev, _ := routedStore(t)
				if len(states) == 2 {
					finishKilledAt(t, st, StepPart)
				} else {
					finishRestBeside(t, st, SequenceMove)
				}
				finishRestSpace(t, st, members+"ended = "+ended+"\n")
				before := routedRepoState(t, main) + routedRepoState(t, dev)
				finishStart(t, st)
				finishStart(t, st)
				if after := routedRepoState(t, main) + routedRepoState(t, dev); after != before {
					t.Errorf("the start changed\n%s\nto\n%s", before, after)
				}
				if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), states) || f.Parts[1].Why != `the space of the store "dev" is closed` {
					t.Errorf("parts %+v, want the states %v, the second for the closed space", f.Parts, states)
				}
			})
		}
	}
	t.Run("archived", func(t *testing.T) {
		st, main, dev, _ := routedStore(t)
		finishFirstKilled(t, st, dev, SequenceMove, finishFirstHalf)
		finishRestSpace(t, st, members+"archived = yes\n")
		finishStart(t, st)
		finishFirstWhole(t, st, main, dev)
	})
	t.Run("can't be read", func(t *testing.T) {
		st, _, dev, _ := routedStore(t)
		finishFirstKilled(t, st, dev, SequenceMove, finishFirstHalf)
		finishRestSpace(t, st, members+"ended = maybe\n")
		finishStart(t, st)
		if len(sequenceIntentDirs(t, st)) != 1 || sequenceFile(dev, "dev/b.md") != "" {
			t.Errorf("intents %v, dev/b.md %q; want the intent kept, nothing put", sequenceIntentDirs(t, st), sequenceFile(dev, "dev/b.md"))
		}
	})
}

// An upload's bytes at a name another write of their part writes or moves
// a file from are refused in the first round as in a later one: placed
// before it, they would be moved or written over.
func TestSequenceRefusesBytesAtANameItsPartMoves(t *testing.T) {
	st, _, _, _ := routedStore(t)
	for name, w := range map[string]storage.Write{"moved": {Rel: "dev/c.png", From: "dev/p.png"}, "written": routedText("dev/p.png", "text")} {
		_, err := st.cutSequence(Landing{User: "alice", Writes: []storage.Write{w, sequenceUpload("dev/p.png"), {Rel: "main/index.md"}}})
		if err == nil || !strings.Contains(err.Error(), "nothing written") {
			t.Errorf("%s: %v, want it refused", name, err)
		}
	}
}

// finishRestBeside: a sequence of kind that puts dev/moved.md, rewrites
// main/links.md and takes main/index.md away, stopped with its first part
// landed and noted: parts dev's gain, main's gain, main's loss.
func finishRestBeside(t *testing.T, st *Store, kind string) {
	t.Helper()
	st.Steps = func(step Step, _ Landing) error {
		if step == StepPart {
			return errors.New("killed")
		}
		return nil
	}
	l := sequenceIntentMove(t, st)
	l.Writes = append(l.Writes, routedText("main/links.md", "to dev\n"))
	l.Expect = append(l.Expect, storage.Expect{Rel: "main/links.md"})
	seq := sequenceSays(kind)
	if kind == SequenceMove {
		seq = sequenceIntentMoveSays()
	}
	_, _ = st.LandSequence(t.Context(), l, seq)
	st.Steps = nil
	if _, f := sequenceIntentOf(t, st); len(f.Parts) != 3 || f.Parts[0].State != partLanded || f.Parts[1].State != partPending {
		t.Fatalf("parts %+v, want dev's landed and main's two pending", f.Parts)
	}
}

// Its first part landed, a move's later parts go on each by its own files:
// main/links.md (a list's lists.json there) is put; main/index.md stays,
// its removal left, where it was edited, and the move ends where it was
// deleted. Where the new page is gone both are left, where it can't be read
// both wait: a list's
// entry stays in its old lists.json, a link goes on to the old page.
func TestFinishBesideLandsEachPartItCan(t *testing.T) {
	for name, c := range map[string]struct {
		hand         func(main, dev *repo)
		links, index string
		states       []string // nil: the record closed
	}{
		"edited":        {func(main, _ *repo) { finishFirstPut(t, main, "main/index.md", "# edited\n") }, "to dev\n", "# edited\n", []string{partLanded, partLanded, partLeft}},
		"deleted":       {func(main, _ *repo) { finishRestRemove(t, main, "index.md") }, "to dev\n", "", nil},
		"new page gone": {func(_, dev *repo) { finishRestRemove(t, dev, "moved.md") }, "", "# main\n", []string{partLanded, partLeft, partLeft}},
		"new page unreadable": {func(_, dev *repo) {
			finishRestRemove(t, dev, "moved.md")
			if err := os.Mkdir(filepath.Join(dev.dir(), "moved.md"), 0o755); err != nil {
				t.Fatal(err)
			}
		}, "", "# main\n", []string{partLanded, partPending, partPending}},
	} {
		t.Run(name, func(t *testing.T) {
			st, main, dev, _ := routedStore(t)
			finishRestBeside(t, st, SequenceMove)
			c.hand(main, dev)
			finishStart(t, st)
			if links, index := sequenceFile(main, "main/links.md"), sequenceFile(main, "main/index.md"); links != c.links || index != c.index {
				t.Errorf("main/links.md %q, main/index.md %q; want %q and %q", links, index, c.links, c.index)
			}
			if c.states == nil {
				if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
					t.Errorf("intents %v, want none", dirs)
				}
			} else if _, f := sequenceIntentOf(t, st); !slices.Equal(sequenceIntentStates(f), c.states) {
				t.Errorf("states %v, want %v", sequenceIntentStates(f), c.states)
			}
		})
	}
}

// Where the rest can follow it does; where a file of the last part can't
// be read, that part waits, its record kept, until it can.
func TestFinishBesideGoesOnWhereTheRestCan(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	finishRestBeside(t, st, SequenceMove)
	page := filepath.Join(main.dir(), "index.md")
	if err := os.Rename(page, page+".away"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(page, 0o755); err != nil {
		t.Fatal(err)
	}
	finishStart(t, st)
	if sequenceFile(main, "main/links.md") != "to dev\n" || len(sequenceIntentDirs(t, st)) != 1 {
		t.Errorf("main/links.md %q, intents %v; want it put, the intent kept", sequenceFile(main, "main/links.md"), sequenceIntentDirs(t, st))
	}
	if err := os.Remove(page); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(page+".away", page); err != nil {
		t.Fatal(err)
	}
	finishStart(t, st)
	if sequenceFile(main, "main/links.md") != "to dev\n" || sequenceFile(main, "main/index.md") != "" || sequenceFile(dev, "dev/moved.md") != "# main\n" || len(sequenceIntentDirs(t, st)) != 0 {
		t.Errorf("not landed whole: links %q, index %q, intents %v", sequenceFile(main, "main/links.md"), sequenceFile(main, "main/index.md"), sequenceIntentDirs(t, st))
	}
}

// Moved tasks keep their record where the rest can't follow: it is what
// has each of them read once.
func TestFinishBesideKeepsMovedTasksRecord(t *testing.T) {
	st, main, _, _ := routedStore(t)
	finishRestBeside(t, st, SequenceTasks)
	finishFirstPut(t, main, "main/index.md", "# edited\n")
	finishStart(t, st)
	if _, f := sequenceIntentOf(t, st); f.Parts[2].State != partLeft {
		t.Errorf("parts %+v, want the loss noted left", f.Parts)
	}
}

// finishRestRemove: r's file name taken away by hand.
func finishRestRemove(t *testing.T, r *repo, name string) {
	t.Helper()
	if err := os.Remove(filepath.Join(r.dir(), name)); err != nil {
		t.Fatal(err)
	}
}

// The page deleted at its old place before the first part has its commit:
// no more of it is put in the new space from the record. All of it there
// already, it stays, and the move is complete.
func TestFinishFirstStaysWhereTheOldPageIsDeleted(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	finishFirstKilled(t, st, dev, SequenceMove, finishFirstHalf)
	finishRestRemove(t, main, "index.md")
	finishRestLeft(t, st, main, dev, `a file in the store "main" was deleted since`)

	st, main, dev, _ = routedStore(t)
	finishFirstKilled(t, st, dev, SequenceMove, finishRestAll)
	finishRestRemove(t, main, "index.md")
	finishStart(t, st)
	finishFirstWhole(t, st, main, dev)
}

// A first part wholly in place, its store's history rewritten: no text is
// put again, what is uncommitted is taken in and the move goes on. So a
// later part in place, its store's history rewritten: the record closes.
func TestFinishTakesInWhatIsPlacedWhereTheHistoryWasRewritten(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	finishFirstKilled(t, st, dev, SequenceMove, finishRestAll)
	finishRestAnew(t, dev, ".gitignore")
	finishStart(t, st)
	if sequenceFile(main, "main/index.md") != "" || sequenceFile(dev, "dev/moved.md") != "# main\n" || !strings.HasPrefix(sequenceLastMessage(dev), "dev gains\n") || len(sequenceIntentDirs(t, st)) != 0 {
		t.Errorf("dev's last commit %q, intents %v; want the move ended", sequenceLastMessage(dev), sequenceIntentDirs(t, st))
	}

	st, main, _, _ = routedStore(t)
	finishRestBeside(t, st, SequenceMove)
	finishFirstPut(t, main, "main/links.md", "to dev\n")
	finishRestRemove(t, main, "index.md")
	finishRestAnew(t, main, ".gitignore")
	finishStart(t, st)
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
		t.Errorf("intents %v, want none: every part is in place", dirs)
	}
}

// finishRestAnew: r's history begun again by hand with file alone.
func finishRestAnew(t *testing.T, r *repo, file string) {
	t.Helper()
	r.RunGit("checkout", "-q", "--orphan", "new")
	r.RunGit("rm", "-r", "-q", "--cached", ".")
	r.RunGit("add", "-f", file)
	if c := r.RunGit("commit", "-q", "-m", "All anew"); c.Code != 0 {
		t.Fatal(c.Stderr)
	}
}

// A store with no version at all where the record knows one: whether the
// half placed part was committed can't be told.
func TestFinishFirstStaysWhereTheHistoryIsGone(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	finishFirstKilled(t, st, dev, SequenceMove, finishFirstHalf)
	if c := dev.RunGit("update-ref", "-d", "HEAD"); c.Code != 0 {
		t.Fatal(c.Stderr)
	}
	finishRestLeft(t, st, main, dev, "")
}

// A later part's store no longer one of the wiki's: the first lands, that
// one is left.
func TestFinishFirstLandsWhereALaterStoreIsNoneOfTheWikis(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	finishFirstKilled(t, st, dev, SequenceMove, finishFirstHalf)
	dir := sequenceIntentDirs(t, st)[0]
	for _, name := range []string{"intent.json", "part-2.json"} {
		path := filepath.Join(dir, name)
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(strings.Replace(string(b), `"store": "main"`, `"store": "none"`, 1)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	finishStart(t, st)
	finishRestOldKept(t, st, main, dev, "# main\n")
}

// A first part committed and every file of it taken away since: left for
// an admin, never taken for one where nothing happened.
func TestFinishFirstLeavesACommittedPartTakenAway(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	finishRestCommitted(t, st, dev)
	for rel := range finishRestAll {
		finishRestRemove(t, dev, strings.TrimPrefix(rel, "dev/"))
	}
	finishRestCommit(t, dev, "By hand")
	finishRestLeft(t, st, main, dev, "")
}

// The second part committed and not noted, its file edited since: the old
// place isn't whole any more, so the record is kept for an admin.
func TestFinishBesideKeepsTheRecordOfACommittedPart(t *testing.T) {
	st, main, _, _ := routedStore(t)
	finishRestBeside(t, st, SequenceMove)
	f, err := readPartFile(sequenceIntentDirs(t, st)[0], 2)
	if err != nil {
		t.Fatal(err)
	}
	finishFirstPut(t, main, "main/links.md", "to dev\n")
	finishRestCommit(t, main, f.Message)
	finishFirstPut(t, main, "main/links.md", "to dev, edited\n")
	finishStart(t, st)
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 1 {
		t.Fatalf("intents %v, want the record kept", dirs)
	}
	if _, f := sequenceIntentOf(t, st); f.Parts[1].State != partLeft || f.Parts[2].State != partLeft || sequenceFile(main, "main/index.md") != "# main\n" {
		t.Errorf("parts %+v, main/index.md %q; want both left, the page there", f.Parts, sequenceFile(main, "main/index.md"))
	}
}
