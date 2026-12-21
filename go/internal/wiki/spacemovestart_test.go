package wiki_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki/wikitest"
)

// Make private of dev stopped as its store's folder is renamed: the
// next start (MakeReady) finishes the move before any user's landing,
// dev's page then in alice's private space and the intent gone.
func TestSpaceMoveStartFinishesAStoppedMove(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	if store.OpenerInUse() != nil {
		t.Skip("the move renames a store's folder with its .git")
	}
	pw := people.HashPassword("pw")
	wk, _ := wikitest.ConfigWikiSpaces(t, "[user alice]\npassword = "+pw+"\nrole = editor\n",
		map[string]string{"dev": "title = Dev\nmembers = alice:owns\n"})
	wk.Store.Cfg.Caps.History = true
	if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, store.FormatFileName), []byte("4\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := wk.Store.TakeFolder(wk.Store.Cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.Store.StartStores(wk.Store.Settings()); err != nil {
		t.Fatal(err)
	}
	wk.Access.PageStore()
	text := "# Plan\n"
	if _, err := wk.Store.Land(store.Landing{User: "alice", Message: "Write plan", Writes: []storage.Write{{Rel: "dev/plan.md", Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	stop := errors.New("stopped by the test")
	wk.Store.Steps = func(step store.Step, _ store.Landing) error {
		if step == "space-folder" {
			return stop
		}
		return nil
	}
	alice := access.AsUser("alice")
	alice.Under = wk.Store.LatestSettings()
	var err error
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		err = wk.Spaces.MakePrivateOp(ph, alice, "dev", wk.Spaces.MakePrivateYes(alice, "dev"))
	})
	if !errors.Is(err, stop) && (err == nil || !strings.Contains(err.Error(), stop.Error())) {
		t.Fatalf("Make private: %v, want the stop", err)
	}
	wk.Store.Steps = nil
	if open, err := wk.Store.OpenSpaceIntents(); err != nil || len(open) != 1 {
		t.Fatalf("after the stop: %+v, %v", open, err)
	}
	format, err := wk.Store.CheckWikiFormat()
	if err != nil {
		t.Fatal(err)
	}
	wk.MakeReady(format, store.Named)
	if open, err := wk.Store.OpenSpaceIntents(); err != nil || len(open) != 0 {
		t.Errorf("the start left the move open: %+v, %v", open, err)
	}
	if _, err := os.Stat(filepath.Join(wk.Store.Cfg.Data, "~", "alice", "dev", "plan.md")); err != nil {
		t.Errorf("dev's page in alice's private space: %v", err)
	}
}
