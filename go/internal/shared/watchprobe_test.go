package shared

// WatchesFolder on the probe's places (design 6e-probe, probetest): one
// rule, NameFor's, for every asker.

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/people"
	"zonewiki/internal/probetest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// watchProbeShared: a test's Shared holding the probe's places
// (probetest.Lay) in a store per space, the probe's look set as its store's.
func watchProbeShared(t *testing.T) (*Shared, *probetest.Probe) {
	t.Helper()
	if storetest.KeptWhole() {
		t.Skip("the wiki kept in another store is never split")
	}
	sh := testShared(t, nil)
	s := sh.Settings()
	s.Users = map[string]*people.User{}
	for _, name := range probetest.Users() {
		s.Users[name] = &people.User{Name: name, Role: people.RoleEditor}
	}
	s.JoinGroups()
	var keys []storage.StoreKey
	for _, k := range probetest.Lay(t, sh.Cfg.Data, func(name, text string) { accesstest.WriteSpace(t, sh.Access, name, text) }) {
		keys = append(keys, storage.StoreKey(k))
	}
	sh.SplitStores(keys)
	pr := probetest.New(t)
	sh.Routed = pr.Routed
	return sh, pr
}

// TestWatchesFolderOfAnUnseenPlaceIsNone: bob, in none of the probe's
// places, and alice's connection given the main space alone name no
// folder of the nine, made, listed or absent, and the store isn't asked
// of any; alice names the folders of her made places and main, not her
// listed space's (no store keeps it), nor carol's home.
func TestWatchesFolderOfAnUnseenPlaceIsNone(t *testing.T) {
	sh, pr := watchProbeShared(t)
	for _, who := range []access.Asker{probetest.Bob, probetest.Narrowed} {
		pr.Unseen(func() {
			for _, f := range probetest.Places() {
				if sh.WatchesFolder(who, f) {
					t.Errorf("WatchesFolder(%v, %q): want none", who, f)
				}
			}
		})
	}
	for folder, want := range map[string]bool{
		probetest.Spaces.Made: true, probetest.Private.Made: true, probetest.Homes.Made: true, "main": true,
		probetest.Spaces.Unmade: false, probetest.Private.Unmade: false, probetest.Spaces.Absent: false, probetest.Homes.Unmade: false,
	} {
		if got := sh.WatchesFolder(probetest.Alice, folder); got != want {
			t.Errorf("WatchesFolder(alice, %q) = %v, want %v", folder, got, want)
		}
	}
	if !sh.WatchesFolder(probetest.Narrowed, "main") {
		t.Error("alice's narrowed connection can't name main, which it was given")
	}
}
