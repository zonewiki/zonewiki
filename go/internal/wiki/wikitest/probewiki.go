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
	"zonewiki/internal/wiki"
)

// ProbeWiki: a wiki on the stores of probetest.Stores (OnSpaceStores)
// with git, its users probetest.Users, each an editor, its spaces' files
// probetest.SpaceFiles taken up as a start takes them up, and each
// store's probetest.Page committed; the probe's look set as its store's
// (store.Store.Routed), so a door asked inside the probe's Unseen fails
// the test on any rel of the nine places told the store. Skipped without
// git, or where the wiki is kept in another store.
func ProbeWiki(t *testing.T) (*wiki.Wiki, *probetest.Probe) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := New(t, nil)
	s := wk.Store.Settings()
	s.Users = map[string]*wiki.User{}
	for _, name := range probetest.Users() {
		s.Users[name] = &wiki.User{Name: name, Role: people.RoleEditor}
	}
	s.JoinGroups()
	for name, text := range probetest.SpaceFiles() {
		doorsPut(t, filepath.Join(filepath.Dir(wk.Store.ConfigPath()), people.SpaceFilesDir, filepath.FromSlash(name)), text)
	}
	wk.Store.StartSettings(s)
	OnSpaceStores(t, wk, probetest.Stores()...)
	for _, k := range probetest.Stores() {
		doorsPut(t, filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(k), probetest.Page+".md"), "# Quillon\n")
	}
	wk.Store.Cfg.Caps.History = true
	if err := wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	pr := probetest.New(t)
	wk.Store.Routed = pr.Routed
	return wk, pr
}
