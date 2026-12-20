package tasks

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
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

// r5MarkSplit: test tasks on two roots (Data/main, Data/dev under
// place.SpaceStores), each store holding its first commit. Skipped
// without git, or where the wiki is kept in another store.
func r5MarkSplit(t *testing.T) *Tasks {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || store.OpenerInUse() != nil {
		t.Skip("no git, or the wiki kept in another store")
	}
	tk := testTasks(t, map[string]string{"main/a": "# A\n", "dev/b": "# B\n"})
	tk.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev"})
	tk.Cfg.Caps.History = true
	if err := tk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	if keys := tk.HistoryKeys(); len(keys) != 2 {
		t.Fatalf("HistoryKeys: %q", keys)
	}
	return tk
}

// r5MarkHead: the newest version of the store key.
func r5MarkHead(t *testing.T, tk *Tasks, key storage.StoreKey) storage.Version {
	t.Helper()
	h, err := tk.HistoryIn(key)
	if err != nil {
		t.Fatal(err)
	}
	v, err := h.Head(context.Background())
	if err != nil || v == "" {
		t.Fatalf("the head of %q: %q, %v", key, v, err)
	}
	return v
}

// The tasks' checked mark with one store is today's file, one line with
// the bare commit id; NoteTaskCommit moves it to Zonewiki's commit in the
// same form.
func TestR5MarkOfOneStoreIsTodaysFile(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil || store.OpenerInUse() != nil {
		t.Skip("no git, or the wiki kept in another store")
	}
	tk := testTasks(t, map[string]string{"a": "# A\n"})
	tk.Cfg.Caps.History = true
	if err := tk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	tk.markTasksChecked(true)
	head := r5MarkHead(t, tk, "")
	if got, err := os.ReadFile(tk.TasksCheckedPath()); err != nil || string(got) != "2 users=true head="+string(head)+"\n" {
		t.Errorf("the mark: %q, %v", got, err)
	}
	if !tk.TasksChecked() {
		t.Error("the mark just written isn't taken")
	}
	if got := tk.tasksCheckedMark(map[storage.StoreKey]storage.Version{"": ""}); got != "2 users=true head=\n" {
		t.Errorf("the mark of no commit: %q", got)
	}
}

// On two roots the mark has a line for each store, sorted by key, each
// naming its store's commit with the store; a mark missing one store's
// line, or naming it in another store, isn't taken; a commit by hand in
// one store's task files is seen against that store's line.
func TestR5MarkHasALinePerStore(t *testing.T) {
	tk := r5MarkSplit(t)
	// hasHistory still asks for Data/.git, one root's (R6's "a live repo
	// exists"): an empty folder stands in for it, no repository.
	if err := os.Mkdir(filepath.Join(tk.Cfg.Data, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	tk.markTasksChecked(true)
	dev, main := r5MarkHead(t, tk, "dev"), r5MarkHead(t, tk, "main")
	want := "2 users=true head=" + string(dev) + "@dev\n2 users=true head=" + string(main) + "@main\n"
	got, err := os.ReadFile(tk.TasksCheckedPath())
	if err != nil || string(got) != want {
		t.Fatalf("the mark: %q, %v; want %q", got, err, want)
	}
	if !tk.TasksChecked() {
		t.Error("the mark just written isn't taken")
	}
	for name, mark := range map[string]string{
		"no line of dev's": "2 users=true head=" + string(main) + "@main\n",
		"dev's in main":    "2 users=true head=" + string(dev) + "@main\n",
		"bare ids":         "2 users=true head=" + string(dev) + "\n2 users=true head=" + string(main) + "\n",
	} {
		if err := os.WriteFile(tk.TasksCheckedPath(), []byte(mark), 0o666); err != nil {
			t.Fatal(err)
		}
		if tk.TasksChecked() {
			t.Errorf("a mark with %s is taken", name)
		}
	}
}
