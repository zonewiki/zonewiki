package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/router"
	"zonewiki/internal/storage"
)

// notMadeNothing: st holds dev alone, at the commit head, no intent of a
// sequence is open, and nothing is at the places of the other stores nor in
// .zone/tmp.
func notMadeNothing(t *testing.T, st *Store, what, head string) {
	t.Helper()
	if keys := takeFolderKeys(st); !slices.Equal(keys, []storage.StoreKey{"dev"}) {
		t.Errorf("%s: keys %q, want dev alone", what, keys)
	}
	for _, rel := range []string{"plans", "~"} {
		if _, err := os.Lstat(filepath.Join(st.Cfg.Data, rel)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: %s is there (%v)", what, rel, err)
		}
	}
	if st.Cfg.Caps.History {
		if got := storeGit(t, st, "dev", "rev-parse", "HEAD"); got != head {
			t.Errorf("%s: dev has a new commit", what)
		}
	}
	if b, err := os.ReadFile(filepath.Join(st.Cfg.Data, "dev", "p.md")); err != nil || string(b) != "# p\n" {
		t.Errorf("%s: dev/p.md %q, %v", what, b, err)
	}
	if es, err := os.ReadDir(st.StatePath(sequencesFolder)); err != nil && !errors.Is(err, fs.ErrNotExist) || len(es) > 0 {
		t.Errorf("%s: open sequences %v (%v)", what, es, err)
	}
	tmpEmpty(t, st)
}

// notMadeSaid: err is ErrNotMade, said as pagefiles.StoreAway says it, which
// names no store.
func notMadeSaid(err error) bool {
	return errors.Is(err, router.ErrNotMade) && !errors.Is(err, storage.ErrBadName) && err.Error() == pagefiles.StoreAway(storage.ErrStoreAway).Error()
}

// A store that comes into the table while a landing, or a move's check, looks
// for it is never called none of the wiki's: it is there, or not made yet.
func TestAStoreMadeBetweenTheLooksIsNoNone(t *testing.T) {
	t.Parallel()
	st := scannedStore(t, true)
	if err := st.makeStore("plans"); err != nil {
		t.Fatal(err)
	}
	with := st.repos.keys
	without := slices.DeleteFunc(slices.Clone(with), func(k storage.StoreKey) bool { return k == "plans" })
	put := func(keys []storage.StoreKey) {
		st.repos.Lock()
		defer st.repos.Unlock()
		st.putKeysLocked(slices.Clone(keys))
	}
	for what, ask := range map[string]func() error{
		"a landing":      func() error { _, err := st.storeFor(storage.Landing{Also: []string{"plans/p.md"}}); return err },
		"a move's check": func() error { return st.SequenceHistoryRefused("plans") },
	} {
		none, last := 0, error(nil)
		for range 5000 {
			put(without)
			made := make(chan bool)
			go func() { put(with); close(made) }()
			for err := ask(); err != nil; err = ask() { // asked over and over while it comes
				if !errors.Is(err, router.ErrNotMade) {
					none, last = none+1, err
				}
			}
			<-made
		}
		if none > 0 {
			t.Errorf("%s: %d of 5000 times none of the wiki's: %v", what, none, last)
		}
	}
}

// No landing and no sequence makes a store: into a listed one that isn't
// made yet, a made space's or a private one's, each is refused with why, of
// writes, of files on disk, of both, a draft or one that only expects, and a
// sequence whichever part goes there. Nothing is written, in the store that
// is there neither, with git and without.
func TestNoWriteMakesAStore(t *testing.T) {
	t.Parallel()
	for _, git := range []bool{true, false} {
		st := scannedStore(t, git)
		if _, err := madeLand(t, st, "dev/p.md", "# p\n"); err != nil {
			t.Fatal(err)
		}
		head := ""
		if git {
			head = storeGit(t, st, "dev", "rev-parse", "HEAD")
		}
		for _, key := range []string{"plans", "~/alice/journal"} {
			rel := key + "/q.md"
			onDisk := filepath.Join(st.Cfg.Data, filepath.FromSlash(rel)) // removed: not there
			put := routedText(rel, "# q\n")
			for what, l := range map[string]Landing{
				"a write":           {Writes: []storage.Write{put}},
				"a draft":           {Writes: []storage.Write{put}, Draft: true},
				"files on disk":     {Paths: []string{onDisk}},
				"writes and files":  {Writes: []storage.Write{put}, Paths: []string{onDisk}},
				"writes and also":   {Writes: []storage.Write{put}, Also: []string{onDisk}},
				"a write, expected": {Writes: []storage.Write{put}, Expect: []storage.Expect{{Rel: rel, At: storage.Stamp{}}}},
			} {
				l.User, l.Message, l.AsksNoRoom = "alice", "Write", true
				what += " in " + key
				if _, err := st.LandWrites(t.Context(), l); !notMadeSaid(err) {
					t.Errorf("%s: %v, want ErrNotMade in plain words", what, err)
				}
				notMadeNothing(t, st, what, head)
			}
			for what, ws := range map[string][]storage.Write{
				"a move into":       {{Rel: "dev/p.md"}, put},
				"a gain beside":     {routedText("dev/new.md", "# new\n"), put},
				"a gain, the other": {put, routedText("dev/new.md", "# new\n")},
				"a move out of":     {routedText("dev/new.md", "# new\n"), {Rel: rel}},
				"in one store":      {put},
			} {
				for _, kind := range []string{SequenceMove, SequenceTasks} {
					_, err := st.LandSequence(t.Context(), Landing{User: "alice", Message: "Both", AsksNoRoom: true, Writes: ws}, sequenceSays(kind))
					if !notMadeSaid(err) {
						t.Errorf("a sequence, %s %s: %v, want ErrNotMade in plain words", what, key, err)
					}
					notMadeNothing(t, st, "a sequence, "+what+" "+key, head)
				}
			}
		}
	}
}

// A store that goes between two parts of a sequence: the first part is in
// place, so the answer is that the change is made in part, never the refusal
// that says nothing was written; of a part that puts and of one that takes
// away. Before the first part it is that refusal, no intent left.
func TestAStoreAwayAfterThePartBeforeIsNoRefusal(t *testing.T) {
	t.Parallel()
	for what, last := range map[string]storage.Write{"puts": routedText("plans/q.md", "# q\n"), "takes away": {Rel: "plans/old.md"}} {
		for _, at := range []Step{StepIntent, StepPart} {
			st := scannedStore(t, true)
			for _, rel := range []string{"dev/first.md", "plans/old.md"} { // both stores made
				if _, err := madeLand(t, st, rel, "# p\n"); err != nil {
					t.Fatal(err)
				}
			}
			st.Steps = func(step Step, _ Landing) error {
				if step == at {
					st.Steps = nil
					st.repos.Lock()
					defer st.repos.Unlock()
					st.putKeysLocked(slices.DeleteFunc(slices.Clone(st.repos.keys), func(k storage.StoreKey) bool { return k == "plans" || at == StepIntent && k == "dev" }))
				}
				return nil
			}
			_, err := st.LandSequence(t.Context(), Landing{User: "alice", AsksNoRoom: true, Writes: []storage.Write{routedText("dev/n.md", "# n\n"), last}}, sequenceSays(SequenceMove))
			_, lerr := os.Lstat(filepath.Join(st.Cfg.Data, "dev", "n.md"))
			if written := lerr == nil; written != (at == StepPart) {
				t.Fatalf("%s, %s: the first part written %v", what, at, written)
			}
			if _, refused := refusal.RefusalOf(err); refused != (at == StepIntent) || pagefiles.WrittenAnyway(err) != (at == StepPart) || !errors.Is(err, storage.ErrStoreAway) {
				t.Errorf("%s, %s: %v (refused %v, written %v)", what, at, err, refused, pagefiles.WrittenAnyway(err))
			}
			if open, oerr := st.OpenSequences(); oerr != nil || len(open) != map[Step]int{StepPart: 1}[at] {
				t.Errorf("%s, %s: %d sequences open (%v)", what, at, len(open), oerr)
			}
		}
	}
}
