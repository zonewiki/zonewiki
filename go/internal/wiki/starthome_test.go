package wiki

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
)

// startHomeMade: whether the start's ensureHomePage makes the wiki's home
// in wk, from which it was taken away first.
func startHomeMade(t *testing.T, wk *Wiki) bool {
	t.Helper()
	if err := wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(wk.Store.Layout().Home(place.Everyone()))+".md")
	if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { wk.ensureHomePage(ph) })
	_, err := os.Stat(file)
	return err == nil
}

// The start makes the wiki's home as Zonewiki itself, whoever main's list
// holds: with main's list naming one member and not everyone, and with no
// main space file at all (a wiki not named yet). MakeHomeOp asks no gate;
// its callers do (design 6e-probe, review R1).
func TestTheStartMakesTheHomeWhateverMainsList(t *testing.T) {
	wk := spacesWiki(t)
	writeSpace(t, wk, place.MainSpaceFile, "members = dana:owns\n")
	if !startHomeMade(t, wk) {
		t.Error("main = dana only: the start made no home")
	}
	wk, err := NewWikiIn(t.TempDir(), nil, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(wk.Settle)
	if err := wk.Store.StartFolder(wk.Store.Settings()); err != nil {
		t.Fatal(err)
	}
	if !startHomeMade(t, wk) {
		t.Error("no main space file: the start made no home")
	}
}
