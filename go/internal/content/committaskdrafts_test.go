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
	"zonewiki/internal/storage"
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
	storeOnDiskOnly(t, "a task landing whose commit failed leaves its file placed, uncommitted: SQLite's landing is all or nothing")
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
	if rel == "" || draftWriterOf(cn, path) != "alice" {
		t.Fatalf("no task file left uncommitted as alice's (%q)", rel)
	}
	beans := taskDraftID(t, path, "Sow the beans")
	fail = false
	cn.CommitDrafts()
	if must(cn.IsUncommitted(path)) || draftWriterOf(cn, path) != "" {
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

// taskDraftFailing: cn with every placing landing's commit failing while
// *fail holds.
func taskDraftFailing(cn *Content, fail *bool) {
	cn.Steps = func(step store.Step, l store.Landing) error {
		if *fail && step == store.StepCommit && len(l.Writes) > 0 {
			return errors.New("git commit failed")
		}
		return nil
	}
}

// taskDraftsLeft: the task files git has uncommitted, by DraftAuthor
// (the paths).
func taskDraftsLeft(cn *Content) map[string]string {
	left := map[string]string{}
	for _, line := range strings.Split(cn.RunGit("status", "--porcelain", "-uall").Stdout, "\n") {
		if f := strings.TrimSpace(line); len(f) > 3 && tasksyntax.IsTaskFile(f[3:]) {
			p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(f[3:]))
			left[draftWriterOf(cn, p)] = p
		}
	}
	return left
}

func TestCommitDraftsGoesOnPastAnUnreadableTaskDraft(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "a task landing whose commit failed leaves its file placed, uncommitted: SQLite's landing is all or nothing")
	cn := importOpContent(t)
	fail := true
	taskDraftFailing(cn, &fail)
	for _, user := range []string{"alice", "bob"} {
		if _, err := taskDraftCreate(cn, user, user+"'s beans"); err == nil {
			t.Fatalf("%s's task write's commit didn't fail", user)
		}
	}
	left := taskDraftsLeft(cn)
	alicePath, bobPath := left["alice"], left["bob"]
	if alicePath == "" || bobPath == "" || alicePath == bobPath {
		t.Fatalf("not one task file left as alice's and one as bob's: %v", left)
	}
	peas := taskDraftID(t, bobPath, "bob's beans")
	if err := os.WriteFile(alicePath, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	fail = false
	if err := cn.CommitDrafts(); err == nil {
		t.Error("CommitDrafts said nothing of alice's unreadable task draft")
	}
	for user, path := range map[string]string{"alice": alicePath, "bob": bobPath} {
		rel, _ := cn.WikiRel(path)
		if must(cn.IsUncommitted(path)) {
			t.Fatalf("%s's task draft %s left uncommitted", user, rel)
		}
		got := cn.RunGit("log", "-1", "--format=%an%n%B", "--", rel).Stdout
		if !strings.HasPrefix(got, user+"\n") {
			t.Errorf("%s's task draft committed otherwise than as %s's:\n%s", user, user, got)
		}
		if user == "alice" && strings.Contains(got, "Task: ") || user == "bob" && !strings.Contains(got, "Task: "+peas) {
			t.Errorf("%s's task draft committed with the wrong Task: lines:\n%s", user, got)
		}
	}
}

func TestCommitDraftsCommitsZonewikisOwnTaskDraftAsZonewikis(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "a task landing whose commit failed leaves its file placed, uncommitted: SQLite's landing is all or nothing")
	cn := importOpContent(t)
	fail := true
	taskDraftFailing(cn, &fail)
	rel := "_tasks/tasks.json"
	text := `[{"id":"t1","title":"Mend the fence","status":"open"}]` + "\n"
	// As ArchiveOldClosed lands at start: by Zonewiki itself.
	cn.PageStore()
	if _, err := cn.TaskFiles.Land("", "Rewrite the task files", nil, storage.Landing{Writes: []storage.Write{{Rel: rel, Text: &text}}}); err == nil {
		t.Fatal("Zonewiki's task landing's commit didn't fail")
	}
	fail = false
	if err := cn.CommitDrafts(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if must(cn.IsUncommitted(path)) {
		t.Fatalf("Zonewiki's task draft %s left uncommitted at the exit", rel)
	}
	zonewiki := cn.RunGit("log", "-1", "--format=%an", "--", "index.md").Stdout
	if got := cn.RunGit("log", "-1", "--format=%an", "--", rel).Stdout; got != zonewiki {
		t.Errorf("Zonewiki's task draft committed by %q, not as Zonewiki's (%q)", got, zonewiki)
	}
	if _, err := taskDraftCreate(cn, "bob", "Plant the peas"); err != nil {
		t.Fatal(err)
	}
}

// While Zonewiki runs, its own task landing whose commit failed (as
// ArchiveOldClosed's at start) is committed by the next task write's
// catch-up as Zonewiki's, on its own: not taken into that writer's commit.
func TestTheNextTaskWriteCatchesUpZonewikisOwnFailedLanding(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	second, path := catchUpLeftover(t, cn)
	cn.NoteDraft(path, "") // as ArchiveOldClosed's landing at start notes it: Zonewiki's
	data := jsonobj.Obj{}
	data.Set("title", "third")
	data.Set("list", "team")
	if _, err := cn.CreateTask(access.AsUser("bob"), data, "Create task"); err != nil {
		t.Fatal(err)
	}
	zonewiki := cn.RunGit("log", "-1", "--format=%an", "--", "index.md").Stdout
	if got := cn.RunGit("log", "-1", "--format=%an", "HEAD~1").Stdout; got != zonewiki {
		t.Errorf("Zonewiki's leftover not committed apart as Zonewiki's: HEAD~1 by %q, want %q", got, zonewiki)
	}
	if diff := cn.RunGit("show", "-U0", "HEAD").Stdout; strings.Contains(diff, second.ID) {
		t.Errorf("bob's commit took Zonewiki's leftover in:\n%s", diff)
	}
}
