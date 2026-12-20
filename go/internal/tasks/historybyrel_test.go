package tasks

import (
	"context"
	"os/exec"
	"slices"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// On two roots (Data/main, Data/dev under place.SpaceStores, each its
// own repository) a task file at head is read from its own store's
// newest version; one in no store is new since, never "can't say"; a
// commit's task files are read in the store that has the commit.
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
	text := "\n" // no task: what the version holds is read, not parsed
	landed, err := tk.LandWrites(context.Background(), store.Landing{User: "alice", Message: "Add u",
		Writes: []storage.Write{{Rel: "dev/u.md", Text: &text}}})
	if err != nil {
		t.Fatal(err)
	}
	u := []history.FileChange{{Kind: 'A', Path: "dev/u.md"}}
	if _, err := tk.TasksOfCommit(storage.VersionAt{Store: "dev", ID: landed.Version}, u); err != nil {
		t.Errorf("TasksOfCommit of dev's version: %v; want its texts read from dev", err)
	}
	for _, key := range []storage.StoreKey{"main", "ops", ""} { // another store, one not the wiki's, the whole wiki's
		if _, err := tk.TasksOfCommit(storage.VersionAt{Store: key, ID: landed.Version}, u); err == nil {
			t.Errorf("TasksOfCommit of dev's version in %q: no refusal; want it refused, never read as no tasks", key)
		}
	}
}
