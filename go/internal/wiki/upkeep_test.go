package wiki

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// The start asks the store's Upkeep where its Caps say it has one: the git
// store's is found; a store that says it has upkeep and has none stops the
// start rather than passing over its checks; one that says none is asked
// nothing.
func TestTheStartFindsTheStoresUpkeepOrStops(t *testing.T) {
	wk := testWiki(t, nil)
	if !wk.Store.Cfg.Caps.Upkeep {
		t.Fatal("the git store's Caps say it has no upkeep")
	}
	if up, err := wk.upkeep(); err != nil || up == nil {
		t.Fatalf("the git store's upkeep: %v, %v", up, err)
	}
	if up, err := upkeepOf(storage.Caps{Upkeep: true}, struct{}{}); err == nil || up != nil {
		t.Errorf("a store saying it has upkeep and having none: %v, %v", up, err)
	}
	if up, err := upkeepOf(storage.Caps{}, wk.Store.Side()); err != nil || up != nil {
		t.Errorf("a store saying it has no upkeep was asked: %v, %v", up, err)
	}
}

// Zonewiki's start, as main makes it, refuses a space's .git that git
// takes for no repository (an empty one: an unmounted mount point): the
// first git call asked of it (the pack's mend, the store's Check) stops
// the start before GitSetup writes anything there.
func TestAStartRunsTheGitStoresCheck(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := testWiki(t, nil)
	git := filepath.Join(wk.Store.Cfg.Data, "main", ".git")
	if err := os.Mkdir(git, 0o777); err != nil {
		t.Fatal(err)
	}
	wk.Settle()
	out, err := startKindChildRun(wk.Store.Cfg.Data)
	if err == nil || !strings.Contains(out, "not a git repository") {
		t.Fatalf("the start went on past a .git that is no repository (%v):\n%s", err, out)
	}
	if names, _ := os.ReadDir(git); len(names) > 0 {
		t.Errorf("the refused start wrote into .git: %v", names)
	}
}

// A store without upkeep (its Caps say none) gets none of the git store's
// start: no repository set up, and neither staged copies nor cut-off
// writes' temp files swept, which only the git store's landings leave.
func TestAStartWithoutUpkeepSweepsNothing(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := testWiki(t, map[string]string{"main/index": "# Home\n"})
	putFile(t, wk, "main/notes/.p.md.tmp-7", []byte("half"))
	old := processStart.Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(wk.Store.Cfg.Data, "main/notes/.p.md.tmp-7"), old, old); err != nil {
		t.Fatal(err)
	}
	wk.Store.Cfg.Caps.History, wk.Store.Cfg.Caps.Upkeep = true, false // git there: only Upkeep keeps the start from the git store's
	wk.MakeReady(store.NotNamed)
	if !pagefiles.Exists(filepath.Join(wk.Store.Cfg.Data, "main/notes/.p.md.tmp-7")) {
		t.Error("a start without upkeep swept a temp file")
	}
	if none, err := wk.Store.NoRepository("main"); err != nil || !none { // GitSetup marks main lost
		t.Errorf("a start without upkeep looked for main's repository: %v, %v", none, err)
	}
}

// The idle exit waits for the store's upkeep (StoreBusy): busy while the
// git store packs, idle when it doesn't.
func TestTheWikiIsBusyWhileItsStorePacks(t *testing.T) {
	wk := testWiki(t, nil)
	if wk.StoreBusy() {
		t.Error("busy before any pack")
	}
	wk.Store.Packing.Lock()
	wk.Store.Packing.Running = true
	wk.Store.Packing.Unlock()
	busy := wk.StoreBusy()
	wk.Store.Packing.Lock()
	wk.Store.Packing.Running = false
	wk.Store.Packing.Unlock()
	if !busy {
		t.Error("not busy while the store packs")
	}
}
