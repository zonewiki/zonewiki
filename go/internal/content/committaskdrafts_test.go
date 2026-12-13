package content

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/store"
	"zonewiki/internal/tasksyntax"
)

// taskDraftCreate: alice's task of title made, its write's error.
func taskDraftCreate(cn *Content, title string) error {
	data := jsonobj.Obj{}
	data.Set("title", title)
	_, err := cn.CreateTask(access.AsUser("alice"), data, "Create task")
	return err
}

// A task write placed and not committed leaves its file to the next task
// write, which commits it with the tasks it changed: the exit's
// CommitDrafts commits no task file as a page's "Save …" in its writer's
// name (under no task files' lock, with no task named).
func TestCommitDraftsLeavesAFailedTaskLandingToTheNextTaskWrite(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	fail := true
	cn.Steps = func(step store.Step, l store.Landing) error {
		if fail && step == store.StepCommit && len(l.Writes) > 0 {
			return errors.New("git commit failed")
		}
		return nil
	}
	if err := taskDraftCreate(cn, "Sow the beans"); err == nil {
		t.Fatal("the task write's commit didn't fail")
	}
	var rel string
	for _, line := range strings.Split(cn.RunGit("status", "--porcelain", "-uall").Stdout, "\n") {
		if f := strings.TrimSpace(line); len(f) > 3 && tasksyntax.IsTaskFile(f[3:]) {
			rel = f[3:]
		}
	}
	path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if rel == "" || cn.DraftAuthor(path) != "alice" {
		t.Fatalf("no task file left uncommitted as alice's (%q)", rel)
	}
	fail = false
	cn.CommitDrafts()
	if !must(cn.IsUncommitted(path)) || cn.DraftAuthor(path) != "" {
		t.Errorf("CommitDrafts committed %s (%s), or still notes it", rel, cn.RunGit("log", "-1", "--format=%an: %s", "--", rel).Stdout)
	}
	if err := taskDraftCreate(cn, "Plant the peas"); err != nil {
		t.Fatal(err)
	}
	if must(cn.IsUncommitted(path)) {
		t.Errorf("the next task write left %s uncommitted", rel)
	}
	if got := cn.RunGit("log", "--format=%s", "--", rel).Stdout; strings.Contains(got, "Save") || strings.Contains(got, "Update") {
		t.Errorf("committed as a draft: %s", got)
	}
}
