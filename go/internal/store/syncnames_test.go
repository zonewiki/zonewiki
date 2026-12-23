package store

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/atomicfile"
)

// syncNamesFailing: atomicfile.SyncFile swapped till the test ends for one
// that fails where fails says so of the path, and syncs nothing.
func syncNamesFailing(t *testing.T, fails func(path string) bool) {
	var mu sync.Mutex
	set(t, &atomicfile.SyncFile, func(f *os.File) error {
		mu.Lock()
		defer mu.Unlock()
		if fails(f.Name()) {
			return errors.New("the disk refuses")
		}
		return nil
	})
}

// Where the packs' folder can't be synced, a pack removes no loose object
// and a join no pack: a power cut could lose the new pack's name. Once it
// can be, they go. With ZONE_SYNC off it isn't synced.
func TestPacksUnsyncedRemoveNothing(t *testing.T) {
	st := firstWriteStore(t, true)
	st.Cfg.Sync = true
	r := st.repoOf("dev")
	write := func(text string) {
		t.Helper()
		if _, err := firstWriteLand(t, st, "dev/p.md", text); err != nil {
			t.Fatal(err)
		}
	}
	packs := func() []string {
		return must(filepath.Glob(filepath.Join(r.dir(), ".git", "objects", "pack", "*.pack")))
	}
	broken := true
	write("one\n")
	syncNamesFailing(t, func(path string) bool { return broken && strings.HasSuffix(path, "/objects/pack") })
	loose := r.looseObjects()
	r.packNow(0)
	if got := r.looseObjects(); loose == 0 || got != loose || len(packs()) != 1 {
		t.Errorf("the packs' folder unsynced: %d loose objects of %d, packs %q", got, loose, packs())
	}
	broken = false
	r.packNow(0)
	if got := r.looseObjects(); got != 0 {
		t.Errorf("synced: %d loose objects left", got)
	}
	write("two\n")
	r.packNow(0)
	before := packs()
	broken = true
	if res := st.JoinPacks(r.gitRepo()); len(before) != 2 || res.Code == 0 || !strings.Contains(res.Stderr, "can't be synced") {
		t.Errorf("a join of %q, unsynced: %+v", before, res)
	}
	for _, p := range before {
		if !slices.Contains(packs(), p) {
			t.Errorf("%s dropped, the joined pack's name not on disk", p)
		}
	}
	st.Cfg.Sync = false // broken still: not asked
	write("three\n")    // else the join makes the pack it made before, and drops none
	if res := st.JoinPacks(r.gitRepo()); res.Code != 0 || len(packs()) != 1 {
		t.Errorf("a join with ZONE_SYNC off: %+v, packs %q", res, packs())
	}
}

// A new space's repository is whole on disk before its rename: git init's
// files (HEAD, config), which git doesn't sync, and every folder of it. One
// that can't be synced is never put in place, and the next write makes it.
func TestFirstWriteSyncsTheRepositoryBeforeItsRename(t *testing.T) {
	st := firstWriteStore(t, true)
	st.Cfg.Sync = true
	place := filepath.Join(st.Cfg.Data, "plans")
	broken := true
	var early []string // synced in .zone/tmp, nothing at the place yet
	syncNamesFailing(t, func(path string) bool {
		if _, err := os.Lstat(place); errors.Is(err, os.ErrNotExist) && strings.HasPrefix(path, st.StatePath("tmp")) {
			early = append(early, path)
		}
		return broken && strings.HasSuffix(path, "/.git/HEAD")
	})
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err == nil {
		t.Error("a repository not on disk was put in place")
	}
	if _, err := os.Lstat(place); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("plans: %v, want nothing there", err)
	}
	firstWriteTmpEmpty(t, st)
	broken, early = false, nil
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/.git/HEAD", "/.git/config", "/.git/objects", "/.git/refs/heads", "/.git"} {
		if !slices.ContainsFunc(early, func(p string) bool { return strings.HasSuffix(p, want) }) {
			t.Errorf("%s isn't synced before the rename: %q", want, early)
		}
	}
}

// --init makes main/'s repository in place: git init's HEAD and config are
// on disk before the repository is listed as the wiki's, and where one
// can't be, it isn't listed.
func TestInitSyncsMainsRepositoryBeforeItsListed(t *testing.T) {
	for _, broken := range []string{"", "HEAD", "config"} {
		st := initFolderStore(t, "main/a.md")
		st.Cfg.Sync = true
		main := filepath.Join(st.Cfg.Data, "main")
		var early []string
		syncNamesFailing(t, func(path string) bool {
			if initFolderRepos(t, st) == "" {
				early = append(early, path)
			}
			return broken != "" && path == filepath.Join(main, ".git", broken)
		})
		var q string
		err := st.InitFolder(initFolderAsk(&q))
		if broken != "" {
			if err == nil || initFolderRepos(t, st) != "" {
				t.Errorf("%s unsynced: %v, listed %q", broken, err, initFolderRepos(t, st))
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{".git/HEAD", ".git/config", ".git/objects", ".git", "."} {
			if !slices.Contains(early, filepath.Join(main, want)) {
				t.Errorf("%s isn't synced before it is listed", want)
			}
		}
	}
}

// A part whose commit the start finds, its note cut off by a kill, is noted
// landed only once the commit's names are on disk; where they can't be, the
// sequence stays open, said in the log, and the next start finishes it. For
// the first part alone, and for one beside parts landed.
func TestFinishSyncsAFoundCommitBeforeItsNoted(t *testing.T) {
	for _, later := range []bool{false, true} {
		st, main, dev, _ := routedStore(t)
		finishRestCommitted(t, st, dev)
		if later { // the loss landed too, both notes cut off but the first's
			finishStart(t, st)
			finishFirstWhole(t, st, main, dev)
			st, main, dev, _ = routedStore(t)
			finishFirstKilled(t, st, dev, SequenceMove, finishRestAll)
			dir := sequenceIntentDirs(t, st)[0]
			for i, r := range []*repo{dev, main} {
				f, err := readPartFile(dir, i+1)
				if err != nil {
					t.Fatal(err)
				}
				if r == main {
					if err := os.Remove(filepath.Join(main.dir(), "index.md")); err != nil {
						t.Fatal(err)
					}
				}
				finishRestCommit(t, r, f.Message)
			}
		}
		st.Cfg.Sync = true
		at, broken := dev, true
		if later {
			at = main
		}
		syncNamesFailing(t, func(path string) bool { return broken && path == filepath.Join(at.dir(), ".git", "refs", "heads") })
		log := finishStderr(t, func() { _ = st.FinishSequences(t.Context()) })
		if len(sequenceIntentDirs(t, st)) != 1 || !strings.Contains(log, "can't be synced to disk") {
			t.Errorf("later %v: unsynced, %d sequences open, the log %q", later, len(sequenceIntentDirs(t, st)), log)
		}
		broken = false
		finishStart(t, st)
		finishFirstWhole(t, st, main, dev)
	}
}
