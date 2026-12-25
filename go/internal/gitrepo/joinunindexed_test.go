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
)

// A pack whose index another git has yet to put beside it (the pack gets its
// name first) isn't read by the join's git, so it isn't among those to drop:
// its objects are in no other place.
func TestAPackWithoutItsIndexIsNotDropped(t *testing.T) {
	r := joinAgainRepo(t)
	ctx := context.Background()
	other := repo(t)
	blob := must(t, other, Call{Input: "another git's, landing\n"}, "hash-object", "-w", "--stdin")
	id := must(t, other, Call{Input: blob}, "pack-objects", "-q", filepath.Join(r.packDir(), "pack"))
	stem := filepath.Join(r.packDir(), "pack-"+strings.TrimSpace(id))
	away := filepath.Join(t.TempDir(), "idx")
	if err := os.Rename(stem+".idx", away); err != nil {
		t.Fatal(err)
	}
	old, res := r.Join(ctx, time.Minute, &sync.Mutex{})
	if res.Code != 0 || len(old.Old) != 2 || slices.Contains(old.Old, stem+".pack") {
		t.Errorf("the join: %+v, to drop %v; want the two packs with an index", res, old)
	}
	if err := os.Rename(away, stem+".idx"); err != nil {
		t.Fatal(err)
	}
	r.Drop(old)
	if res := r.Run(ctx, Call{Timeout: time.Minute}, "cat-file", "-p", strings.TrimSpace(blob)); res.Code != 0 {
		t.Errorf("the other git's blob is gone: %+v", res)
	}
}
