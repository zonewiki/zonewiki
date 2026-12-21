package access

import (
	"reflect"
	"testing"
	"zonewiki/internal/probetest"
	"zonewiki/internal/storage"
)

// TestACloneOfAnUnseenPlaceIsNotThere: bob, in none of the probe's
// places, and alice's connection given the main space alone, asking to
// clone the store of any place of a triple are told it isn't there,
// made, listed or absent alike (design 6e-probe, check F3); alice clones
// her made space and is told zqlist, which no store keeps, isn't there.
func TestACloneOfAnUnseenPlaceIsNotThere(t *testing.T) {
	ac, pr := nameForProbe(t)
	ac.Settings().Clone = true
	for _, who := range []Asker{probetest.Bob, probetest.Narrowed} {
		pr.Unseen(func() {
			for _, f := range probetest.Places() {
				if got := ac.clonesStore(who, storage.StoreKey(f)); !reflect.DeepEqual(got, CloneAnswer{}) {
					t.Errorf("%v cloning %s: %+v", who, f, got)
				}
			}
		})
	}
	if got := ac.clonesStore(probetest.Alice, storage.StoreKey(probetest.Spaces.Made)); got.Verdict != Clones {
		t.Errorf("alice cloning %s: %+v", probetest.Spaces.Made, got)
	}
	if got := ac.clonesStore(probetest.Alice, storage.StoreKey(probetest.Spaces.Unmade)); !reflect.DeepEqual(got, CloneAnswer{}) {
		t.Errorf("alice cloning %s: %+v", probetest.Spaces.Unmade, got)
	}
}
