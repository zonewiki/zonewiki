package store

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/storage"
)

// The git store's Upkeep is the start's git work: AtStart sets
// up the repository of main/, and makes none at the wiki's top; Soon
// starts the start's pack in the background, which Busy says runs until
// it ends.
func TestTheGitStoresUpkeepIsTheStartsGitWork(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := mainByHand(t)
	oneWayRepos(t, gitStoreMain(st))
	up, ok := storage.UpkeepOf(st.Side())
	if !ok {
		t.Fatal("the git store has no Upkeep")
	}
	ctx := context.Background()
	if err := up.Check(ctx); err != nil {
		t.Fatalf("the folder refused: %v", err)
	}
	if warnings, err := up.AtStart(ctx); err != nil || len(warnings) > 0 {
		t.Fatalf("AtStart: %v, %v", warnings, err)
	}
	if main := gitStoreMain(st); !main.isSetUp(main.dir()) {
		t.Error("main's repository isn't set up")
	}
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, ".git")); err == nil {
		t.Error("a repository was made at the wiki's top, over .zone/")
	}
	if up.Busy() {
		t.Error("busy before any pack")
	}
	st.Packing.Lock()
	st.Packing.Running = true // as a pack holds it: Busy says so
	st.Packing.Unlock()
	if !up.Busy() {
		t.Error("not busy while a pack runs")
	}
	st.Packing.Lock()
	st.Packing.Running = false
	st.Packing.Unlock()
	up.Soon()
	if !packed(st, 30*time.Second) || up.Busy() {
		t.Error("the start's pack didn't end, or Busy still says it runs")
	}
}
