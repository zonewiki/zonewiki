package gitrepo

import (
	"context"
	"sync"
	"testing"
	"time"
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
	r.Drop(old)
	if res := r.Run(context.Background(), Call{Timeout: time.Minute}, "fsck", "--full"); res.Code != 0 {
		t.Errorf("fsck: %s%s", res.Stderr, res.Stdout)
	}
}
