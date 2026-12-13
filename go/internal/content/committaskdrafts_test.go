package content

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// taskDraftCreate: user's task of title made, the task and its write's error.
func taskDraftCreate(cn *Content, user, title string) (*access.Task, error) {
	data := jsonobj.Obj{}
	data.Set("title", title)
	return cn.CreateTask(access.AsUser(user), data, "Create task")
}

// taskDraftID: the id of the task of title in the task file at path.
func taskDraftID(t *testing.T, path, title string) string {
	t.Helper()
	list, _ := taskmodel.Parse(must(os.ReadFile(path)))
	for _, task := range list {
		if task.Title == title {
			return task.ID
		}
	}
	t.Fatalf("no task %q in %s", title, path)
	return ""
}

// A task write placed and not committed is committed by the exit's
// CommitDrafts as a task write's catch-up commits it: in its writer's
// name, the tasks it changed named in Task: trailers, not as a page's
// draft (CommitMessage); the next writer's commit carries only their own task.
func TestCommitDraftsCommitsAFailedTaskLandingInItsWritersName(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	fail := true
	cn.Steps = func(step store.Step, l store.Landing) error {
		if fail && step == store.StepCommit && len(l.Writes) > 0 {
			return errors.New("git commit failed")
		}
		return nil
	}
	if _, err := taskDraftCreate(cn, "alice", "Sow the beans"); err == nil {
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
	beans := taskDraftID(t, path, "Sow the beans")
	fail = false
	cn.CommitDrafts()
	if must(cn.IsUncommitted(path)) || cn.DraftAuthor(path) != "" {
		t.Fatalf("CommitDrafts left %s uncommitted, or still notes it", rel)
	}
	got := cn.RunGit("log", "-1", "--format=%an%n%B", "--", rel).Stdout
	if !strings.HasPrefix(got, "alice\n") || !strings.Contains(got, "Task: "+beans) || strings.Contains(got, history.CommitMessage(rel)) {
		t.Errorf("committed otherwise than as alice's task write naming %s:\n%s", beans, got)
	}
	peas, err := taskDraftCreate(cn, "bob", "Plant the peas")
	if err != nil {
		t.Fatal(err)
	}
	last := cn.RunGit("log", "-1", "--format=%an%n%B").Stdout
	if !strings.HasPrefix(last, "bob\n") || !strings.Contains(last, "Task: "+peas.ID) || strings.Contains(last, beans) {
		t.Errorf("bob's write carries more than bob's task %s:\n%s", peas.ID, last)
	}
}
