package gitrepo

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// pruneAfterLastRepack: a git first on PATH that runs the shell's words after
// a prune's second repack, its last reading.
func pruneAfterLastRepack(t *testing.T, words string) {
	t.Helper()
	runs := filepath.Join(t.TempDir(), "runs")
	joinAgainAfter(t, "repack", `echo >> "`+runs+`"; if [ "$(wc -l < "`+runs+`")" = 2 ]; then `+words+`; fi`)
}

// A pack with a .keep only while the prune's gits read (a fetch's till its
// refs are written, a backup's) stays: they left its objects out of the new
// packs, and removed after the .keep was gone it took the history along.
func TestAPruneKeepsAPackThatWasKeptWhileItRead(t *testing.T) {
	r, old, _, _ := pruneBesideRepo(t)
	keep := strings.TrimSuffix(old, ".pack") + ".keep"
	if err := os.WriteFile(keep, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	pruneAfterLastRepack(t, `rm "`+keep+`"`)
	_, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now())
	if _, err := os.Lstat(keep); err == nil {
		t.Errorf("the .keep is still there, the test shows nothing; prune %+v", res)
	}
	if !slices.Contains(packsOf(t, r), old) {
		t.Errorf("the pack kept meanwhile is gone; prune %+v", res)
	}
	besideGCWhole(t, r)
}

// A pack without its index isn't read by the prune's gits (another git is
// putting it there, its name first), so the prune doesn't remove it.
func TestAPruneKeepsAPackWithoutItsIndex(t *testing.T) {
	r, _, _, _ := pruneBesideRepo(t)
	other := repo(t)
	blob := must(t, other, Call{Input: "another git's, landing\n"}, "hash-object", "-w", "--stdin")
	id := must(t, other, Call{Input: blob}, "pack-objects", "-q", filepath.Join(r.packDir(), "pack"))
	pack := filepath.Join(r.packDir(), "pack-"+strings.TrimSpace(id)+".pack")
	if err := os.Remove(strings.TrimSuffix(pack, ".pack") + ".idx"); err != nil {
		t.Fatal(err)
	}
	if _, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now()); !slices.Contains(packsOf(t, r), pack) {
		t.Errorf("the pack without its index is gone; prune %+v", res)
	}
	besideGCWhole(t, r)
}

// Where every pack is kept by hand and only what is too old lies beside them,
// git has no pack to write: that is no failure, which each start would repeat.
func TestAPruneWhereEveryPackIsKept(t *testing.T) {
	r, old, _, _ := pruneBesideRepo(t)
	must(t, r, Call{}, "repack", "-q")
	must(t, r, Call{}, "prune-packed")
	loose := pruneLoose(t, r, "old loose\n")
	pruneAgeAll(t, r)
	packs := packsOf(t, r)
	for _, p := range packs {
		if err := os.WriteFile(strings.TrimSuffix(p, ".pack")+".keep", nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	_, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now())
	if left := packsOf(t, r); res.Code != 0 || pruneHas(r, loose) || !slices.Equal(left, packs) || !slices.Contains(left, old) {
		t.Errorf("prune %+v, the old loose blob there: %v, packs %q of %q", res, pruneHas(r, loose), left, packs)
	}
	besideGCWhole(t, r)
}

// A partial clone's promisor packs are written anew by each repack, under
// other names, which looks like another git's: such a repository is refused
// before anything is written, not after, which left more packs at each start.
// Nor are its packs joined, however many: that read the history and failed.
func TestAPruneRefusesAPartialCloneBeforeItWrites(t *testing.T) {
	r, old, _, _ := pruneBesideRepo(t)
	prunePacked(t, r, "promised\n")
	prunePacked(t, r, "promised too\n")
	for _, p := range packsOf(t, r) {
		if p != old {
			if err := os.WriteFile(strings.TrimSuffix(p, ".pack")+".promisor", nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	pruneAgeAll(t, r)
	packs := packsOf(t, r)
	pruneBesideRefused(t, r, old, "partial clone")
	if left := packsOf(t, r); !slices.Equal(left, packs) {
		t.Errorf("packs %q, before %q", left, packs)
	}
	for i := range packsMost {
		prunePacked(t, r, fmt.Sprintf("promised, %d\n", i))
	}
	packs = packsOf(t, r)
	joined, res := r.Join(context.Background(), time.Minute, &sync.Mutex{})
	if left := packsOf(t, r); r.TimeToJoin() || res.Code == 0 || !strings.Contains(res.Stderr, "partial clone") || len(joined.Old) != 0 || !slices.Equal(left, packs) {
		t.Errorf("time to join %v; the join %+v, to drop %q; packs %q, before %q", r.TimeToJoin(), res, joined.Old, left, packs)
	}
}

// A blob of the old pack added again once the prune's last reading is done:
// git writes no copy and touches the pack, which stays for it.
func TestAPruneKeepsAnOldPackTouchedAfterItsLastReading(t *testing.T) {
	r, old, text, _ := pruneBesideRepo(t)
	blob := filepath.Join(t.TempDir(), "blob")
	if err := os.WriteFile(blob, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	pruneAfterLastRepack(t, `git -C "`+r.Dir+`" hash-object -w "`+blob+`" >/dev/null`)
	pruneBesideRefused(t, r, old, "came or changed meanwhile")
}

// Where git wrote no pack, nothing says what stands for a pack that isn't
// kept by hand: it stays, and the prune says so.
func TestAPruneThatWroteNoPackRemovesNone(t *testing.T) {
	r := pruneRepo(t)
	must(t, r, Call{}, "repack", "-q")
	must(t, r, Call{}, "prune-packed")
	if err := os.WriteFile(strings.TrimSuffix(packsOf(t, r)[0], ".pack")+".keep", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	blob := prunePacked(t, r, "old packed\n")
	pruneAgeAll(t, r)
	packs := packsOf(t, r)
	_, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now())
	if res.Code == 0 || !strings.Contains(res.Stderr, "wrote no pack") || !pruneHas(r, blob) || !slices.Equal(packsOf(t, r), packs) {
		t.Errorf("prune %+v; the blob there: %v, packs %q of %q", res, pruneHas(r, blob), packsOf(t, r), packs)
	}
}

// A pack kept as the first repack reads, not as the packs are listed, kept
// again as the last reading begins and gone before the removal: the last
// reading goes by the list, not by a .keep git finds by itself, so it reads
// the pack, and what no new pack holds shows.
func TestAPruneReadsByItsListNotByALaterKeep(t *testing.T) {
	r, old, _, _ := pruneBesideRepo(t)
	keep := strings.TrimSuffix(old, ".pack") + ".keep"
	if err := os.WriteFile(keep, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ran := filepath.Join(t.TempDir(), "ran")
	wrapped, _ := pruneWrapped(t, r, `case "$*" in *--cruft*) ;; pack-objects*--keep-pack=*) : > "`+keep+`"; : > "`+ran+`" ;; esac`)
	joinAgainAfter(t, "repack", `rm "`+keep+`"`)
	_, res := wrapped.PruneUnreachable(context.Background(), time.Minute, time.Now())
	if _, err := os.Lstat(ran); err != nil {
		t.Errorf("no .keep was made again, the test shows nothing (%v)", err)
	}
	if res.Code == 0 || !slices.Contains(packsOf(t, r), old) {
		t.Errorf("the pack kept meanwhile is gone; prune %+v", res)
	}
	besideGCWhole(t, r)
}

// A prune refused, no repack of its own failed, leaves the files another git
// is writing (a fetch has no gc.pid): without them that one fails. So too
// where a repack went through and only said something, and where one failed,
// those that were there before it, though written to since.
func TestAPruneRefusedLeavesAnotherGitsTemps(t *testing.T) {
	for name, c := range map[string]struct{ before, during, want string }{
		"an old pack touched": {"", "", "came or changed meanwhile"},
		"a repack that warns": {"", `[ "$1" = pack-objects ] && { : > "$p/tmp_pack_fetch"; echo warned >&2; }`, "warned"},
		"a repack that fails": {"tmp_pack_fetch", `[ "$1" = pack-objects ] && { echo more >> "$p/tmp_pack_fetch"; : > "$p/tmp_pack_own"; echo cut >&2; exit 1; }`, "cut"},
	} {
		t.Run(name, func(t *testing.T) {
			r, old, _, _ := pruneBesideRepo(t)
			pruned, writing := r, filepath.Join(r.packDir(), "tmp_pack_fetch")
			if c.before != "" {
				if err := os.WriteFile(filepath.Join(r.packDir(), c.before), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if c.during != "" {
				pruned, _ = pruneWrapped(t, r, c.during)
			} else {
				pruneAfterLastRepack(t, `: > "`+writing+`"; touch "`+old+`"`)
			}
			pruneBesideRefused(t, pruned, old, c.want)
			if names := pruneNames(r); !slices.Contains(names, "tmp_pack_fetch") || slices.Contains(names, "tmp_pack_own") {
				t.Errorf("want the other git's file there and the repack's own gone: %q", names)
			}
		})
	}
}

// A repack that failed beside a gc leaves the files being written: they may
// be the gc's.
func TestAPruneWhoseRepackFailedBesideAGCLeavesItsTemps(t *testing.T) {
	r, old, _, _ := pruneBesideRepo(t)
	wrapped, _ := pruneWrapped(t, r, `[ "$1" = pack-objects ] && { : > "$p/tmp_pack_gc"; echo "1 elsewhere" > "$p/../../gc.pid"; echo cut >&2; exit 1; }`)
	pruneBesideRefused(t, wrapped, old, "cut")
	if !slices.Contains(pruneNames(r), "tmp_pack_gc") {
		t.Errorf("the gc's file is gone; pack folder %v", pruneNames(r))
	}
}

// An incremental multi-pack-index names packs the prune removes: it goes with
// them, as by git's own repack, or git fsck calls the repository broken.
func TestAPruneTakesAnIncrementalMultiPackIndexAlong(t *testing.T) {
	r, old, _, _ := pruneBesideRepo(t)
	must(t, r, Call{}, "multi-pack-index", "write", "--incremental")
	if _, err := os.Lstat(filepath.Join(r.packDir(), "multi-pack-index.d", "multi-pack-index-chain")); err != nil {
		t.Fatal(err)
	}
	if _, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now()); res.Code != 0 || slices.Contains(packsOf(t, r), old) {
		t.Errorf("prune %+v, packs %q", res, packsOf(t, r))
	}
	must(t, r, Call{}, "fsck", "--full")
}

// git prune takes the loose copies of packed objects along, so the start's
// prune looks for another git's unfinished pack once more before it: one that
// came since the repack leaves every loose object there.
func TestAPruneBesideAnotherGitsPackLeavesTheLooseObjects(t *testing.T) {
	r := pruneRepo(t)
	pruneLoose(t, r, "old loose\n")
	pruneAgeAll(t, r)
	before := pruneLooseFiles(r)
	unnamed := filepath.Join(r.packDir(), ".tmp-9-pack-0.idx")
	pruneAfterLastRepack(t, `: > "`+unnamed+`"`)
	_, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now())
	if res.Code == 0 || !strings.Contains(res.Stderr, unnamed) {
		t.Errorf("prune %+v, want one refused over %s", res, unnamed)
	}
	if after := pruneLooseFiles(r); after != before {
		t.Errorf("%d loose objects, before %d", after, before)
	}
}
