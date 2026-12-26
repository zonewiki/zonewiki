package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// cruftPacksRepo: a repository with a cruft pack (git repack --cruft) of
// one blob no commit reaches, written with text, and the blob's id; its
// history packed beside it.
func cruftPacksRepo(t *testing.T, text string) (r Repo, cruft, blob string) {
	t.Helper()
	r = repo(t)
	commitFiles(t, r, Call{}, 0, 3)
	blob = strings.TrimSpace(must(t, r, Call{Input: text}, "hash-object", "-w", "--stdin"))
	must(t, r, Call{}, "repack", "-a", "-d", "-q", "--cruft", "--cruft-expiration=2.weeks.ago")
	mtimes, _ := filepath.Glob(filepath.Join(r.packDir(), "*.mtimes"))
	if len(mtimes) != 1 {
		t.Fatalf("cruft packs: %v", mtimes)
	}
	return r, strings.TrimSuffix(mtimes[0], ".mtimes") + ".pack", blob
}

// cruftPacksOf: the objects the pack at path holds (its index's).
func cruftPacksOf(t *testing.T, r Repo, path string) string {
	t.Helper()
	return must(t, r, Call{}, "verify-pack", "-v", strings.TrimSuffix(path, ".pack")+".idx")
}

// A cruft pack (git's, of what nothing reaches, each object's age in its
// .mtimes) is left out of a join: not counted by TimeToJoin, not among
// the packs Join returns for Drop, and its objects not copied into the
// joined pack, where they would take a fresh age and never expire. Four
// small packs beside it are not yet to be joined; a fifth is.
func TestJoinLeavesACruftPackOut(t *testing.T) {
	r, cruft, blob := cruftPacksRepo(t, "nothing reaches this\n")
	ctx := context.Background()
	for first := 10; len(packsOf(t, r)) < packsMany+1; first += 3 {
		commitFiles(t, r, Call{}, first, 3)
		must(t, r, Call{}, "repack", "-q")
	}
	if r.TimeToJoin() {
		t.Errorf("%d packs, one of them a cruft pack: not yet to be joined", len(packsOf(t, r)))
	}
	commitFiles(t, r, Call{}, 100, 3)
	must(t, r, Call{}, "repack", "-q")
	if !r.TimeToJoin() {
		t.Fatalf("%d packs beside the cruft pack: to be joined", len(packsOf(t, r))-1)
	}
	before := packsOf(t, r)
	old, res := r.Join(ctx, time.Minute, &sync.Mutex{})
	if res.Code != 0 || len(old.Old) != len(before)-1 || slicesContain(old.Old, cruft) {
		t.Fatalf("join: %+v, %d to drop of %d, the cruft pack among them: %v", res, len(old.Old), len(before), slicesContain(old.Old, cruft))
	}
	r.Drop(old)
	for _, p := range packsOf(t, r) {
		if p != cruft && strings.Contains(cruftPacksOf(t, r, p), blob) {
			t.Errorf("the joined pack %s holds the cruft pack's blob", filepath.Base(p))
		}
	}
	if got := packsOf(t, r); len(got) != 2 || !slicesContain(got, cruft) {
		t.Errorf("after the drop: %v, the cruft pack there: %v", got, slicesContain(got, cruft))
	}
	if res := r.Run(ctx, Call{Timeout: time.Minute}, "cat-file", "-e", blob); res.Code != 0 {
		t.Errorf("the cruft pack's blob is gone: %s", res.Stderr)
	}
}

// A blob only in a cruft pack that a commit names after it was written
// there (its loose copy taken away as packed) stays in the cruft pack
// through a join and its drop: nothing a commit reaches is lost.
func TestJoinKeepsAReachableBlobThatIsOnlyInACruftPack(t *testing.T) {
	r, cruft, blob := cruftPacksRepo(t, "named later\n")
	ctx := context.Background()
	if err := os.WriteFile(filepath.Join(r.Dir, "later.txt"), []byte("named later\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	commitFiles(t, r, Call{}, 10, 3) // adds later.txt too
	must(t, r, Call{}, "prune-packed")
	if _, err := os.Stat(filepath.Join(r.Dir, ".git", "objects", blob[:2], blob[2:])); err == nil {
		t.Fatal("the blob is loose too: the test shows nothing")
	}
	old, res := r.Join(ctx, time.Minute, &sync.Mutex{})
	if res.Code != 0 || len(old.Old) == 0 || slicesContain(old.Old, cruft) {
		t.Fatalf("join: %+v, to drop %v", res, old)
	}
	r.Drop(old)
	listed := must(t, r, Call{}, "rev-list", "--objects", "--no-object-names", "--all")
	if res := r.Run(ctx, Call{Timeout: time.Minute, Input: listed}, "cat-file", "--batch-check"); res.Code != 0 || strings.Contains(res.Stdout, " missing") {
		t.Errorf("a reachable blob was lost: %s%s", res.Stdout, res.Stderr)
	}
	if got := must(t, r, Call{}, "show", "HEAD:later.txt"); got != "named later\n" {
		t.Errorf("later.txt: %q", got)
	}
}

// A cruft pack another git is still writing goes when that git fails, so a
// join takes its objects along: left out as a finished one is, a blob only
// it and an old pack held was in no pack after the drop.
func TestJoinTakesInACruftPackNotNamedYet(t *testing.T) {
	r, cruft, blob := cruftPacksRepo(t, "in an old pack too\n")
	failed := besideGCUnnamed(t, cruft, 0)
	must(t, r, Call{Input: blob + "\n"}, "pack-objects", "-q", filepath.Join(r.packDir(), "pack"))
	old, res := r.Join(context.Background(), time.Minute, &sync.Mutex{})
	if res.Code != 0 || len(old.Old) != 3 {
		t.Fatalf("join: %+v, to drop %v", res, old)
	}
	if res := r.Drop(old); res.Code != 0 {
		t.Fatalf("drop: %+v", res)
	}
	failed()
	if !pruneHas(r, blob) {
		t.Error("the blob is gone")
	}
}

// A .mtimes without its pack (a removal cut off) is no cruft pack: the
// packs beside it are joined and dropped as ever.
func TestAStrayMtimesIsNoCruftPack(t *testing.T) {
	r := repo(t)
	ctx := context.Background()
	for first := 0; first < 6; first += 3 {
		commitFiles(t, r, Call{}, first, 3)
		must(t, r, Call{}, "repack", "-q")
	}
	stray := filepath.Join(r.packDir(), "pack-"+strings.Repeat("0", 40)+".mtimes")
	if err := os.WriteFile(stray, []byte("x"), 0o666); err != nil {
		t.Fatal(err)
	}
	old, res := r.Join(ctx, time.Minute, &sync.Mutex{})
	if res.Code != 0 || len(old.Old) != 2 {
		t.Fatalf("join beside a stray .mtimes: %+v, to drop %v", res, old)
	}
	r.Drop(old)
	if got := packsOf(t, r); len(got) != 1 {
		t.Errorf("after the drop: %v", got)
	}
}
