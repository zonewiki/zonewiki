package gitrepo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"zonewiki/internal/atomicfile"
)

// pruneSyncSeen swaps atomicfile.SyncFile till the test ends: at each sync
// of r's packs' folder answer is asked what it returns.
func pruneSyncSeen(t *testing.T, r Repo, answer func() error) {
	var mu sync.Mutex
	was := atomicfile.SyncFile
	atomicfile.SyncFile = func(f *os.File) error {
		mu.Lock()
		defer mu.Unlock()
		if f.Name() == r.packDir() {
			return answer()
		}
		return nil
	}
	t.Cleanup(func() { atomicfile.SyncFile = was })
}

// pruneSyncLoose: how many loose objects r has.
func pruneSyncLoose(t *testing.T, r Repo) string {
	t.Helper()
	n, _, _ := strings.Cut(must(t, r, Call{}, "count-objects"), " ")
	return n
}

// A prune of a repository that syncs removes no pack and no loose object
// before the new packs' names are on disk: where they can't be synced
// nothing is gone, and the next prune, the disk well, finishes it: what is
// old and unreachable gone, the young kept in the cruft pack, one pack of
// the rest, each there when the folder was synced. So too where the user's
// git config asks for bitmaps and for kept packs packed again.
func TestPruneUnreachableSyncsThePacksBeforeItRemoves(t *testing.T) {
	r := pruneRepo(t)
	must(t, r, Call{}, "repack", "-q")
	must(t, r, Call{}, "prune-packed")
	must(t, r, Call{}, "config", "repack.writeBitmaps", "true")
	must(t, r, Call{}, "config", "repack.packKeptObjects", "true")
	commitFiles(t, r, Call{}, 100, 1)
	oldLoose, oldPacked := pruneLoose(t, r, "old loose\n"), prunePacked(t, r, "old packed\n")
	pruneAgeAll(t, r)
	fresh := pruneLoose(t, r, "fresh loose\n")
	r.Sync = true
	before, loose := r.packs(), pruneSyncLoose(t, r)
	broken := errors.New("the disk refuses")
	answer := broken
	var synced []string // the packs there at the last sync
	pruneSyncSeen(t, r, func() error {
		for _, p := range before {
			if !slices.Contains(r.packs(), p) {
				t.Errorf("%s removed before the sync", p)
			}
		}
		if got := pruneSyncLoose(t, r); got != loose {
			t.Errorf("%s loose objects at the sync, %s before", got, loose)
		}
		synced = r.packs()
		return answer
	})
	if _, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now()); res.Code == 0 || !strings.Contains(res.Stderr, "can't be synced") {
		t.Errorf("unsynced: %+v", res)
	}
	if got := pruneSyncLoose(t, r); got != loose || synced == nil {
		t.Errorf("unsynced: %s loose objects left of %s, synced %q", got, loose, synced)
	}
	for _, p := range before {
		if !slices.Contains(r.packs(), p) {
			t.Errorf("unsynced: %s removed", p)
		}
	}
	answer = nil
	if _, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now()); res.Code != 0 {
		t.Fatalf("the disk well: %+v", res)
	}
	if pruneHas(r, oldLoose) || pruneHas(r, oldPacked) || !pruneHas(r, fresh) || pruneSyncLoose(t, r) != "0" {
		t.Errorf("old kept: %v, %v; fresh kept: %v; %s loose", pruneHas(r, oldLoose), pruneHas(r, oldPacked), pruneHas(r, fresh), pruneSyncLoose(t, r))
	}
	left := r.packs()
	if _, cruft := r.joinable(); len(left) != 2 || len(cruft) != 1 {
		t.Errorf("packs %q, cruft %q: want one and a cruft pack", left, cruft)
	}
	for _, p := range left {
		if !slices.Contains(synced, p) {
			t.Errorf("%s was never synced", p)
		}
	}
	must(t, r, Call{}, "fsck", "--full")
}

// A packs' folder that can't be looked at (here for a link to itself, which
// root can't pass either) is a failure, never "nothing to sync".
func TestSyncPacksFailsWhereTheFolderCantBeLookedAt(t *testing.T) {
	r := Repo{Dir: t.TempDir(), Sync: true}
	git := filepath.Join(r.Dir, ".git")
	if err := os.Symlink(git, git); err != nil {
		t.Fatal(err)
	}
	if res := r.SyncPacks(); res.Code == 0 {
		t.Error("taken for nothing to sync")
	}
}
