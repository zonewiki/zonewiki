package spaces

// Spaces' operations through the name gate (design 6e-probe) on the
// probe's places (probetest): one who doesn't see a place is answered
// alike whether it is made, listed or absent, and the store isn't asked
// of it.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/probetest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// spacesNameGateWiki: test spaces holding the probe's places
// (probetest.Lay) on SpaceStores with git, and the probe's look set as
// their store's, as pages' nameRefusalPages.
func spacesNameGateWiki(t *testing.T) (*spacesTestWiki, *probetest.Probe) {
	t.Helper()
	if storetest.KeptWhole() {
		t.Skip("the wiki kept in another store is never split")
	}
	wk := testSpaces(t, nil)
	spacesWithUsers(t, wk, probetest.Users()...)
	wk.Store.Settings().JoinGroups()
	var keys []storage.StoreKey
	for _, k := range probetest.Lay(t, wk.Store.Cfg.Data, func(name, text string) {
		if name == probetest.Spaces.Unmade || name == "~alice/zplist" { // listed, never written to: no store of theirs is there
			spaceFileAlone(t, wk, name, text)
			return
		}
		spacesWriteSpace(t, wk, name, text)
	}) {
		keys = append(keys, storage.StoreKey(k))
	}
	wk.Content.SplitStores(place.SpaceStores, keys)
	wk.Store.Cfg.Caps.History = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	pr := probetest.New(t)
	wk.Store.Routed = pr.Routed
	return wk, pr
}

// TestAShareTargetOfAnUnseenPlaceIsNone: Move to space… offers bob, and
// alice's connection given the main space alone, no target in any place
// of a triple, the store not asked of any; alice is offered her made
// space zqmade, and not zqlist, which no store keeps.
func TestAShareTargetOfAnUnseenPlaceIsNone(t *testing.T) {
	wk, pr := spacesNameGateWiki(t)
	for _, who := range []access.Asker{probetest.Bob, probetest.Narrowed} {
		pr.Unseen(func() {
			for _, tg := range wk.Spaces.ShareTargets(who, "main/sub/p") {
				if probetest.Swap(tg.Slug) != tg.Slug {
					t.Errorf("%v is offered %s", who, tg.Slug)
				}
			}
		})
	}
	var got []string
	for _, tg := range wk.Spaces.ShareTargets(probetest.Alice, "main/sub/p") {
		got = append(got, tg.Slug)
	}
	if s := strings.Join(got, " "); !strings.Contains(s, probetest.Spaces.Made+"/sub/p") || strings.Contains(s, probetest.Spaces.Unmade) {
		t.Errorf("alice is offered %q", got)
	}
}

// TestAGroupHomeOfAnUnseenSpaceIsRefusedAlike: a group's home made at a
// visit (MakeGroupHomeOp, the door that gates before EnsureHomeOp) by
// bob, in none of the probe's spaces, or alice's connection given main
// alone, is refused in one kind and one text whether the space is made,
// listed or absent, the store not asked of any, and no home appears.
func TestAGroupHomeOfAnUnseenSpaceIsRefusedAlike(t *testing.T) {
	wk, pr := spacesNameGateWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	for _, who := range []access.Asker{probetest.Bob, probetest.Narrowed} {
		var said [3]string
		pr.Unseen(func() {
			for i, f := range probetest.Spaces.States() {
				err := wk.Spaces.MakeGroupHomeOp(ph, who, f)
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
