package tasks

import (
	"testing"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// A start takes nothing over: a page's list= and pin= of before lists
// were places, its view=focus and a registry's version stay as written,
// and no commit is made, however often it starts.
func TestAStartTakesNoTasksOver(t *testing.T) {
	storetest.OnDiskOnly(t, "the wiki's files committed by git commands, git's log and git's status")
	t.Parallel()
	page := "# Shop\n\n[[tasks: list=shop view=focus pin=1]]\n"
	cn := testTasks(t, map[string]string{"main/shop": page})
	storetest.GitOn(t, cn.Store)
	reg := `{"version": 1, "lists": [{"name": "work", "view": "plan"}]}`
	writeRegistry(t, cn, taskmodel.SharedOwner(), reg)
	git := func(args ...string) string { return storetest.GitIn(t, cn.Store, "main", args...).Stdout }
	git("add", "-A")
	git("commit", "-q", "-m", "A wiki")
	head := git("rev-parse", "HEAD")
	for range 2 {
		cn.FileEndedMonths()
		if plaintest.FileText(t, cn.SafePath("main/shop")) != page || plaintest.FileText(t, cn.TaskFiles.ListsPath(taskmodel.SharedOwner())) != reg {
			t.Errorf("taken over: page %q, registry %q", plaintest.FileText(t, cn.SafePath("main/shop")), plaintest.FileText(t, cn.TaskFiles.ListsPath(taskmodel.SharedOwner())))
		}
		if head == "" || git("rev-parse", "HEAD") != head || git("status", "--porcelain", "--untracked-files=all") != "" {
			t.Errorf("a start committed, or left something: %s %s", git("log", "--format=%s", "-3"), git("status", "--porcelain"))
		}
	}
}
