package content

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/tasksyntax"
)

// A tag's or a list's rename gives the task files' view back before its
// commit, with every file of the rename in that store written: a reader
// of tasks while the rename's landing is stopped at its commit step
// (Store.Steps, under the commit lock) doesn't wait for git, and sees the
// new name on every task of a store written, the old one on every task of
// a store whose part comes later (a tag's rename over the garden's and
// alice's own is a commit in each: docs/spec/tasks.md, Renaming a tag),
// never some of one store's.
func TestATaskReadDuringARenamesCommitSeesItWhole(t *testing.T) {
	if storetest.KeptWhole() {
		t.Skip("the accepted pending-registry window (A list's registry lands with the write that changes it, docs/spec/tasks.md; accepted 2026-12-13): on SQLite the landing's commit step falls inside it, so a reader there sees the new list's name before the rename's task files land")
	}
	t.Parallel()
	alice := access.AsUser("alice")
	for _, c := range []struct {
		name    string
		parts   int // the stores its task files lie in: a commit each
		rename  func(ph shared.PagesHeld, cn *Content, ref string) error
		renamed func(task *access.Task, ref string) bool
	}{
		{"tag", 2, func(ph shared.PagesHeld, cn *Content, _ string) error {
			_, err := cn.RenameTagOp(ph, alice, "foo", "zebra", false, "")
			return err
		}, func(task *access.Task, _ string) bool {
			return slices.Equal(task.Tags, []string{"zebra"})
		}},
		{"list", 1, func(ph shared.PagesHeld, cn *Content, ref string) error {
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
			listed, more, own := jsonobj.Obj{}, jsonobj.Obj{}, jsonobj.Obj{}
			listed.Set("title", "Water")
			listed.Set("tags", []string{"foo"})
			listed.Set("list", ref)
			more.Set("title", "Weed")
			more.Set("tags", []string{"foo"})
			more.Set("list", ref)
			own.Set("title", "Sow")
			own.Set("tags", []string{"foo"})
			for _, data := range []jsonobj.Obj{listed, more, own} {
				if _, err := cn.CreateTask(alice, data, "Create task"); err != nil {
					t.Fatal(err)
				}
			}
			// Each part of the rename (one per store its files lie in) stops at
			// its commit until goOn.
			reached, goOn, over := make(chan store.Landing), make(chan bool), make(chan bool)
			cn.Store.Steps = func(step store.Step, l store.Landing) error {
				if step == store.StepCommit && viewBackOfTasks(l) {
					select {
					case reached <- l:
						<-goOn
					case <-over:
					}
				}
				return nil
			}
			endOnce := sync.OnceFunc(func() { close(over); close(goOn) })
			defer endOnce()
			renamed := make(chan error, 1)
			go func() { renamed <- c.rename(ph, cn, ref) }()
			placed := map[bool]bool{} // garden's store, alice's: its part's files are in place
			for part := 1; part <= c.parts; part++ {
				if part > 1 {
					goOn <- true
				}
				l := plaintest.WaitFor(t, reached, "the rename's commit")
				for _, w := range l.Writes {
					placed[strings.HasPrefix(w.Rel, "garden/")] = true
				}
				read := make(chan []*access.Task, 1)
				go func() {
					all, _ := cn.TaskFiles.All(alice)
					read <- all
				}()
				tasks := plaintest.WaitFor(t, read, "a task read during the rename's commit")
				if len(tasks) != 3 {
					t.Errorf("read %d tasks, want 3", len(tasks))
				}
				for _, task := range tasks {
					if want := c.parts == 1 || placed[task.List != ""]; c.renamed(task, ref) != want {
						t.Errorf("%s during the commit of part %d: tags %v, list %q; want renamed %v", task.Title, part, task.Tags, task.List, want)
					}
				}
			}
			if c.parts > 1 && len(placed) != 2 {
				t.Errorf("the parts wrote the stores %v, want garden's and alice's", placed)
			}
			if c.name == "list" { // the list's registry is written before the view goes back too
				lists := make(chan map[string]tasksyntax.ListInfo, 1)
				go func() { lists <- cn.TaskLists(alice) }()
				named := false
				for r, l := range plaintest.WaitFor(t, lists, "the lists read during the rename's commit") {
					named = named || r != ref && strings.Contains(r+" "+l.Name, "flowers")
				}
				if !named {
					t.Error("the lists read during the commit don't name the renamed list")
				}
			}
			endOnce()
			if err := plaintest.WaitFor(t, renamed, "the rename"); err != nil {
				t.Fatal(err)
			}
			all, _ := cn.TaskFiles.All(alice)
			for _, task := range all {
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
