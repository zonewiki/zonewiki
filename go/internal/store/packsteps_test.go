package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/plaintest"
)

// packStepsRepo: dev of a wiki in two repositories, with two packs, whose
// objects are loose too; a pack that syncs its name.
func packStepsRepo(t *testing.T) (*Store, *repo) {
	t.Helper()
	st, _, dev := perRepoStore(t, true)
	st.Cfg.Sync = true
	for i := range 2 {
		cloneGit(t, dev.dir(), "repack", "-q")
		joinBesideCommit(t, st, dev, i)
	}
	return st, dev
}

// packStepsPacks: r's packs.
func packStepsPacks(t *testing.T, r *repo) []string {
	t.Helper()
	packs, err := filepath.Glob(filepath.Join(r.dir(), ".git", "objects", "pack", "*.pack"))
	if err != nil {
		t.Fatal(err)
	}
	return packs
}

// packStepsRun runs f beside the test; done closes when it ended.
func packStepsRun(f func()) (done chan struct{}) {
	done = make(chan struct{})
	go func() { defer close(done); f() }()
	return done
}

// packStepsWaits: true once the function by (the end of its name) waits for
// a mutex it locks itself, as the goroutines' stacks say; false where done
// closed first, so f of packStepsRun never waited.
func packStepsWaits(t *testing.T, by string, done <-chan struct{}) bool {
	t.Helper()
	for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		select {
		case <-done:
			return false
		default:
		}
		buf := make([]byte, 1<<20)
		for stack := range strings.SplitSeq(string(buf[:runtime.Stack(buf, true)]), "\n\n") {
			lines := strings.Split(stack, "\n")
			lock := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "sync.(*Mutex).Lock(") })
			if lock >= 0 && lock+2 < len(lines) && strings.Contains(lines[lock+2], "."+by+"(") {
				return true
			}
		}
	}
	t.Fatalf("%s neither waits nor ends", by)
	return false
}

// A pack is written beside a commit, and removes the loose objects only
// under the commit lock.
func TestPackNowWaitsForTheCommitLock(t *testing.T) {
	st, dev := packStepsRepo(t)
	packs, loose := len(packStepsPacks(t, dev)), (Repo{dev.gitRepo()}).LooseObjects()
	if !dev.packing.Claim() {
		t.Fatal("a pack runs")
	}
	st.CommitMu.Lock()
	done := packStepsRun(func() { dev.packNow(0) })
	waits := packStepsWaits(t, "PackNow", done)
	if p, l := len(packStepsPacks(t, dev)), (Repo{dev.gitRepo()}).LooseObjects(); !waits || p != packs+1 || l != loose {
		t.Errorf("beside a commit: waits %v, %d packs of %d, %d loose objects of %d", waits, p, packs, l, loose)
	}
	st.CommitMu.Unlock()
	<-done
	if l := (Repo{dev.gitRepo()}).LooseObjects(); l != 0 || dev.packing.Runs() {
		t.Errorf("after the commit: %d loose objects, still running %v", l, dev.packing.Runs())
	}
}

// A join lists the packs it stands for under the commit lock, writes and
// syncs its own without it, and has it again before it drops the first.
func TestJoinPacksWaitsForTheCommitLockTwice(t *testing.T) {
	st, dev := packStepsRepo(t)
	before, loose := packStepsPacks(t, dev), (Repo{dev.gitRepo()}).LooseObjects()
	free := false
	syncNamesFailing(t, func(path string) bool {
		if strings.HasSuffix(path, "/objects/pack") {
			free = st.CommitMu.TryLock() // a commit began: the test lets it go
		}
		return false
	})
	st.CommitMu.Lock()
	var res gitrepo.Result
	done := packStepsRun(func() { res = Repo{dev.gitRepo()}.JoinPacks(&st.CommitMu) })
	if waits := packStepsWaits(t, "Join", done); !waits || !slices.Equal(packStepsPacks(t, dev), before) {
		t.Errorf("a join beside a commit: waits %v, packs %q, before %q", waits, packStepsPacks(t, dev), before)
	}
	st.CommitMu.Unlock()
	waits := packStepsWaits(t, "JoinPacks", done)
	if p, l := packStepsPacks(t, dev), (Repo{dev.gitRepo()}).LooseObjects(); !waits || !free || len(p) != len(before)+1 || l != loose {
		t.Errorf("a commit since the join was written: waits %v, lock free %v, packs %q, before %q, %d loose objects of %d", waits, free, p, before, l, loose)
	}
	if free {
		st.CommitMu.Unlock()
	}
	<-done
	if p, l := packStepsPacks(t, dev), (Repo{dev.gitRepo()}).LooseObjects(); res.Code != 0 || len(p) != 1 || l != 0 {
		t.Errorf("after the commit: %+v, packs %q, %d loose objects", res, p, l)
	}
}

// The start's prune runs no git before it has the commit lock.
func TestPruneWaitsForTheCommitLock(t *testing.T) {
	st, dev := packStepsRepo(t)
	old := perRepoOldBlob(t, st, dev)
	before := packStepsPacks(t, dev)
	st.CommitMu.Lock()
	pruned := false
	done := packStepsRun(func() { pruned = Repo{dev.gitRepo()}.PruneNow(st.Now(), &st.CommitMu) })
	waits := packStepsWaits(t, "PruneNow", done)
	if p := packStepsPacks(t, dev); !waits || !slices.Equal(p, before) || !perRepoHas(dev, old) {
		t.Errorf("beside a commit: waits %v, packs %q, before %q, old blob there %v", waits, p, before, perRepoHas(dev, old))
	}
	st.CommitMu.Unlock()
	<-done
	if !pruned || perRepoHas(dev, old) {
		t.Errorf("after the commit: pruned %v, old blob there %v", pruned, perRepoHas(dev, old))
	}
}

// Where a step of a pack or a join fails, what comes after it removes
// nothing: no pack, and no loose object, though each is in a pack.
func TestAPackThatFailsRemovesNothing(t *testing.T) {
	join := func(st *Store, r *repo) { Repo{r.gitRepo()}.JoinPacks(&st.CommitMu) }
	pack := func(_ *Store, r *repo) { r.packNow(0) }
	for _, c := range []struct {
		name, git string // git: the command that fails
		run       func(*Store, *repo)
		cut       bool // the new pack's index is gone once it was written
	}{
		{"the pack isn't written", "repack", pack, false},
		{"the join isn't written", "pack-objects", join, false},
		{"the join isn't whole", "", join, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			st, dev := packStepsRepo(t)
			before, loose := packStepsPacks(t, dev), (Repo{dev.gitRepo()}).LooseObjects()
			syncNamesFailing(t, func(path string) bool {
				for _, p := range packStepsPacks(t, dev) {
					if c.cut && strings.HasSuffix(path, "/objects/pack") && !slices.Contains(before, p) {
						_ = os.Remove(strings.TrimSuffix(p, ".pack") + ".idx")
					}
				}
				return false
			})
			t.Run("run", func(t *testing.T) {
				if c.git != "" {
					plaintest.FailingGit(t, c.git)
				}
				c.run(st, dev)
			})
			after := packStepsPacks(t, dev)
			for _, p := range before {
				if !slices.Contains(after, p) {
					t.Errorf("%s removed", p)
				}
			}
			if l := (Repo{dev.gitRepo()}).LooseObjects(); l != loose || loose == 0 {
				t.Errorf("%d loose objects of %d", l, loose)
			}
		})
	}
}

// packStepsHeld: whether the commit lock is held while the last git of f,
// whose arguments hold word, runs: that git waits until it was asked.
func packStepsHeld(t *testing.T, st *Store, word string, f func()) bool {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\ncd '" + bin + "' && case \" $* \" in *\" " + word + " \"*) touch at; while [ ! -e asked ]; do sleep 0.01; done ;; esac\ncd \"$OLDPWD\" && exec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	done := packStepsRun(f)
	for {
		select {
		case <-done:
			t.Fatalf("no git with %s ran", word)
		case <-time.After(5 * time.Millisecond):
		}
		if _, err := os.Stat(filepath.Join(bin, "at")); err == nil {
			break
		}
	}
	free := st.CommitMu.TryLock()
	if free {
		st.CommitMu.Unlock()
	}
	if err := os.WriteFile(filepath.Join(bin, "asked"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	<-done
	return !free
}

// What removes objects has the commit lock still as its last git runs, and
// lets it go then.
func TestTheCommitLockIsHeldToARemovalsEnd(t *testing.T) {
	for _, c := range []struct {
		name, git string
		run       func(*Store, *repo)
	}{
		{"a pack", "prune-packed", func(_ *Store, r *repo) { r.packNow(0) }},
		{"a join", "prune-packed", func(st *Store, r *repo) { Repo{r.gitRepo()}.JoinPacks(&st.CommitMu) }},
		{"a prune", "commit-graph", func(st *Store, r *repo) { Repo{r.gitRepo()}.PruneNow(st.Now(), &st.CommitMu) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			st, dev := packStepsRepo(t)
			perRepoOldBlob(t, st, dev)
			if !packStepsHeld(t, st, c.git, func() { c.run(st, dev) }) {
				t.Errorf("git %s ran without the commit lock", c.git)
			}
			if !st.CommitMu.TryLock() {
				t.Fatal("the commit lock is still held")
			}
			st.CommitMu.Unlock()
		})
	}
}
