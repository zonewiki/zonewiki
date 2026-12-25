package gitrepo

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// pruneBesideRepo: a repository whose one pack, all of it older than
// PruneAfter, holds beside the history a blob and a commit that nothing
// reaches, as a Join leaves them: larger than the pack a prune makes of the
// rest, so a gc that keeps the largest pack keeps this one. Two commits are
// loose. It returns the pack, the blob's text and the commit's id.
func pruneBesideRepo(t *testing.T) (r Repo, old, text, commit string) {
	t.Helper()
	r = pruneRepo(t)
	for i := range 300 { // hardly compressed, so this pack is the largest
		text += fmt.Sprintf("%x\n", sha256.Sum256([]byte{byte(i), byte(i >> 8)}))
	}
	blob := pruneLoose(t, r, text)
	commit = strings.TrimSpace(must(t, r, Call{}, "-c", "user.name=a", "-c", "user.email=a@example.org", "commit-tree", "-m", "nothing reaches this", "HEAD^{tree}"))
	ids := must(t, r, Call{}, "rev-list", "--objects", "--all", "--no-object-names") + blob + "\n" + commit + "\n"
	must(t, r, Call{Input: ids}, "pack-objects", "-q", filepath.Join(r.packDir(), "pack"))
	must(t, r, Call{}, "prune-packed")
	commitFiles(t, r, Call{}, 100, 2)
	pruneAgeAll(t, r) // after git add, which touches a pack that has its blob
	packs := packsOf(t, r)
	if len(packs) != 1 {
		t.Fatalf("packs %q, want one", packs)
	}
	return r, packs[0], text, commit
}

// pruneBesideRefused: a prune of r is refused with an error that says want,
// the old pack is still there and the history whole.
func pruneBesideRefused(t *testing.T, r Repo, old, want string) {
	t.Helper()
	_, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now())
	if res.Code == 0 || !strings.Contains(res.Stderr, want) || !slices.Contains(packsOf(t, r), old) {
		t.Errorf("prune %+v, want one refused over %q; packs %q, before %q", res, want, packsOf(t, r), old)
	}
	besideGCWhole(t, r)
}

// A gc that keeps the largest old pack, begun while the prune still reads
// with its new packs in place, takes those new ones: the prune looks for a
// gc after its last reading, or the old pack goes as well and with it the
// history. The gc runs whole here after each such reading.
func TestAPruneKeepsTheHistoryBesideAGCBegunWhileItReads(t *testing.T) {
	for _, sync := range []bool{false, true} {
		r, _, _, _ := pruneBesideRepo(t)
		r.Sync = sync
		pruneSyncSeen(t, r, func() error { return nil })
		ran := filepath.Join(t.TempDir(), "ran")
		wrapped, _ := pruneWrapped(t, r, `last=no
case "$*" in pack-objects*--cruft*) last=yes ;; *.tmp-*) ;; pack-objects*) last=yes ;; esac # a repack's last reading, or one by itself
if [ $last = yes ] && [ "$(ls "$p"/pack-*.pack | wc -l)" -gt 1 ]; then
	real=$(sed -n 's/^GIT_EXEC_PATH=.* exec "\([^"]*\)".*/\1/p' "$0")
	unset GIT_EXEC_PATH
	"$real" "$@"; code=$?
	"$real" gc -q --keep-largest-pack >&2 && : > "`+ran+`"
	exit $code
fi`)
		_, res := wrapped.PruneUnreachable(context.Background(), time.Minute, time.Now())
		if _, err := os.Stat(ran); err != nil {
			t.Errorf("sync %v: no gc ran, the test shows nothing (%v); prune %+v", sync, err, res)
		}
		besideGCWhole(t, r)
	}
}

// A gc that came while the first repack read is seen before anything is
// removed, where nothing is synced too.
func TestAPruneSeesAGCBegunDuringItsRepack(t *testing.T) {
	for _, sync := range []bool{false, true} {
		r, old, _, _ := pruneBesideRepo(t)
		r.Sync = sync
		pruneSyncSeen(t, r, func() error { return nil })
		wrapped, _ := pruneWrapped(t, r, `[ "$1" = pack-objects ] && echo "1 elsewhere" > "$p/../../gc.pid"`)
		pruneBesideRefused(t, wrapped, old, "gc.pid")
	}
}

// What another git does while the new packs are synced, and is through
// before the prune looks: a gc that kept the old pack and took the new one;
// a blob or a commit out of the old pack that is wanted again, which the new
// packs left out as too old. The old pack stays each time.
func TestAPruneKeepsAnOldPackThatIsNeededAgain(t *testing.T) {
	for _, c := range []struct {
		name, want string
		do         func(t *testing.T, r Repo, text, commit string)
	}{
		{"a gc took the new pack", "pack", func(t *testing.T, r Repo, _, _ string) {
			must(t, r, Call{}, "gc", "-q", "--keep-largest-pack")
		}},
		{"a blob written again", "came or changed meanwhile", func(t *testing.T, r Repo, text, _ string) {
			must(t, r, Call{Input: text}, "hash-object", "-w", "--stdin")
		}},
		{"a branch at the old commit", "came or changed meanwhile", func(t *testing.T, r Repo, _, commit string) {
			must(t, r, Call{}, "branch", "again", commit)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, old, text, commit := pruneBesideRepo(t)
			r.Sync = true
			done := false
			pruneSyncSeen(t, r, func() error {
				if !done {
					done = true
					c.do(t, r, text, commit)
				}
				return nil
			})
			pruneBesideRefused(t, r, old, c.want)
		})
	}
}

// Where .git is a file git removes the old packs itself: what is too old goes
// there as well, and the history stays.
func TestAPruneWhereGitIsAFile(t *testing.T) {
	for _, sync := range []bool{false, true} {
		r, old, _, commit := pruneBesideRepo(t)
		elsewhere := Repo{Dir: t.TempDir(), Env: r.Env, Sync: sync}
		if err := os.WriteFile(filepath.Join(elsewhere.Dir, ".git"), []byte("gitdir: "+filepath.Join(r.Dir, ".git")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, res := elsewhere.PruneUnreachable(context.Background(), time.Minute, time.Now())
		if res.Code != 0 || slices.Contains(packsOf(t, r), old) || pruneHas(r, commit) {
			t.Errorf("sync %v: prune %+v, packs %q, the old commit there: %v", sync, res, packsOf(t, r), pruneHas(r, commit))
		}
		besideGCWhole(t, r)
	}
}
