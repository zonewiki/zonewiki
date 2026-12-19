package tasks

import (
	"os/exec"
	"slices"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// On two roots (Data/main, Data/dev under place.SpaceStores, each its
// own repository) a task file at head is read from its own store's
// newest version; one in no store is new since, never "can't say".
func TestHistoryByRelReadsATaskFileAtItsStoresHead(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil || store.OpenerInUse() != nil {
		t.Skip("no git, or the wiki kept in another store")
	}
	tk := testTasks(t, map[string]string{"main/a": "# A\n", "dev/t": "first\n"})
	tk.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev"})
	tk.Cfg.Caps.History = true
	if err := tk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	if keys := tk.HistoryKeys(); !slices.Equal(keys, []storage.StoreKey{"main", "dev"}) {
		t.Fatalf("HistoryKeys: %q", keys)
	}
	if text, ok := tk.taskFileAtHead("dev/t.md"); !ok || text != "first\n" {
		t.Errorf("dev/t.md at head: %q, %v", text, ok)
	}
	if text, ok := tk.taskFileAtHead("main/t.md"); !ok || text != "" {
		t.Errorf("main/t.md at head: %q, %v; want none there", text, ok)
	}
	if text, ok := tk.taskFileAtHead("t.md"); !ok || text != "" {
		t.Errorf("t.md, in no store, at head: %q, %v; want new since", text, ok)
	}
}
