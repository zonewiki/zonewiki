package shared

// Watching a place whose store isn't made yet (design 6e-unmade, part 2,
// check F2), on the probe's places read from the wiki's folders.

import (
	"context"
	"os/exec"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/people"
	"zonewiki/internal/probetest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// unmadeDoorsShared: watchProbeShared's wiki with a history, its stores
// read as a start reads them (StartUnmade), main's and the probe's Stores
// made (MadeAlone) with its Page in each of them; its other listed places
// are stores not made yet.
func unmadeDoorsShared(t *testing.T) (*Shared, *probetest.Probe) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	if storetest.KeptWhole() {
		t.Skip("the stores of format 4 are folders on disk")
	}
	sh := testShared(t, nil)
	s := sh.Settings()
	s.Users = map[string]*people.User{}
	for _, name := range probetest.Users() {
		s.Users[name] = &people.User{Name: name, Role: people.RoleEditor}
	}
	s.JoinGroups()
	for name, text := range probetest.SpaceFiles() {
		accesstest.WriteSpace(t, sh.Access, name, text)
	}
	storetest.StartUnmade(t, sh.Store, sh.Settings())
	storetest.MadeAlone(t, sh.Store, probetest.Stores()...)
	sh.PageStore() // opened, as the server's first request opens it
	for _, k := range probetest.Stores() {
		rel, text := k+"/"+probetest.Page+".md", "# P\n"
		if _, err := sh.LandWrites(context.Background(), store.Landing{User: "alice", Message: commitwords.Subject("Write " + rel), AsksNoRoom: true,
			Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
			t.Fatalf("the write of %s: %v", rel, err)
		}
	}
	pr := probetest.New(t)
	sh.Routed = pr.Routed
	return sh, pr
}

// A listed place whose store isn't made yet can't be watched by its members
// either (alice her listed space and private space, carol her home), as its
// name can't be judged; bob, in none of the probe's places, and alice's connection given main
// alone name none of the nine, made, listed or absent, the store not
// asked of any: the listed place tells nothing a made or an absent one
// doesn't (check F1, F2).
func TestUnmadeDoorsWatch(t *testing.T) {
	sh, pr := unmadeDoorsShared(t)
	for _, who := range []access.Asker{probetest.Bob, probetest.Narrowed} {
		pr.Unseen(func() {
			for _, f := range probetest.Places() {
				if sh.WatchesFolder(who, f) {
					t.Errorf("WatchesFolder(%v, %q): want none", who, f)
				}
			}
		})
	}
	for _, c := range []struct {
		who    access.Asker
		folder string
	}{{probetest.Alice, probetest.Spaces.Unmade}, {probetest.Alice, probetest.Private.Unmade}, {access.AsUser("carol"), probetest.Homes.Unmade}} {
		if sh.WatchesFolder(c.who, c.folder) {
			t.Errorf("WatchesFolder(%v, %q), its store not made: want none", c.who, c.folder)
		}
	}
	if sh.WatchesFolder(probetest.Alice, probetest.Homes.Unmade) {
		t.Error("alice names carol's home")
	}
}
