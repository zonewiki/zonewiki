package store

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
)

// finishRestAll: every file of finishFirstKilled's first part placed.
var finishRestAll = map[string]string{"dev/_uploads/p.png": "png", "dev/moved.md": "# main\n", "dev/b.md": "b\n"}

// finishRestStays: a start of st leaves both stores as they are, no intent
// left; its log says each of says and names each file of placed as a copy
// left.
func finishRestStays(t *testing.T, st *Store, main, dev *repo, placed map[string]string, says ...string) {
	t.Helper()
	before := routedRepoState(t, main) + routedRepoState(t, dev)
	log := finishStderr(t, func() { finishStart(t, st) })
	if after := routedRepoState(t, main) + routedRepoState(t, dev); after != before {
		t.Errorf("the start changed\n%s\nto\n%s", before, after)
	}
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
		t.Errorf("intents %v, want none", dirs)
	}
	_, copies, _ := strings.Cut(log, `copies left in the store "dev": `)
	for rel := range placed {
		if !strings.Contains(copies, rel) {
			t.Errorf("the log %q doesn't name the copy %s", log, rel)
		}
	}
	for _, say := range says {
		if !strings.Contains(log, say) {
			t.Errorf("the log %q doesn't say %q", log, say)
		}
	}
}

// A first part placed in half or whole, not committed, and the page
// edited at its old place before the start: nothing more is put, nothing
// taken away, the intent goes, and the log says where it changed and
// which copies are left.
func TestFinishFirstStaysWhereTheOldPlaceChanged(t *testing.T) {
	for name, placed := range map[string]map[string]string{"half": finishFirstHalf, "whole": finishRestAll} {
		t.Run(name, func(t *testing.T) {
			st, main, dev, _ := routedStore(t)
			finishFirstKilled(t, st, dev, SequenceMove, placed)
			finishFirstPut(t, main, "main/index.md", "# edited\n")
			finishRestStays(t, st, main, dev, placed, `its part in the store "main" can't follow, a file there changed since`)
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
	finishRestStays(t, st, main, dev, finishFirstHalf, "it was committed, and a file of it put back since")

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
	finishRestStays(t, st, main, dev, finishFirstHalf, "whether it was committed can't be told")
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
// isn't finished, the first part placed in half or whole: the source stays
// whole. With its first commit made the rest is left for an admin. An
// archived space takes it; a file that may say it is closed and can't be
// read keeps the intent.
func TestFinishFirstStaysOutOfAClosedSpace(t *testing.T) {
	const members = "members = alice:owns\n"
	for _, ended := range []string{"yes", "private", "erased"} {
		for name, placed := range map[string]map[string]string{"half": finishFirstHalf, "whole": finishRestAll} {
			t.Run(ended+" "+name, func(t *testing.T) {
				st, main, dev, _ := routedStore(t)
				finishFirstKilled(t, st, dev, SequenceMove, placed)
				finishRestSpace(t, st, members+"ended = "+ended+"\n")
				finishRestStays(t, st, main, dev, placed, `the space of the store "dev" is closed`)
			})
		}
	}
	t.Run("committed", func(t *testing.T) {
		st, main, dev, _ := routedStore(t)
		finishRestCommitted(t, st, dev)
		finishRestSpace(t, st, members+"ended = yes\n")
		finishStart(t, st)
		if _, f := sequenceIntentOf(t, st); sequenceFile(main, "main/index.md") != "# main\n" || f.Parts[1].State != partLeft || !strings.Contains(f.Parts[1].Why, "is closed") {
			t.Errorf("main/index.md %q, parts %+v; want it there, its part left", sequenceFile(main, "main/index.md"), f.Parts)
		}
	})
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

// Its first part committed, a move whose old place can't be taken away
// any more puts nothing at the old place either (a list's lists.json
// there): the page there edited or deleted, the new space closed. The log
// names the copy left, and no record keeps the old place from being
// written, deleted or closed.
func TestFinishBesideStaysWhereTheRestCantFollow(t *testing.T) {
	for name, c := range map[string]struct {
		hinder func(st *Store, main *repo)
		say    string
	}{
		"edited":  {func(_ *Store, main *repo) { finishFirstPut(t, main, "main/index.md", "# edited\n") }, "a file there changed since"},
		"deleted": {func(_ *Store, main *repo) { finishRestRemove(t, main, "index.md") }, "is gone already"},
		"closed":  {func(st *Store, _ *repo) { finishRestSpace(t, st, "members = alice:owns\nended = yes\n") }, "is closed"},
	} {
		t.Run(name, func(t *testing.T) {
			st, main, dev, _ := routedStore(t)
			finishRestBeside(t, st, SequenceMove)
			c.hinder(st, main)
			finishRestStays(t, st, main, dev, map[string]string{"dev/moved.md": ""}, c.say)
			if losses, err := st.openLosses(); err != nil || len(losses) != 0 {
				t.Errorf("losses still open: %v, %v", losses, err)
			}
		})
	}
}

// Where the rest can follow it does; where a file of the last part can't
// be read, the record is kept and nothing put, until it can.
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
	if sequenceFile(main, "main/links.md") != "" || len(sequenceIntentDirs(t, st)) != 1 {
		t.Errorf("main/links.md %q, intents %v; want nothing put, the intent kept", sequenceFile(main, "main/links.md"), sequenceIntentDirs(t, st))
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
// it isn't put in the new space from the record.
func TestFinishFirstStaysWhereTheOldPageIsDeleted(t *testing.T) {
	for name, placed := range map[string]map[string]string{"half": finishFirstHalf, "whole": finishRestAll} {
		t.Run(name, func(t *testing.T) {
			st, main, dev, _ := routedStore(t)
			finishFirstKilled(t, st, dev, SequenceMove, placed)
			finishRestRemove(t, main, "index.md")
			finishRestStays(t, st, main, dev, placed, "a file it was to take away is gone already")
		})
	}
}

// The log says of a copied task's file that both places have its id, and
// names the lists.json that holds the space's other lists as no copy.
func TestCopiesLeftSaysTheTasksIDs(t *testing.T) {
	f := partFile{Store: "dev", Expect: []partExpect{{Rel: "dev/_tasks/lists/board/tasks.json"}, {Rel: "dev/_tasks/lists.json", SHA256: "read"}, {Rel: "dev/a.md"}}}
	said := f.copiesLeft([]string{"dev/_tasks/lists/board/tasks.json", "dev/_tasks/lists.json"})
	if !strings.Contains(said, "has the id") || !strings.Contains(said, `copies left in the store "dev": dev/_tasks/lists/board/tasks.json, changed in the store "dev", no copies: dev/_tasks/lists.json (`) {
		t.Errorf("of a task file: %q", said)
	}
	if said := f.copiesLeft([]string{"dev/a.md"}); strings.Contains(said, "id") {
		t.Errorf("of a page: %q", said)
	}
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
	finishRestStays(t, st, main, dev, finishFirstHalf, "whether it was committed can't be told")
}

// A later part's store no longer one of the wiki's: the first isn't landed.
func TestFinishFirstStaysWhereALaterStoreIsNoneOfTheWikis(t *testing.T) {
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
	finishRestStays(t, st, main, dev, finishFirstHalf, `its part in the store "none" can't follow, its store no longer the wiki's`)
}

// A first part committed and every file of it taken away since: the log
// says so, not that nothing happened.
func TestFinishFirstSaysACommittedPartWasTakenAway(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	finishRestCommitted(t, st, dev)
	for rel := range finishRestAll {
		finishRestRemove(t, dev, strings.TrimPrefix(rel, "dev/"))
	}
	finishRestCommit(t, dev, "By hand")
	log := finishStderr(t, func() { finishStart(t, st) })
	if strings.Contains(log, "nothing happened") || sequenceFile(main, "main/index.md") != "# main\n" || len(sequenceIntentDirs(t, st)) != 0 {
		t.Errorf("the log %q, main/index.md %q", log, sequenceFile(main, "main/index.md"))
	}
}

// The gain's file taken away by hand while the old place is whole: nothing
// more is put, so the old place keeps its lists.json with the list too.
func TestFinishBesideStaysWhereTheGainIsGone(t *testing.T) {
	st, main, dev, _ := routedStore(t)
	finishRestBeside(t, st, SequenceMove)
	finishRestRemove(t, dev, "moved.md")
	finishRestStays(t, st, main, dev, nil, `its gain in the store "dev" isn't there any more`)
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

// A move with a page re-pointed in a third store: where the old place
// can't follow, that page isn't put either; put already, the log says it
// was changed and never calls it a copy to take away.
func TestFinishBesideOfThreeStores(t *testing.T) {
	for _, landed := range []int{1, 2} {
		t.Run(strconv.Itoa(landed), func(t *testing.T) {
			st, main, _, _ := routedStore(t)
			st.repos.keys = append(st.repos.keys, "ops")
			ops := st.repoOf("ops")
			finishFirstPut(t, ops, "ops/index.md", "# ops\n")
			if err := st.GitSetup(); err != nil {
				t.Fatal(err)
			}
			parts := 0
			st.Steps = func(step Step, _ Landing) error {
				if step == StepPart {
					parts++
				}
				if parts == landed {
					return errors.New("killed")
				}
				return nil
			}
			pages, err := st.openPagesNow()
			if err != nil {
				t.Fatal(err)
			}
			now, err := sequenceRead(t.Context(), pages, "ops/index.md")
			if err != nil {
				t.Fatal(err)
			}
			l := sequenceIntentMove(t, st)
			l.Writes = append(l.Writes, routedText("ops/index.md", "to dev\n"), routedText("main/links.md", "to dev\n"))
			l.Expect = append(l.Expect, storage.Expect{Rel: "ops/index.md", At: now.at}, storage.Expect{Rel: "main/links.md"})
			_, _ = st.LandSequence(t.Context(), l, sequenceIntentMoveSays())
			st.Steps = nil
			if _, f := sequenceIntentOf(t, st); len(f.Parts) != 4 || !f.Parts[landed-1].placed() || f.Parts[landed].placed() {
				t.Fatalf("parts %+v, want %d of 4 landed", f.Parts, landed)
			}
			finishFirstPut(t, main, "main/index.md", "# edited\n")
			log := finishStderr(t, func() { finishStart(t, st) })
			want := map[int]string{1: "# ops\n", 2: "to dev\n"}[landed]
			if sequenceFile(ops, "ops/index.md") != want || sequenceFile(main, "main/links.md") != "" || sequenceFile(main, "main/index.md") != "# edited\n" || len(sequenceIntentDirs(t, st)) != 0 {
				t.Errorf("ops/index.md %q, main/links.md %q, main/index.md %q, intents %v", sequenceFile(ops, "ops/index.md"), sequenceFile(main, "main/links.md"), sequenceFile(main, "main/index.md"), sequenceIntentDirs(t, st))
			}
			if !strings.Contains(log, `copies left in the store "dev": dev/moved.md`) || strings.Contains(log, `copies left in the store "ops"`) ||
				strings.Contains(log, `changed in the store "ops", no copies: ops/index.md`) != (landed == 2) {
				t.Errorf("the log %q", log)
			}
		})
	}
}
