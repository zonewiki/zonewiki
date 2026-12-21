// The probe of a place its asker can't see (ProbeWiki), for the doors'
// tests: a wiki holding probetest's places, which fails its test on any
// store asked of one of them while an asker who sees none asks.

package wikitest

import (
	"os/exec"
	"path/filepath"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/probetest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
)

// ProbeWiki: a wiki in format 4 with git, its users probetest.Users,
// each an editor, its spaces' files probetest.SpaceFiles taken up as a
// start takes them up, its stores read from its folders as a start reads
// them (TakeFolder, StartStores) and made by their first write, each of
// probetest.Stores holding probetest.Page: the listed places are stores
// a first write makes, as on a server (design 6e-unmade). The probe's
// look set as its store's (store.Store.Routed), so a door asked inside
// the probe's Unseen fails the test on any rel of the nine places told
// the store. Skipped without git, or where the wiki is kept in another
// store.
func ProbeWiki(t *testing.T) (*wiki.Wiki, *probetest.Probe) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	if store.OpenerInUse() != nil {
		t.Skip("the stores of format 4 are folders on disk")
	}
	wk := New(t, nil)
	storetest.GitOn(t, wk.Store) // main's repository, before the places are listed
	s := wk.Store.Settings()
	s.Users = map[string]*wiki.User{}
	for _, name := range probetest.Users() {
		s.Users[name] = &wiki.User{Name: name, Role: people.RoleEditor}
	}
	s.JoinGroups()
	cfgDir := filepath.Dir(wk.Store.ConfigPath())
	for name, text := range probetest.SpaceFiles() {
		doorsPut(t, filepath.Join(cfgDir, people.SpaceFilesDir, filepath.FromSlash(name)), text)
	}
	wk.Store.StartSettings(s)
	if err := wk.Store.TakeFolder(wk.Store.Cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.Store.StartStores(wk.Store.Settings()); err != nil {
		t.Fatal(err)
	}
	wk.Access.PageStore() // opened, as the server's first request opens it
	for _, k := range probetest.Stores() {
		rel, text := k+"/"+probetest.Page+".md", "# Quillon\n"
		if _, err := wk.Store.Land(store.Landing{User: "alice", Message: "Write " + rel,
			AsksNoRoom: true, Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
			t.Fatalf("the first write of %s: %v", rel, err)
		}
	}
	pr := probetest.New(t)
	wk.Store.Routed = pr.Routed
	return wk, pr
}
