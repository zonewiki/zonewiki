package tasks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// The task files git ignores are named for the tasks, the list and all the
// places a user writes in; those of a space that hides none aren't. Where
// git fails each is an error, never "none".
func TestTheTaskFilesGitIgnoresAreNamed(t *testing.T) {
	storetest.OnDiskOnly(t, "files on disk that .gitignore hides, and git's status failing")
	cn := b3cTaskFilesWiki(t)
	alice := access.AsUser("alice")
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "dev", ".gitignore"), []byte("_tasks/\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.CreateListOp(sharedtest.HoldPages(t, cn.Shared), alice, "chores", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	hidden, err := cn.CreateTask(alice, jsonobj.Obj{"title": json.RawMessage(`"Sweep"`), "list": json.RawMessage(`"dev/chores"`)}, "Create")
	if err != nil {
		t.Fatal(err)
	}
	own, err := cn.CreateTask(alice, jsonobj.Obj{"title": json.RawMessage(`"Rest"`)}, "Create")
	if err != nil {
		t.Fatal(err)
	}
	lists, open := "dev/_tasks/lists.json", "dev/_tasks/lists/chores/tasks.json"
	asks := map[string]func() ([]string, error){
		"tasks":    func() ([]string, error) { return cn.GitIgnoredTasks(hidden, own, hidden) },
		"own task": func() ([]string, error) { return cn.GitIgnoredTasks(own) },
		"list":     func() ([]string, error) { return cn.GitIgnoredList(alice, "dev/chores") },
		"order":    func() ([]string, error) { return cn.GitIgnoredOrder(alice) },
		"writable": func() ([]string, error) { return cn.GitIgnoredWritable(alice) },
	}
	for name, want := range map[string][]string{"tasks": {open}, "own task": nil, "list": {lists, open}, "order": nil, "writable": {open}} {
		if got, err := asks[name](); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %q %v, want %q", name, got, err, want)
		}
	}
	if got, err := cn.GitIgnoredList(alice, "nosuch"); err != nil || got != nil {
		t.Errorf("no such list: %q %v", got, err)
	}
	plaintest.FailingGit(t, "status")
	for name, ask := range asks {
		if got, err := ask(); err == nil {
			t.Errorf("%s with git failing: %q, no error", name, got)
		}
	}
}
