package tasks

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// A task write whose commit git refuses says so, as a page save does: the
// change is written (the task is there, its file in the Uncommitted list),
// not committed, and the write's error says that.
func TestTaskWriteSaysItsCommitWasRefused(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	newTestTask(t, ph, cn, "alice", "first", false)
	head := headSHA(t, cn, "main")
	refuseCommits(t, cn)
	data := jsonobj.Obj{}
	data.Set("title", "second")
	data.Set("list", "team")
	task, err := cn.CreateTask(access.AsUser("alice"), data, "Create task")
	if err == nil || !pagefiles.WrittenAnyway(err) {
		t.Fatalf("the write: %v", err)
	}
	if task == nil || openByID(cn, "alice")[task.ID] == nil {
		t.Errorf("the task isn't written: %v", task)
	}
	if headSHA(t, cn, "main") != head || len(plaintest.Must(cn.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Whole()}))) == 0 {
		t.Errorf("committed, or not in the Uncommitted list: %v", plaintest.Must(cn.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Whole()})))
	}
}

// A task write whose commit failed leaves its file uncommitted; the next
// task write to that file commits it first, on its own and in the name of
// whoever wrote it, then its own change: not both as one commit of the
// second writer's.
func TestTaskWriteCommitsAnEarlierUncommittedChangeFirst(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	second, _ := catchUpLeftover(t, ph, cn)
	third := newTestTask(t, ph, cn, "bob", "third", false)
	if got, want := catchUpCommit(cn, "HEAD~1"), "alice\n"+commitwords.TasksUncommittedSaved.Words()+"\n"+second.ID; got != want {
		t.Errorf("the catch-up commit: %q, want %q", got, want)
	}
	if diff := storetest.GitIn(t, cn.Store, "main", "show", "HEAD~1").Stdout; !strings.Contains(diff, "second") || strings.Contains(diff, "third") {
		t.Errorf("the catch-up commit's change:\n%s", diff)
	}
	if got, want := catchUpCommit(cn, "HEAD"), "bob\n"+commitwords.TaskCreated.Words()+"\n"+third.ID; got != want {
		t.Errorf("the write's own commit: %q, want %q", got, want)
	}
	if left := plaintest.Must(cn.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Whole()})); len(left) != 0 {
		t.Errorf("still uncommitted: %v", left)
	}
}

// A catch-up git refuses is logged and the write goes on as without it:
// a hook that rejects the leftover's content doesn't keep its writer from
// fixing it, the fix's commit taking the leftover in, as it always did.
func TestACatchUpRefusedLetsTheWriterFixTheLeftover(t *testing.T) {
	storetest.OnDiskOnly(t, "a commit git's pre-commit hook refuses, the write left uncommitted")
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	newTestTask(t, ph, cn, "alice", "first", false)
	accesstest.GitRefuses(t, cn.Access, func(l store.Landing) bool { // what the commit would take in holds SECRET
		for _, w := range l.Writes {
			if w.Text != nil && strings.Contains(*w.Text, "SECRET") {
				return true
			}
		}
		for _, path := range l.Also { // paths, as Landing.Also holds them
			b, err := os.ReadFile(path)
			if err != nil { // refused for a wrong path, not SECRET: the test would prove nothing
				t.Errorf("the landing's %s: %v", path, err)
				return true
			}
			if strings.Contains(string(b), "SECRET") {
				return true
			}
		}
		return false
	})
	data := jsonobj.Obj{}
	data.Set("title", "SECRET")
	data.Set("list", "team")
	task, err := cn.CreateTask(access.AsUser("alice"), data, commitwords.TaskCreated.Say())
	if err == nil || !pagefiles.WrittenAnyway(err) || task == nil {
		t.Fatalf("the rejected write: %v", err)
	}
	head := headSHA(t, cn, "main")
	fix := jsonobj.Obj{}
	fix.Set("title", "clean")
	if _, err := cn.UpdateTask(access.AsUser("alice"), task.ID, fix, ""); err != nil {
		t.Fatalf("the fix: %v", err)
	}
	if got := strings.TrimSpace(storetest.GitIn(t, cn.Store, "main", "rev-list", "--count", head+"..HEAD").Stdout); got != "1" {
		t.Errorf("commits of the fix: %s, want one", got)
	}
	if left := plaintest.Must(cn.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Whole()})); len(left) != 0 {
		t.Errorf("still uncommitted: %v", left)
	}
}

// With git refusing every commit the catch-up fails too, and the write
// answers as it would without one: written, not committed; the leftover's
// draft keeps its first writer, bob joined last (the store's KeepDraft),
// so its last writer is bob.
func TestACatchUpGitRefusesLeavesTheWriteAsItWas(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	_, file := catchUpLeftover(t, ph, cn)
	refuseCommits(t, cn)
	head := headSHA(t, cn, "main")
	data := jsonobj.Obj{}
	data.Set("title", "third")
	data.Set("list", "team")
	third, err := cn.CreateTask(access.AsUser("bob"), data, commitwords.TaskCreated.Say())
	if err == nil || !pagefiles.WrittenAnyway(err) || third == nil || openByID(cn, "bob")[third.ID] == nil {
		t.Fatalf("the write: %v", err)
	}
	if headSHA(t, cn, "main") != head || draftWriterOf(cn, file) != "bob" {
		t.Errorf("committed, or the draft is %q's", draftWriterOf(cn, file))
	}
}

// A draft whose file was committed by hand since: no catch-up commit, the
// draft forgotten, the write goes on.
func TestACatchUpOfAStaleDraftCommitsNothing(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	_, file := catchUpLeftover(t, ph, cn)
	if r := storetest.GitIn(t, cn.Store, "main", "commit", "-qam", "by hand"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	head := headSHA(t, cn, "main")
	newTestTask(t, ph, cn, "bob", "third", false)
	if got := catchUpCommit(cn, "HEAD~1"); strings.TrimSpace(storetest.GitIn(t, cn.Store, "main", "rev-parse", "HEAD~1").Stdout) != head {
		t.Errorf("a commit before the write's own: %q", got)
	}
	if draftWriterOf(cn, file) != "" {
		t.Errorf("the draft is still %q's", draftWriterOf(cn, file))
	}
}

// A list's move writes its registries pending (B6.3b3), holding no
// reader, so its task write catches up first like any other: the
// leftover in a commit of its own, before the move's.
func TestAListsMoveCatchesUpBeforeItsTasks(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	catchUpLeftover(t, ph, cn)
	head := headSHA(t, cn, "main")
	_, asked := cn.SetListPlaceOp(ph, access.AsUser("alice"), "team", "dev", "", "")
	if _, err := cn.SetListPlaceOp(ph, access.AsUser("alice"), "team", "dev", sharedtest.AskDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	log := strings.Split(strings.TrimSpace(storetest.GitIn(t, cn.Store, "main", "log", "--format=%s", head+"..HEAD").Stdout), "\n")
	// The move across spaces lands as a sequence: a commit of main's per
	// round, all after the catch-up's.
	if n := len(log); n < 2 || log[n-1] != commitwords.TasksUncommittedSaved.Words() || slices.Contains(log[:n-1], log[n-1]) {
		t.Errorf("the move's commits, newest first: %q", log)
	}
	if left := plaintest.Must(cn.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Whole()})); len(left) != 0 {
		t.Errorf("still uncommitted: %v", left)
	}
}

// A task file a killed run left uncommitted has no draft note after the
// restart (who wrote it was in that run's memory): the start commits it
// on its own in Zonewiki's name, naming the tasks it changed, rather than
// leaving it for the next task write's commit under that writer's name.
// A page left uncommitted, and a file in the task folders that is no task
// file, stay as they are.
func TestAStartCommitsATaskFileLeftUncommitted(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	second, file := catchUpLeftover(t, ph, cn)
	rel, _ := cn.WikiRel(file)
	cn.ForgetDrafts(rel) // the restart: no draft note
	page := filepath.Join(cn.Cfg.Data, "main", "index.md")
	other := filepath.Join(filepath.Dir(file), "notes.txt")
	for path, text := range map[string]string{page: "# Home\n\nEdited by hand.\n", other: "not a task file\n"} {
		if err := os.WriteFile(path, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	cn.CommitLeftTaskFiles()
	if got, want := catchUpCommit(cn, "HEAD"), "Zonewiki\n"+commitwords.TasksUncommittedSaved.Words()+"\n"+second.ID; got != want {
		t.Errorf("the start's commit: %q, want %q", got, want)
	}
	var left []string
	for _, f := range plaintest.Must(cn.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Whole()})) {
		left = append(left, filepath.Base(f.Rel))
	}
	slices.Sort(left)
	if want := []string{"index.md", "notes.txt"}; !slices.Equal(left, want) {
		t.Errorf("uncommitted after the start: %v, want %v", left, want)
	}
}

// A lists.json a killed run left uncommitted (a list's rename cut off
// after it) is committed at the start too, in Zonewiki's name, naming no
// task: no task write would take it in later.
func TestAStartCommitsAListsFileLeftUncommitted(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	if _, err := cn.CreateListOp(sharedtest.HoldPages(t, cn), access.AsUser("alice"), "board", false, false, "", ""); err != nil {
		t.Fatal(err)
	}
	path := cn.TaskFiles.ListsPath(taskmodel.SharedOwner())
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o666); err != nil {
		t.Fatal(err)
	}
	cn.CommitLeftTaskFiles()
	if got, want := catchUpCommit(cn, "HEAD"), "Zonewiki\n"+commitwords.TasksUncommittedSaved.Words(); got != want {
		t.Errorf("the start's commit: %q, want %q", got, want)
	}
	if left := plaintest.Must(cn.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Whole()})); len(left) != 0 {
		t.Errorf("still uncommitted: %v", left)
	}
}
