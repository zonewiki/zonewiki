package store

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// packStepsRepo: dev of a wiki in two repositories, with two packs, whose
// objects are loose too; a pack that syncs its name.
func packStepsRepo(t *testing.T) (*Store, *repo) {
	t.Helper()
	st, _, dev := perRepoStore(t, true)
	st.Cfg.Sync = true
	for i := range 2 {
		makeRepoGit(t, dev.dir(), "repack", "-q")
		joinBesideCommit(t, st, dev, i)
	}
	return st, dev
}

// joinBesideCommit: a commit on r's branch of a new file i, as the wiki
// commits (under CommitMu).
func joinBesideCommit(t *testing.T, st *Store, r *repo, i int) {
	t.Helper()
	st.CommitMu.Lock()
	defer st.CommitMu.Unlock()
	name := fmt.Sprintf("beside%d.md", i)
	if err := os.WriteFile(filepath.Join(r.dir(), name), []byte(strings.Repeat(name+"\n", 50)), 0o666); err != nil {
		t.Fatal(err)
	}
	makeRepoGit(t, r.dir(), "add", name)
	makeRepoGit(t, r.dir(), "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", name)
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

// The commit lock a pack waits for is the wiki's (CommitMu): it is written
// beside a commit, and removes the loose objects after it.
func TestPackNowWaitsForTheCommitLock(t *testing.T) {
	st, dev := packStepsRepo(t)
	packs, loose := len(packStepsPacks(t, dev)), dev.gitRepo().LooseObjects()
	if !dev.packing.Claim() {
		t.Fatal("a pack runs")
	}
	st.CommitMu.Lock()
	done := packStepsRun(func() { dev.packNow(0) })
	waits := packStepsWaits(t, "PackNow", done)
	if p, l := len(packStepsPacks(t, dev)), dev.gitRepo().LooseObjects(); !waits || p != packs+1 || l != loose {
		t.Errorf("beside a commit: waits %v, %d packs of %d, %d loose objects of %d", waits, p, packs, l, loose)
	}
	st.CommitMu.Unlock()
	<-done
	if l := dev.gitRepo().LooseObjects(); l != 0 || dev.packing.Runs() {
		t.Errorf("after the commit: %d loose objects, still running %v", l, dev.packing.Runs())
	}
}

// The start's prune too waits for the wiki's commit lock, before its first
// git.
func TestPruneAtStartWaitsForTheCommitLock(t *testing.T) {
	st, dev := packStepsRepo(t)
	if err := st.TakeFolderLock(); err != nil {
		t.Skip("no folder lock here:", err)
	}
	t.Cleanup(func() { st.folderLock.Close() })
	old := perRepoOldBlob(t, st, dev)
	before := packStepsPacks(t, dev)
	st.CommitMu.Lock()
	done := packStepsRun(func() { st.pruneAtStart([]*repo{dev}, true) })
	waits := packStepsWaits(t, "PruneNow", done)
	if p := packStepsPacks(t, dev); !waits || !slices.Equal(p, before) || !perRepoHas(dev, old) {
		t.Errorf("beside a commit: waits %v, packs %q, before %q, old blob there %v", waits, p, before, perRepoHas(dev, old))
	}
	st.CommitMu.Unlock()
	<-done
	if perRepoHas(dev, old) {
		t.Error("after the commit: the old blob isn't pruned")
	}
}
