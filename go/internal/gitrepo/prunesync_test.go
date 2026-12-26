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
// the rest, each the very file that was there when the folder was synced
// (git may write a pack again under its name). So too where the user's git
// config asks for bitmaps and for kept packs packed again.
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
	before, loose := packsOf(t, r), pruneSyncLoose(t, r)
	broken := errors.New("the disk refuses")
	answer := broken
	var synced map[string]os.FileInfo // the packs there at the last sync
	pruneSyncSeen(t, r, func() error {
		for _, p := range before {
			if !slices.Contains(packsOf(t, r), p) {
				t.Errorf("%s removed before the sync", p)
			}
		}
		if got := pruneSyncLoose(t, r); got != loose {
			t.Errorf("%s loose objects at the sync, %s before", got, loose)
		}
		synced = map[string]os.FileInfo{}
		for _, p := range packsOf(t, r) {
			info, err := os.Stat(p)
			if err != nil {
				t.Error(err)
			}
			synced[p] = info
		}
		return answer
	})
	if _, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now()); res.Code == 0 || !strings.Contains(res.Stderr, "can't be synced") {
		t.Errorf("unsynced: %+v", res)
	}
	if got := pruneSyncLoose(t, r); got != loose || synced == nil {
		t.Errorf("unsynced: %s loose objects left of %s, synced %v", got, loose, synced)
	}
	if _, cruft, err := r.joinable(); err != nil || len(cruft) != 0 {
		t.Errorf("unsynced: cruft packs %q (%v): the repack began before the pack of what is reached was on disk", cruft, err)
	}
	for _, p := range before {
		if !slices.Contains(packsOf(t, r), p) {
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
	left := packsOf(t, r)
	if _, cruft, err := r.joinable(); err != nil || len(left) != 2 || len(cruft) != 1 {
		t.Errorf("packs %q, cruft %q: want one and a cruft pack", left, cruft)
	}
	for _, p := range left {
		if info, err := os.Stat(p); err != nil || synced[p] == nil || !os.SameFile(synced[p], info) {
			t.Errorf("%s was never synced, or written again since (%v)", p, err)
		}
	}
	must(t, r, Call{}, "fsck", "--full")
}

// A prune that syncs gets through where the user's git config asks for
// bitmaps and the repository borrows objects of another: git says on stderr
// that it writes no bitmap there, which would stop the prune between its two
// repacks, one more whole pack left each time.
func TestPruneUnreachableSyncedWithBitmapsAndAlternates(t *testing.T) {
	r, other := pruneRepo(t), repo(t)
	commitFiles(t, other, Call{}, 500, 1)
	must(t, r, Call{}, "config", "repack.writeBitmaps", "true")
	alternates := filepath.Join(r.Dir, ".git", "objects", "info", "alternates")
	if err := os.WriteFile(alternates, []byte(filepath.Join(other.Dir, ".git", "objects")+"\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	old := pruneLoose(t, r, "old loose\n")
	pruneAgeAll(t, r)
	r.Sync = true
	pruneSyncSeen(t, r, func() error { return nil })
	if _, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now()); res.Code != 0 || pruneHas(r, old) {
		t.Errorf("prune %+v; the old object kept: %v", res, pruneHas(r, old))
	}
	if left := packsOf(t, r); len(left) != 1 {
		t.Errorf("packs %q: want one", left)
	}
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

// SyncWhole syncs .git with HEAD and config in it, says the disk's error,
// and does nothing for a repository that doesn't sync.
func TestSyncWholeSyncsTheRepositorysOwnFolder(t *testing.T) {
	r := repo(t)
	var mu sync.Mutex
	var seen []string
	var answer error
	was := atomicfile.SyncFile
	atomicfile.SyncFile = func(f *os.File) error {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, f.Name())
		return answer
	}
	t.Cleanup(func() { atomicfile.SyncFile = was })
	r.Sync = false
	if err := r.SyncWhole(); err != nil || len(seen) != 0 {
		t.Errorf("a repository that doesn't sync: %v, synced %q", err, seen)
	}
	r.Sync = true
	if err := r.SyncWhole(); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{".git", ".git/HEAD", ".git/config"} {
		if !slices.Contains(seen, filepath.Join(r.Dir, rel)) {
			t.Errorf("%s isn't synced", rel)
		}
	}
	answer = errors.New("the disk refuses")
	if err := r.SyncWhole(); !errors.Is(err, answer) {
		t.Errorf("a disk that refuses gives %v", err)
	}
}
