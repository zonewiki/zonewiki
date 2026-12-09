package wiki

import (
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/store"
	"zonewiki/internal/tasksyntax"
)

// viewBackWait: what ch gives within a while, or the test fails on what.
func viewBackWait[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(10 * time.Second):
		t.Fatalf("%s: still waiting after 10s", what)
		panic("unreached")
	}
}

// A commit's hook (Committed, under CommitMu) runs while a task write
// holds the task files' view, and doesn't wait for it: were it to read a
// task (a CanSee that reaches TaskFiles.Find), a write that commits with
// the view held would wait for itself. Every task write gives the view
// back before its commit, and this keeps the hook from needing that.
func TestACommitsHookDoesNotWaitForTheTaskView(t *testing.T) {
	t.Parallel()
	wk := gitOpsWiki(t)
	putTestFile(t, wk, "notes.md", "# Notes\n\n@bob, a look?\n")
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	wk.TaskFiles.Hold()
	done := make(chan error, 1)
	go func() {
		_, err := wk.Store.Land(store.Landing{User: "alice", Message: "Save", Paths: []string{filepath.Join(wk.Cfg.Data, "notes.md")}})
		done <- err
	}()
	if err := viewBackWait(t, done, "a page's commit while the view is held"); err != nil {
		t.Fatal(err)
	}
	if w := wk.WatchesOf("bob"); len(w.Mentions) != 1 {
		t.Errorf("bob wasn't told (the hook didn't reach CanSee): %+v", w.Mentions)
	}
}

// A tag's or a list's rename gives the task files' view back before its
// commit, with every file of the rename written: a reader of tasks during
// the commit (CommitMu held) doesn't wait for git, and sees the new name on
// every task, in the list's file and in alice's own.
func TestATaskReadDuringARenamesCommitSeesItWhole(t *testing.T) {
	t.Parallel()
	alice := access.AsUser("alice")
	for _, c := range []struct {
		name    string
		rename  func(wk *Wiki, ref string) error
		renamed func(task *access.Task, ref string) bool
	}{
		{"tag", func(wk *Wiki, _ string) error {
			_, err := wk.RenameTagOp(alice, "foo", "zebra", false, "")
			return err
		}, func(task *access.Task, _ string) bool {
			return slices.Equal(task.Tags, []string{"zebra"})
		}},
		{"list", func(wk *Wiki, ref string) error {
			_, err := wk.RenameListOp(alice, ref, "flowers", "")
			return err
		}, func(task *access.Task, ref string) bool {
			return task.List == "" || task.List != ref && strings.Contains(task.List, "flowers")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			wk := gitOpsWiki(t)
			ref, err := wk.CreateListOp(alice, "beds", false, false, "garden", "")
			if err != nil {
				t.Fatal(err)
			}
			listed, own := jsonobj.Obj{}, jsonobj.Obj{}
			listed.Set("title", "Water")
			listed.Set("tags", []string{"foo"})
			listed.Set("list", ref)
			own.Set("title", "Sow")
			own.Set("tags", []string{"foo"})
			for _, data := range []jsonobj.Obj{listed, own} {
				if _, err := wk.CreateTask(alice, data, "Create task"); err != nil {
					t.Fatal(err)
				}
			}
			reached := make(chan bool, 1)
			wk.Store.Steps = func(step store.Step, l store.Landing) error {
				if step == store.StepCommit && slices.ContainsFunc(l.Paths, func(p string) bool { return strings.Contains(p, "/_tasks/") }) {
					select {
					case reached <- true:
					default:
					}
				}
				return nil
			}
			wk.Store.CommitMu.Lock()
			unlock := sync.OnceFunc(wk.Store.CommitMu.Unlock)
			defer unlock()
			renamed := make(chan error, 1)
			go func() { renamed <- c.rename(wk, ref) }()
			viewBackWait(t, reached, "the rename's commit")
			read := make(chan []*access.Task, 1)
			go func() { read <- wk.TaskFiles.All(alice) }()
			tasks := viewBackWait(t, read, "a task read during the rename's commit")
			if len(tasks) != 2 {
				t.Errorf("read %d tasks, want 2", len(tasks))
			}
			for _, task := range tasks {
				if !c.renamed(task, ref) {
					t.Errorf("%s during the commit: tags %v, list %q", task.Title, task.Tags, task.List)
				}
			}
			if c.name == "list" { // the list's registry is written before the view goes back too
				lists := make(chan map[string]tasksyntax.ListInfo, 1)
				go func() { lists <- wk.TaskLists(alice) }()
				named := false
				for r, l := range viewBackWait(t, lists, "the lists read during the rename's commit") {
					named = named || r != ref && strings.Contains(r+" "+l.Name, "flowers")
				}
				if !named {
					t.Error("the lists read during the commit don't name the renamed list")
				}
			}
			unlock()
			if err := viewBackWait(t, renamed, "the rename"); err != nil {
				t.Fatal(err)
			}
		})
	}
}
