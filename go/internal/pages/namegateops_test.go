package pages

// The operations that judge a name but write no target there through
// the name gate (design 6e-probe, check F3): a relink's missing page and
// a page field's name, on the probe's places (probetest): one who doesn't
// see a place gets one answer whether it is made, listed or absent, and
// the store isn't asked of it.

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/probetest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
)

// TestARelinkToAnUnseenPlaceIsRefusedAlike: bob, and alice's connection
// given the main space alone, relinking a link of main/sub/p from a
// missing page in a place of a triple are refused in one kind and one
// text at the three states once the place's name is swapped, the store
// not asked of any, main/sub/p unchanged and nothing appearing at the
// listed or absent places.
func TestARelinkToAnUnseenPlaceIsRefusedAlike(t *testing.T) {
	pg, pr := nameRefusalPages(t)
	ph := sharedtest.HoldPages(t, pg)
	on := filepath.Join(pg.Cfg.Data, "main", "sub", "p.md")
	was, err := os.ReadFile(on)
	if err != nil {
		t.Fatal(err)
	}
	for _, who := range []access.Asker{probetest.Bob, probetest.Narrowed} {
		for _, tr := range probetest.Triples {
			var said [3]string
			pr.Unseen(func() {
				for i, f := range tr.States() {
					err := pg.RelinkOp(ph, &shared.Req{User: who}, "main/sub/p", f+"/"+probetest.Page, "main/"+probetest.Page)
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
	}
	if now, err := os.ReadFile(on); err != nil || string(now) != string(was) {
		t.Errorf("main/sub/p is now %q (%v)", now, err)
	}
	for _, f := range []string{probetest.Spaces.Unmade, probetest.Spaces.Absent, probetest.Private.Unmade, probetest.Private.Absent, probetest.Homes.Unmade, probetest.Homes.Absent} {
		if _, err := os.Lstat(filepath.Join(pg.Cfg.Data, filepath.FromSlash(f))); err == nil {
			t.Errorf("%s appeared", f)
		}
	}
}

// TestAPageFieldOfAnUnseenPlaceIsTheNameAlone: a page field (Append to
// page, Move to wiki's link-from) naming a page in a place of a triple
// gives bob, and alice's connection given the main space alone, the name
// as the layout spells it at the three states, the store not asked of
// any; alice, who sees zqmade, gets its page as typed.
func TestAPageFieldOfAnUnseenPlaceIsTheNameAlone(t *testing.T) {
	pg, pr := nameRefusalPages(t)
	for _, who := range []access.Asker{probetest.Bob, probetest.Narrowed} {
		pr.Unseen(func() {
			for _, f := range probetest.Places() {
				raw := "/page/" + f + "/" + probetest.Page + "#top"
				if got, want := pg.PageFromInput(who, raw), place.Slug(f+"/"+probetest.Page); got != want {
					t.Errorf("%v, %s: %q, want %q", who, raw, got, want)
				}
			}
		})
	}
	if got := pg.PageFromInput(probetest.Alice, probetest.Spaces.Made+"/"+probetest.Page); got != probetest.Spaces.Made+"/"+probetest.Page {
		t.Errorf("alice's field of %s's page: %q", probetest.Spaces.Made, got)
	}
}
