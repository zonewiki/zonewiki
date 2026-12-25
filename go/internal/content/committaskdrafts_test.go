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
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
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
	list, _ := taskmodel.Parse(plaintest.Must(os.ReadFile(path)))
	for _, task := range list {
		if task.Title == title {
			return task.ID
		}
	}
	t.Fatalf("no task %q in %s", title, path)
	return ""
}

// taskDraftOfAlice: alice's task "Sow the beans" written in cn with its
// commit failing, so its task file stays placed and uncommitted, noted as
// alice's; the file's path in the wiki (rel) and on disk. Commits go
// through again after it.
func taskDraftOfAlice(t *testing.T, cn *Content) (rel, path string) {
	t.Helper()
	fail := true
	taskDraftFailing(cn, &fail)
	defer func() { fail = false }()
	if _, err := taskDraftCreate(cn, "alice", "Sow the beans"); err == nil {
		t.Fatal("the task write's commit didn't fail")
	}
	path = taskDraftsLeft(t, cn)["alice"]
	if path == "" {
		t.Fatal("no task file left uncommitted as alice's")
	}
	return filepath.ToSlash(plaintest.Must(filepath.Rel(cn.Cfg.Data, path))), path
}

// A task write placed and not committed is committed by the exit's
// CommitDrafts as a task write's catch-up commits it: in its writer's
// name, the tasks it changed named in Task: trailers, not as a page's
// draft (CommitMessage); the next writer's commit carries only their own task.
func TestCommitDraftsCommitsAFailedTaskLandingInItsWritersName(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "a task landing whose commit failed leaves its file placed, uncommitted: SQLite's landing is all or nothing")
	cn := importOpContent(t)
	rel, path := taskDraftOfAlice(t, cn)
	beans := taskDraftID(t, path, "Sow the beans")
	ph := sharedtest.HoldPages(t, cn)
	cn.CommitDrafts(ph)
	if plaintest.Must(cn.IsUncommitted(path)) || draftWriterOf(cn, path) != "" {
		t.Fatalf("CommitDrafts left %s uncommitted, or still notes it", rel)
	}
	got := taskDraftLog(t, cn, "%an%n%B", rel)
	if !strings.HasPrefix(got, "alice\n") || !strings.Contains(got, "Task: "+beans) || strings.Contains(got, string(history.CommitMessage(rel))) {
		t.Errorf("committed otherwise than as alice's task write naming %s:\n%s", beans, got)
	}
	peas, err := taskDraftCreate(cn, "bob", "Plant the peas")
	if err != nil {
		t.Fatal(err)
	}
	last := storetest.GitIn(t, cn.Store, layouttest.Own("bob"), "log", "-1", "--format=%an%n%B").Stdout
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

// taskDraftsLeft: the task files git has uncommitted in any of the
// wiki's repositories, by DraftAuthor (the paths).
func taskDraftsLeft(t *testing.T, cn *Content) map[string]string {
	t.Helper()
	left := map[string]string{}
	repos, err := cn.Repositories()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range repos {
		for _, line := range strings.Split(storetest.GitIn(t, cn.Store, string(r.Key), "status", "--porcelain", "-uall").Stdout, "\n") {
			if f := strings.TrimSpace(line); len(f) > 3 && tasksyntax.IsTaskFile(f[3:]) {
				p := filepath.Join(r.Dir, filepath.FromSlash(f[3:]))
				left[draftWriterOf(cn, p)] = p
			}
		}
	}
	return left
}

// taskDraftLog: git log -1 with format of the wiki rel, in the
// repository of rel's store.
func taskDraftLog(t *testing.T, cn *Content, format, rel string) string {
	t.Helper()
	key, inner, ok := place.StoreOf(rel)
	if !ok {
		t.Fatalf("%q is in no store", rel)
	}
	return storetest.GitIn(t, cn.Store, key, "log", "-1", "--format="+format, "--", inner).Stdout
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
	left := taskDraftsLeft(t, cn)
	alicePath, bobPath := left["alice"], left["bob"]
	if alicePath == "" || bobPath == "" || alicePath == bobPath {
		t.Fatalf("not one task file left as alice's and one as bob's: %v", left)
	}
	peas := taskDraftID(t, bobPath, "bob's beans")
	if err := os.WriteFile(alicePath, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	cn.NoteDraft(alicePath, "alice") // still hers: a hand edit under her note would be no one's draft
	fail = false
	ph := sharedtest.HoldPages(t, cn)
	if err := cn.CommitDrafts(ph); err == nil {
		t.Error("CommitDrafts said nothing of alice's unreadable task draft")
	}
	for user, path := range map[string]string{"alice": alicePath, "bob": bobPath} {
		rel, _ := cn.WikiRel(path)
		if plaintest.Must(cn.IsUncommitted(path)) {
			t.Fatalf("%s's task draft %s left uncommitted", user, rel)
		}
		got := taskDraftLog(t, cn, "%an%n%B", rel)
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
	rel := layouttest.TasksFile(layouttest.Main)
	text := `[{"id":"t1","title":"Mend the fence","status":"open"}]` + "\n"
	// As ArchiveOldClosed lands at start: by Zonewiki itself.
	cn.PageStore()
	if _, err := cn.TaskFiles.Land("", "Rewrite the task files", nil, nil, storage.Landing{Writes: []storage.Write{{Rel: rel, Text: &text}}}); err == nil {
		t.Fatal("Zonewiki's task landing's commit didn't fail")
	}
	fail = false
	ph := sharedtest.HoldPages(t, cn)
	if err := cn.CommitDrafts(ph); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if plaintest.Must(cn.IsUncommitted(path)) {
		t.Fatalf("Zonewiki's task draft %s left uncommitted at the exit", rel)
	}
	zonewiki := taskDraftLog(t, cn, "%an", "main/index.md")
	if got := taskDraftLog(t, cn, "%an", rel); got != zonewiki {
		t.Errorf("Zonewiki's task draft committed by %q, not as Zonewiki's (%q)", got, zonewiki)
	}
	if _, err := taskDraftCreate(cn, "bob", "Plant the peas"); err != nil {
		t.Fatal(err)
	}
}
