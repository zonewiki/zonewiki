package tasks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/taskmodel"
)

// tabStepTextPage: a page of tabStepTextWiki's, its embeds of before
// format 3.
const tabStepTextPage = "# Plans\n\n[[tasks: mine=1]]\n\n[[tasks: list=shop view=today labels=a,b]]\n\n[[tasks:]]\n\n`[[tasks: mine=1]]`\n"

// tabStepTextWiki: tabStepWiki's wiki with the page plans.md
// (tabStepTextPage), alice's private page with an embed of My tasks, and
// a task of #shop whose description shows #shop on Today, committed.
func tabStepTextWiki(t *testing.T) *Tasks {
	t.Helper()
	cn, _ := tabStepWiki(t)
	listsContentWriteWikiFiles(t, cn, "Pages", "plans.md", tabStepTextPage,
		"spaces/~/alice/mine.md", "[[tasks: mine=1 limit=2]]\n")
	path := cn.TaskFiles.PathIn(taskmodel.SharedOwner, "shop", "tasks.json")
	storeTasksByHand(t, cn, path, &access.Task{ID: "0a1b2c3d-0000-4000-8000-0000000000a1", Title: "Shop", List: "shop",
		Description: "See [[tasks: list=shop view=today]].", CreatedAt: "2026-01-01T10:00:00"})
	if err := storeCommit(t, cn, "", "By hand", path); err != nil {
		t.Fatal(err)
	}
	return cn
}

// tabStepTextOf: the text of the file at rel (in the wiki), as the store
// holds it.
func tabStepTextOf(t *testing.T, cn *Tasks, rel string) string {
	t.Helper()
	return storeFile(t, cn, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
}

// The step rewrites every page's and task's embeds as format 3 reads
// them, in its place's landing (the main space's with its registry,
// alice's with hers), code left alone; a second run writes nothing.
func TestTabStepRewritesPagesAndTasksOnce(t *testing.T) {
	t.Parallel()
	cn := tabStepTextWiki(t)
	if err := tabStepRun(t, cn); err != nil {
		t.Fatal(err)
	}
	want := "# Plans\n\n[[tasks: list=mine]]\n\n[[tasks: list=shop view=Now]]\n\n[[tasks: view=Today]]\n\n`[[tasks: mine=1]]`\n"
	if got := tabStepTextOf(t, cn, "plans.md"); got != want {
		t.Errorf("plans.md:\n%s\nwant\n%s", got, want)
	}
	if got := tabStepTextOf(t, cn, "spaces/~/alice/mine.md"); got != "[[tasks: list=mine]]\n" {
		t.Errorf("alice's page: %q", got)
	}
	tasks := storeFile(t, cn, cn.TaskFiles.PathIn(taskmodel.SharedOwner, "shop", "tasks.json"))
	if !strings.Contains(tasks, "See [[tasks: list=shop view=Now]].") {
		t.Errorf("the task file:\n%s", tasks)
	}
	subjects := x3Subjects(t, cn)
	if err := tabStepRun(t, cn); err != nil {
		t.Fatal(err)
	}
	if got := x3Subjects(t, cn); len(got) != len(subjects) {
		t.Errorf("a second run committed: %q", got[:len(got)-len(subjects)])
	}
}

// A step cut off before alice's place landed rewrites her page at the
// next run, and leaves the main space's, rewritten, as it is.
func TestTabStepTextCutOffDoesTheRest(t *testing.T) {
	t.Parallel()
	cn := tabStepTextWiki(t)
	oldReg := tabStepText(cn, taskmodel.UserOwner("alice"))
	if err := tabStepRun(t, cn); err != nil {
		t.Fatal(err)
	}
	plans := tabStepTextOf(t, cn, "plans.md")
	tabStepWrite(t, cn, taskmodel.UserOwner("alice"), oldReg) // her place's landing not made
	listsContentWriteWikiFiles(t, cn, "By hand", "spaces/~/alice/mine.md", "[[tasks: mine=1 limit=2]]\n")
	subjects := x3Subjects(t, cn)
	if err := tabStepRun(t, cn); err != nil {
		t.Fatal(err)
	}
	if got := tabStepTextOf(t, cn, "spaces/~/alice/mine.md"); got != "[[tasks: list=mine]]\n" {
		t.Errorf("alice's page after the rest: %q", got)
	}
	if got := tabStepTextOf(t, cn, "plans.md"); got != plans {
		t.Errorf("plans.md changed again:\n%s", got)
	}
	if got := x3Subjects(t, cn); len(got) != len(subjects)+1 {
		t.Errorf("the rest's commits: %q", got[:len(got)-len(subjects)])
	}
}

// A page that can't be read is left as it is and logged; the step does
// the rest and isn't stopped by it. Not parallel: it reads the log.
func TestTabStepSkipsAPageItCantRead(t *testing.T) {
	storeOnDiskOnly(t, "a page its mode makes unreadable")
	cn := tabStepTextWiki(t)
	path := filepath.Join(cn.Cfg.Data, "plans.md")
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o644) })
	if _, err := os.ReadFile(path); err == nil {
		t.Skip("the mode doesn't keep this user out")
	}
	var err error
	logged := stderrOf(t, func() { err = tabStepRun(t, cn) })
	if err != nil {
		t.Fatalf("the step stopped: %v", err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logged, "plans: can't be read") {
		t.Errorf("not logged: %q", logged)
	}
	if got := tabStepTextOf(t, cn, "plans.md"); got != tabStepTextPage {
		t.Errorf("plans.md changed:\n%s", got)
	}
	if got := tabStepTextOf(t, cn, "spaces/~/alice/mine.md"); got != "[[tasks: list=mine]]\n" {
		t.Errorf("alice's page: %q", got)
	}
}
