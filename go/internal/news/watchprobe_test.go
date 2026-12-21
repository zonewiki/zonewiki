package news

// WatchKey and UnwatchKey on the probe's places (design 6e-probe,
// probetest), and a watch kept from before taken away (check F2).

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/probetest"
	"zonewiki/internal/storage"
)

// watchKeyProbe: a test's news wiki holding the probe's places
// (probetest.Lay) on SpaceStores, the probe's look set as its store's.
func watchKeyProbe(t *testing.T) (*newsWiki, *probetest.Probe) {
	t.Helper()
	var keys []storage.StoreKey
	for _, k := range probetest.Stores() {
		keys = append(keys, storage.StoreKey(k))
	}
	wk := testNewsOn(t, nil, keys)
	s := wk.Settings()
	s.Users = map[string]*people.User{}
	for _, name := range probetest.Users() {
		s.Users[name] = &people.User{Name: name, Role: people.RoleEditor}
	}
	s.JoinGroups()
	probetest.Lay(t, wk.Cfg.Data, func(name, text string) { newsWriteSpace(t, wk, name, text) })
	pr := probetest.New(t)
	wk.Routed = pr.Routed
	return wk, pr
}

// TestWatchKeyOfAnUnseenPlaceIsNone: bob and alice's connection given the
// main space alone get no key for a page or folder of the nine places,
// made, listed or absent, to watch or to watch no longer, the store isn't
// asked of any, and their watch files stay empty; alice gets the page and
// the folder of her made space.
func TestWatchKeyOfAnUnseenPlaceIsNone(t *testing.T) {
	wk, pr := watchKeyProbe(t)
	for _, who := range []access.Asker{probetest.Bob, probetest.Narrowed} {
		pr.Unseen(func() {
			for _, f := range probetest.Places() {
				for _, keyOf := range []func(access.Asker, string, string) string{wk.WatchKey, wk.UnwatchKey} {
					if k := keyOf(who, f+"/"+probetest.Page, ""); k != "" {
						t.Errorf("%v: the page %s/%s is watched as %q", who, f, probetest.Page, k)
					}
					if k := keyOf(who, "", f); k != "" {
						t.Errorf("%v: the folder %s is watched as %q", who, f, k)
					}
				}
			}
		})
		if w := wk.WatchesOf(who.Name).Watch; len(w) != 0 {
			t.Errorf("%v's watches: %v", who, w)
		}
	}
	page := probetest.Spaces.Made + "/" + probetest.Page
	if k := wk.WatchKey(probetest.Alice, page, ""); k != page {
		t.Errorf("alice: her space's page is watched as %q", k)
	}
	if k := wk.WatchKey(probetest.Alice, "", probetest.Spaces.Made); k != probetest.Spaces.Made+"/" {
		t.Errorf("alice: her space's folder is watched as %q", k)
	}
}

// TestAKeptWatchOfAFolderNoOnesIsTakenAway: under OneStore alice's watch
// of spaces/, kept from before, is no folder she may name now, but she
// takes it away; her connection given the main space alone doesn't, nor
// does she one of spaces/~ that isn't in her watch file.
func TestAKeptWatchOfAFolderNoOnesIsTakenAway(t *testing.T) {
	wk := testNews(t, nil)
	newsWithGroups(t, wk, nil, "alice")
	alice := access.AsUser("alice")
	wk.SetWatch(alice, "spaces/", true)
	if k := wk.WatchKey(alice, "", "spaces"); k != "" {
		t.Errorf("WatchKey(alice, spaces) = %q, want none", k)
	}
	if k := wk.UnwatchKey(probetest.Narrowed, "", "spaces/"); k != "" {
		t.Errorf("UnwatchKey(narrowed alice, spaces/) = %q, want none", k)
	}
	if k := wk.UnwatchKey(alice, "", "spaces/~"); k != "" {
		t.Errorf("UnwatchKey(alice, spaces/~) = %q, want none", k)
	}
	k := wk.UnwatchKey(alice, "", " spaces/ ")
	if k != "spaces/" {
		t.Fatalf("UnwatchKey(alice, spaces/) = %q, want spaces/", k)
	}
	wk.SetWatch(alice, k, false)
	if w := wk.WatchesOf("alice").Watch; len(w) != 0 {
		t.Errorf("alice still watches %v", w)
	}
}
