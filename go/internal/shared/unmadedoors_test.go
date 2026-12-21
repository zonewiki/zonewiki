package shared

// Watching a place whose store isn't made yet (design 6e-unmade, part 2,
// check F2), on the probe's places read from the wiki's folders.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/probetest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// unmadeDoorsShared: watchProbeShared's wiki in format 4, its stores
// read from its folders as a start reads them (TakeFolder, StartStores)
// and made by their first write (the probe's Page in each of its
// Stores), so its listed places are stores a first write makes.
func unmadeDoorsShared(t *testing.T) (*Shared, *probetest.Probe) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	if store.OpenerInUse() != nil {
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
		writeSpace(t, sh, name, text)
	}
	sh.Cfg.Caps.History = true
	if err := os.WriteFile(filepath.Join(sh.Cfg.Data, store.FormatFileName), []byte("4\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := sh.TakeFolder(sh.Cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := sh.StartStores(sh.Settings()); err != nil {
		t.Fatal(err)
	}
	sh.PageStore() // opened, as the server's first request opens it
	for _, k := range probetest.Stores() {
		rel, text := k+"/"+probetest.Page+".md", "# P\n"
		if _, err := sh.LandWrites(context.Background(), store.Landing{User: "alice", Message: "Write " + rel, AsksNoRoom: true,
			Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
			t.Fatalf("the first write of %s: %v", rel, err)
		}
	}
	pr := probetest.New(t)
	sh.Routed = pr.Routed
	return sh, pr
}

// Before the first write of a listed place, its members may watch it as
// a made one (alice her listed space and private space, carol her home);
// bob, in none of the probe's places, and alice's connection given main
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
		if !sh.WatchesFolder(c.who, c.folder) {
			t.Errorf("WatchesFolder(%v, %q) before its first write: want it named", c.who, c.folder)
		}
	}
	if sh.WatchesFolder(probetest.Alice, probetest.Homes.Unmade) {
		t.Error("alice names carol's home")
	}
}
