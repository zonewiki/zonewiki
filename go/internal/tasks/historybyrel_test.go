package tasks

import (
	"context"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// On two roots (Data/main, Data/dev in a store per space, each its
// own repository) a task file at head is read from its own store's
// newest version; one in no store is new since, never "can't say"; a
// commit's task files are read in the store that has the commit.
func TestHistoryByRelReadsATaskFileAtItsStoresHead(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil || storetest.KeptWhole() {
		t.Skip("no git, or the wiki kept in another store")
	}
	tk := testTasks(t, map[string]string{"main/a": "# A\n", "dev/t": "first\n"})
	accesstest.WriteSpace(t, tk.Access, "dev", "members = @dev:writes\n")
	storetest.GitOn(t, tk.Store)
	if keys := tk.HistoryKeys(); !slices.Equal(keys, []storage.StoreKey{"dev", "main"}) {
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

// r5MarkSplit: test tasks on two roots (Data/main, Data/dev
// where each space is a store), each store holding its first commit. Skipped
// without git, or where the wiki is kept in another store.
func r5MarkSplit(t *testing.T) *Tasks {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || storetest.KeptWhole() {
		t.Skip("no git, or the wiki kept in another store")
	}
	tk := testTasks(t, map[string]string{"main/a": "# A\n", "dev/b": "# B\n"})
	accesstest.WriteSpace(t, tk.Access, "dev", "members = @dev:writes\n")
	storetest.GitOn(t, tk.Store)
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

// The tasks' checked mark of a wiki kept in one store (SQLite's) is one
// line with the bare version id. A start takes it, so it reads no task
// files again, until a task file changes past Zonewiki.
func TestOnSQLiteTheMarkOfOneStoreIsOneLine(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestR5MarkHasALinePerStore")
	tk := testTasks(t, map[string]string{"main/a": "# A\n"})
	tk.Cfg.Caps.History = true
	accesstest.ByHand(t, tk.Access, "main/b.md", plaintest.TextPtr("# B\n")) // a version, for the head
	tk.markTasksChecked(true, tk.filedOwners())
	head := r5MarkHead(t, tk, "")
	if got, err := os.ReadFile(tk.TasksCheckedPath()); err != nil || string(got) != "2 users=true head="+string(head)+"\n" {
		t.Errorf("the mark: %q, %v", got, err)
	}
	if got := TasksCheckedMark(map[storage.StoreKey]storage.Version{"": ""}); got != "2 users=true head=\n" {
		t.Errorf("the mark of no commit: %q", got)
	}
	if !tasksAllChecked(tk) {
		t.Error("the mark just written isn't taken")
	}
	accesstest.ByHand(t, tk.Access, "main/c.md", plaintest.TextPtr("# C\n"))
	if !tasksAllChecked(tk) {
		t.Error("a page written since: the mark isn't taken")
	}
	accesstest.ByHand(t, tk.Access, "main/_tasks/tasks.json", plaintest.TextPtr("[]\n"))
	if tasksAllChecked(tk) {
		t.Error("a task file changed since: the mark is taken")
	}
}

// On SQLite CommitLeftTaskFiles gives a task file left without a version
// one, in Zonewiki's name with its writer beside it, as on git
// (TestAStartCommitsATaskFileLeftUncommitted): it alone, a page's draft
// staying its writer's.
func TestOnSQLiteATaskFileLeftWithoutAVersionGetsOne(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAStartCommitsATaskFileLeftUncommitted")
	tk := testTasks(t, map[string]string{"main/a": "# A\n"})
	tk.Cfg.Caps.History = true
	accesstest.Users(t, tk.Access, "alice")
	accesstest.ByHand(t, tk.Access, "main/b.md", plaintest.TextPtr("# B\n")) // a version, for the head
	accesstest.LandDraft(t, tk.Access, "alice", "main/_tasks/tasks.json", `[{"id": "2026-12-22_aaaa", "title": "left"}]`+"\n")
	accesstest.LandDraft(t, tk.Access, "alice", "main/a.md", "# A draft\n")
	tk.CommitLeftTaskFiles()
	left, err := tk.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Whole()})
	if err != nil || len(left) != 1 || left[0].Rel != "main/a.md" || !slices.Equal(left[0].Writers, []string{"alice"}) {
		t.Errorf("without a version after it: %+v, %v; want alice's draft of main/a.md alone", left, err)
	}
	h, err := tk.HistoryIn("")
	if err != nil {
		t.Fatal(err)
	}
	var last storage.Change
	if err := h.Log(context.Background(), storage.LogAsk{In: storage.Whole(), Max: 1}, func(c storage.Change) bool { last = c; return false }); err != nil {
		t.Fatal(err)
	}
	if last.Author != "" || !strings.HasPrefix(last.Message, commitwords.TasksUncommittedSaved.Words()) ||
		!strings.Contains(last.Message, "Task: 2026-12-22_aaaa") || !strings.Contains(last.Message, "Co-authored-by: alice") {
		t.Errorf("the version: by %q, %q", last.Author, last.Message)
	}
}

// On two roots the mark has a line for each store, sorted by key, each
// naming its store's commit with the store; a mark missing one store's
// line, or naming it in another store, isn't taken; a commit by hand in
// one store's task files is seen against that store's line.
func TestR5MarkHasALinePerStore(t *testing.T) {
	tk := r5MarkSplit(t)
	tk.markTasksChecked(true, tk.filedOwners())
	dev, main := r5MarkHead(t, tk, "dev"), r5MarkHead(t, tk, "main")
	want := "2 users=true head=" + string(dev) + "@dev\n2 users=true head=" + string(main) + "@main\n"
	got, err := os.ReadFile(tk.TasksCheckedPath())
	if err != nil || string(got) != want {
		t.Fatalf("the mark: %q, %v; want %q", got, err, want)
	}
	if !tasksAllChecked(tk) {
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
		if tasksAllChecked(tk) {
			t.Errorf("a mark with %s is taken", name)
		}
	}
}
