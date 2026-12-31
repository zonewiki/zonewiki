package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"zonewiki/internal/modetest"
)

// Another git's index over several packs (multi-pack-index: git's own
// maintenance writes one after a commit by hand) goes with the packs it
// names, as git's own repack does it: left there, git fsck failed over the
// packs that are gone, though nothing was lost.
func TestTheIndexOverThePacksGoesWithThem(t *testing.T) {
	r := joinAgainRepo(t)
	must(t, r, Call{}, "multi-pack-index", "write")
	old, res := r.Join(context.Background(), time.Minute, &sync.Mutex{})
	if res.Code != 0 || len(old.Old) != 2 {
		t.Fatalf("the join: %+v, to drop %v; want both packs", res, old)
	}
	if res := r.Drop(old); res.Code != 0 {
		t.Errorf("the drop: %+v", res)
	}
	if res := r.Run(context.Background(), Call{Timeout: time.Minute}, "fsck", "--full"); res.Code != 0 {
		t.Errorf("fsck: %s%s", res.Stderr, res.Stdout)
	}
}

// A file of an old pack that can't be removed (here a folder with something
// in it, which root can't remove either) is named in a failed Result, which
// was ignored, and the other old pack goes. A pack whose index stays, stays
// whole, for git still reads it.
func TestADropGoesOnPastAFileThatStays(t *testing.T) {
	for _, ext := range []string{".idx", ".bitmap"} {
		r := joinAgainRepo(t)
		old, res := r.Join(context.Background(), time.Minute, &sync.Mutex{})
		if res.Code != 0 || len(old.Old) != 2 {
			t.Fatalf("the join: %+v, to drop %v; want both packs", res, old)
		}
		stem := strings.TrimSuffix(old.Old[0], ".pack")
		_ = os.Remove(stem + ext)
		if err := os.MkdirAll(filepath.Join(stem+ext, "full"), 0o777); err != nil {
			t.Fatal(err)
		}
		want := old.Made
		if ext == ".idx" {
			want = append(slices.Clone(want), old.Old[0])
		}
		slices.Sort(want)
		if res := r.Drop(old); res.Code == 0 || !strings.Contains(res.Stderr, stem+ext) || !slices.Equal(packsOf(t, r), want) {
			t.Errorf("%s: the drop: %+v, want it failed over %s; packs %q, want %q", ext, res, stem+ext, packsOf(t, r), want)
		}
	}
}

// An index over several packs that can't be removed fails the drop with
// every pack still there: it would name packs that are gone.
func TestADropKeepsThePacksAnIndexNames(t *testing.T) {
	if !modetest.FolderModeHolds(t) {
		t.Skip("this process removes from a folder past its mode")
	}
	r := joinAgainRepo(t)
	must(t, r, Call{}, "multi-pack-index", "write", "--incremental")
	old, res := r.Join(context.Background(), time.Minute, &sync.Mutex{})
	if res.Code != 0 || len(old.Old) != 2 {
		t.Fatalf("the join: %+v, to drop %v; want both packs", res, old)
	}
	layers, before := filepath.Join(r.packDir(), "multi-pack-index.d"), packsOf(t, r)
	t.Cleanup(func() { _ = os.Chmod(layers, 0o755) })
	if err := os.Chmod(layers, 0o555); err != nil {
		t.Fatal(err)
	}
	if res := r.Drop(old); res.Code == 0 || !strings.Contains(res.Stderr, "multi-pack-index") || !slices.Equal(packsOf(t, r), before) {
		t.Errorf("the drop: %+v, packs %q, want it failed and %q", res, packsOf(t, r), before)
	}
}
