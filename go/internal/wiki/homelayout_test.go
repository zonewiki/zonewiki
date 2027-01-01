package wiki

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
)

// homeLayoutWiki: a new wiki in git with its home made, as its start
// makes it.
func homeLayoutWiki(t *testing.T) *Wiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := testWiki(t, nil)
	storetest.GitOn(t, wk.Store)
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { wk.ensureHomePage(ph) })
	return wk
}

// A new wiki's start makes its home main/index.md, in the main space's
// repository, never a bare index.md, which is in no space.
func TestHomeLayoutStartMakesTheMainHome(t *testing.T) {
	wk := homeLayoutWiki(t)
	if _, err := os.Stat(filepath.Join(wk.Store.Cfg.Data, "main", "index.md")); err != nil {
		t.Errorf("the start's home: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wk.Store.Cfg.Data, "index.md")); !os.IsNotExist(err) {
		t.Errorf("a bare index.md: %v", err)
	}
}

// The example pages go beside the wiki's home: main/tour/ and the line on
// main/index.
func TestHomeLayoutExamplesBesideTheMainHome(t *testing.T) {
	wk := homeLayoutWiki(t)
	var err error
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { err = wk.ExamplePagesOp(ph, access.AsUser("alice"), "main/index") })
	home, _ := os.ReadFile(filepath.Join(wk.Store.Cfg.Data, "main", "index.md"))
	if _, serr := os.Stat(filepath.Join(wk.Store.Cfg.Data, "main", "tour", "index.md")); err != nil || serr != nil ||
		ExamplesIndex("main/index") != "main/tour/index" || !strings.Contains(string(home), examplesLine) {
		t.Errorf("examples %v, main/tour/index %v, ExamplesIndex %q, home %q", err, serr, ExamplesIndex("main/index"), home)
	}
}

// Whose home has Getting started, and who / leads to Spaces, by who is in
// the main space: an admin's private home and a viewer, only while its
// file says nobody is.
func TestHomeLayoutWhereAUserStarts(t *testing.T) {
	for _, c := range []struct {
		main   string
		nobody bool
	}{
		{"members =\n", true},
		{"members = everyone:writes, admins:owns\n", false},
		{"members = bob:owns\n", false},
		{"", false},
	} {
		wk := testWiki(t, nil)
		accesstest.Users(t, wk.Access, "alice", "bob", "vera")
		wk.Store.Settings().Users["alice"].Role = people.RoleAdmin
		wk.Store.Settings().Users["vera"].Role = people.RoleViewer
		accesstest.WriteSpace(t, wk.Access, place.MainSpaceFile, c.main)
		for _, user := range []string{"alice", "bob", "vera", ""} {
			home := "main/index"
			if c.nobody && user == "alice" {
				home = "~/alice/home/index"
			}
			if got := wk.StartHome(access.AsUser(user)); got != home {
				t.Errorf("%q: %q starts on %s, want %s", c.main, user, got, home)
			}
			if got, want := wk.LeadsToSpaces(access.AsUser(user)), c.nobody && user == "vera"; got != want {
				t.Errorf("%q: / leads %q to Spaces: %v, want %v", c.main, user, got, want)
			}
		}
	}
}
