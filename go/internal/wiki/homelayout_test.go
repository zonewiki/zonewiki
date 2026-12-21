package wiki

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// A new wiki's start makes its home where the layout keeps it: index.md
// in one repository, main/index.md with a repository per space (format
// 4), never a bare index.md there, which is in no space.
func TestHomeLayoutStartMakesTheMainHome(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for _, c := range []struct {
		home   string
		spaced bool
	}{{"index.md", false}, {"main/index.md", true}} {
		wk := testWiki(t, nil)
		if c.spaced {
			if err := os.MkdirAll(filepath.Join(wk.Store.Cfg.Data, "main"), 0o777); err != nil {
				t.Fatal(err)
			}
			wk.Store.SplitStores(place.SpaceStores, []storage.StoreKey{"main"})
		}
		if err := wk.Store.GitSetup(); err != nil {
			t.Fatal(err)
		}
		wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { wk.ensureHomePage(ph) })
		if _, err := os.Stat(filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(c.home))); err != nil {
			t.Errorf("the start's home %s: %v", c.home, err)
		}
	}
}

// The example pages go beside the wiki's home, as the layout keeps it:
// tour/ and its line on index in one repository, main/tour/ and the line
// on main/index with a repository per space (format 4).
func TestHomeLayoutExamplesBesideTheMainHome(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for _, c := range []struct {
		home, tour string
		spaced     bool
	}{{"index", "tour/index", false}, {"main/index", "main/tour/index", true}} {
		wk := testWiki(t, nil)
		if c.spaced {
			if err := os.MkdirAll(filepath.Join(wk.Store.Cfg.Data, "main"), 0o777); err != nil {
				t.Fatal(err)
			}
			wk.Store.SplitStores(place.SpaceStores, []storage.StoreKey{"main"})
		}
		if err := wk.Store.GitSetup(); err != nil {
			t.Fatal(err)
		}
		wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { wk.ensureHomePage(ph) })
		var err error
		wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { err = wk.ExamplePagesOp(ph, access.AsUser("alice")) })
		home, _ := os.ReadFile(filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(c.home+".md")))
		if _, serr := os.Stat(filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(c.tour+".md"))); err != nil || serr != nil ||
			wk.ExamplesIndex() != c.tour || !strings.Contains(string(home), examplesLine) {
			t.Errorf("%s: examples %v, %s %v, ExamplesIndex %q, home %q", c.home, err, c.tour, serr, wk.ExamplesIndex(), home)
		}
	}
}
