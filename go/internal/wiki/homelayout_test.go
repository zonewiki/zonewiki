package wiki

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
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
