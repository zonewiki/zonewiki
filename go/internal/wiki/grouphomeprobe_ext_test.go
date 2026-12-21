package wiki_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/probetest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// A group's home made at a visit (MakeGroupHomeOp, the door that gates
// before EnsureHomeOp) by bob, in none of the probe's spaces, or alice's
// connection given main alone, is refused in one kind and one text
// whether the space is made, listed or absent, the store not asked of
// any, and no home appears.
func TestAGroupHomeOfAnUnseenSpaceIsRefusedAlike(t *testing.T) {
	wk, pr := wikitest.ProbeWiki(t)
	for _, who := range []access.Asker{probetest.Bob, probetest.Narrowed} {
		var said [3]string
		pr.Unseen(func() {
			for i, f := range probetest.Spaces.States() {
				var err error
				wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { err = wk.Spaces.MakeGroupHomeOp(ph, who, f) })
				r, ok := refusal.RefusalOf(err)
				if !ok {
					t.Errorf("%v, %s: %v, not a refusal", who, f, err)
					continue
				}
				said[i] = fmt.Sprintf("%v %s", r.Kind, probetest.Swap(err.Error()))
			}
		})
		if said[0] != said[1] || said[0] != said[2] {
			t.Errorf("%v: told apart:\n%q", who, said)
		}
	}
	for _, f := range []string{probetest.Spaces.Unmade, probetest.Spaces.Absent} {
		if _, err := os.Lstat(filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(f))); err == nil {
			t.Errorf("%s appeared", f)
		}
	}
}
