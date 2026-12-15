package content

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
	"zonewiki/internal/tasksyntax"
)

// A tag's or a list's rename gives the task files' view back before its
// commit, with every file of the rename written: a reader of tasks while
// the rename's landing is stopped at its commit step (Store.Steps, under
// the commit lock) doesn't wait for git, and sees the new name on every
// task, in the list's file and in alice's own.
func TestATaskReadDuringARenamesCommitSeesItWhole(t *testing.T) {
	if store.OpenerInUse() != nil {
		t.Skip("the accepted pending-registry window (A list's registry lands with the write that changes it, docs/spec/tasks.md; accepted 2026-12-13): on SQLite the landing's commit step falls inside it, so a reader there sees the new list's name before the rename's task files land")
	}
	t.Parallel()
	alice := access.AsUser("alice")
	for _, c := range []struct {
		name    string
		rename  func(ph shared.PagesHeld, cn *Content, ref string) error
		renamed func(task *access.Task, ref string) bool
	}{
		{"tag", func(ph shared.PagesHeld, cn *Content, _ string) error {
			_, err := cn.RenameTagOp(ph, alice, "foo", "zebra", false, "")
			return err
		}, func(task *access.Task, _ string) bool {
			return slices.Equal(task.Tags, []string{"zebra"})
		}},
		{"list", func(ph shared.PagesHeld, cn *Content, ref string) error {
			_, err := cn.RenameListOp(ph, alice, ref, "flowers", "")
			return err
		}, func(task *access.Task, ref string) bool {
			return task.List == "" || task.List != ref && strings.Contains(task.List, "flowers")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			cn := moveGitOpsContent(t)
			ph := sharedtest.HoldPages(t, cn)
			ref, err := cn.CreateListOp(ph, alice, "beds", false, false, "garden", "")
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
				if _, err := cn.CreateTask(alice, data, "Create task"); err != nil {
					t.Fatal(err)
				}
			}
			reached, goOn := make(chan bool, 1), make(chan bool)
			var once sync.Once
			cn.Store.Steps = func(step store.Step, l store.Landing) error {
				if step == store.StepCommit && viewBackOfTasks(l) {
					once.Do(func() {
						reached <- true
						<-goOn
					})
				}
				return nil
			}
			goOnce := sync.OnceFunc(func() { close(goOn) })
			defer goOnce()
			renamed := make(chan error, 1)
			go func() { renamed <- c.rename(ph, cn, ref) }()
			viewBackWait(t, reached, "the rename's commit")
			read := make(chan []*access.Task, 1)
			go func() { read <- cn.TaskFiles.All(alice) }()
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
				go func() { lists <- cn.TaskLists(alice) }()
				named := false
				for r, l := range viewBackWait(t, lists, "the lists read during the rename's commit") {
					named = named || r != ref && strings.Contains(r+" "+l.Name, "flowers")
				}
				if !named {
					t.Error("the lists read during the commit don't name the renamed list")
				}
			}
			goOnce()
			if err := viewBackWait(t, renamed, "the rename"); err != nil {
				t.Fatal(err)
			}
			for _, task := range cn.TaskFiles.All(alice) {
				if !c.renamed(task, ref) {
					t.Errorf("%s after the rename: tags %v, list %q", task.Title, task.Tags, task.List)
				}
			}
		})
	}
}

// viewBackOfTasks: l lands a task file (written, or committed as it is).
func viewBackOfTasks(l store.Landing) bool {
	rels := slices.Concat(l.Paths, l.Also)
	for _, w := range l.Writes {
		rels = append(rels, w.Rel)
	}
	return slices.ContainsFunc(rels, tasksyntax.IsTaskFile)
}
