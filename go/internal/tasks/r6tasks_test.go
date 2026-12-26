package tasks

import (
	"context"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// On two roots the task files are told checked per store: with no
// repository at the wiki's folder (Data/.git none) the mark of both is
// taken; a mark missing dev's line leaves dev alone unchecked, and of
// the shared owner (main's) and dev's only dev's is read again; a store
// without its repository (ops) is unchecked alone.
func TestR6TasksUncheckedPerStore(t *testing.T) {
	tk := r5MarkSplit(t)
	tk.markTasksChecked(true, tk.filedOwners())
	if got := tk.tasksUnchecked(); len(got) != 0 {
		t.Fatalf("the mark just written: unchecked %v", got)
	}
	owners := []access.Owner{taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")}
	full, err := os.ReadFile(tk.TasksCheckedPath())
	if err != nil {
		t.Fatal(err)
	}
	mainOnly := "2 users=true head=" + string(r5MarkHead(t, tk, "main")) + "@main\n"
	if err := os.WriteFile(tk.TasksCheckedPath(), []byte(mainOnly), 0o666); err != nil {
		t.Fatal(err)
	}
	unchecked := tk.tasksUnchecked()
	if !slices.Equal(slices.Collect(maps.Keys(unchecked)), []storage.StoreKey{"dev"}) {
		t.Errorf("a mark without dev's line: unchecked %v", unchecked)
	}
	if got := tk.ownersIn(owners, unchecked); !slices.Equal(got, owners[1:]) {
		t.Errorf("owners read again: %v; want dev's alone", got)
	}
	if err := os.WriteFile(tk.TasksCheckedPath(), full, 0o666); err != nil {
		t.Fatal(err)
	}
	// ops: a store whose folder has no repository (store.NoRepository).
	if err := os.Mkdir(filepath.Join(tk.Cfg.Data, "ops"), 0o777); err != nil {
		t.Fatal(err)
	}
	tk.SplitStores([]storage.StoreKey{"main", "dev", "ops"})
	if got := tk.tasksUnchecked(); !got["ops"] || got["main"] || got["dev"] {
		t.Errorf("ops without its repository: unchecked %v; want ops alone", got)
	}
	if got := tk.ownersIn(owners, nil); got != nil {
		t.Errorf("none unchecked: %v read again", got)
	}
}

// On two roots a task file an earlier run left uncommitted in main is
// committed at the start, in main, though the wiki's folder has no
// repository of its own.
func TestR6LeftTaskFilesCommittedInTheirStore(t *testing.T) {
	tk := r5MarkSplit(t)
	file := filepath.Join(tk.TaskFiles.Dir(taskmodel.SharedOwner()), "tasks.json")
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("[]\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	rel, _ := tk.WikiRel(file)
	if _, ok := tk.TaskFiles.FileOwner(rel); !ok {
		t.Fatalf("%s is no task file", rel)
	}
	tk.CommitLeftTaskFiles()
	h, err := tk.HistoryIn("main")
	if err != nil {
		t.Fatal(err)
	}
	left, err := h.Unversioned(context.Background(), storage.UnversionedAsk{In: storage.Whole()})
	if err != nil || len(left) != 0 {
		t.Errorf("main after the start: %v left uncommitted, %v", left, err)
	}
}

// r6DevSpaceSplit: r5MarkSplit with dev a space (alice its member), so
// that its task folder, dev/_tasks, is one a start reads.
func r6DevSpaceSplit(t *testing.T) *Tasks {
	t.Helper()
	tk := r5MarkSplit(t)
	accesstest.Users(t, tk.Access, "alice")
	tk.Settings().Users["alice"].Groups = []string{"dev"}
	tk.Settings().JoinGroups()
	if !slices.Contains(tk.TaskFiles.EveryOwner(), taskmodel.SpaceOwner("dev")) {
		t.Fatalf("dev is no owner of task files: %v", tk.TaskFiles.EveryOwner())
	}
	return tk
}

// r6TasksLeftIn: what the store key's repository doesn't hold yet.
func r6TasksLeftIn(t *testing.T, tk *Tasks, key storage.StoreKey) []storage.Unversioned {
	t.Helper()
	h, err := tk.HistoryIn(key)
	if err != nil {
		t.Fatal(err)
	}
	left, err := h.Unversioned(context.Background(), storage.UnversionedAsk{In: storage.Whole()})
	if err != nil {
		t.Fatal(err)
	}
	return left
}

// On two roots task files an earlier run left uncommitted in both main
// and dev are committed at the start, each in its own store's landing:
// none is refused as a landing across stores. What is uncommitted is asked
// of the stores side by side.
func TestR6LeftTaskFilesOfBothStoresCommitted(t *testing.T) {
	tk := r6DevSpaceSplit(t)
	for _, o := range []access.Owner{taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")} {
		if err := taskfiles.Write(tk.TaskFiles.OpenPath(o), nil, false); err != nil {
			t.Fatal(err)
		}
	}
	met := plaintest.GitsMeet(t, "status")
	tk.CommitLeftTaskFiles()
	if !met() {
		t.Error("one store is asked after the other")
	}
	for _, key := range []storage.StoreKey{"main", "dev"} {
		if left := r6TasksLeftIn(t, tk, key); len(left) != 0 {
			t.Errorf("%s after the start: %v left uncommitted", key, left)
		}
	}
}

// One store that can't say what is uncommitted, the first asked, is said in
// the log, and its files stay; the other's are committed all the same.
func TestR6LeftTaskFilesOfAStoreThatCantBeListed(t *testing.T) {
	tk := r6DevSpaceSplit(t)
	for _, o := range []access.Owner{taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")} {
		if err := taskfiles.Write(tk.TaskFiles.OpenPath(o), nil, false); err != nil {
			t.Fatal(err)
		}
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin, path := t.TempDir(), os.Getenv("PATH")
	script := "#!/bin/sh\ncase \"${PWD##*/} $*\" in 'dev '*status*) echo 'fatal: failing on purpose' >&2; exit 1;; esac\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+path)
	log := plaintest.StderrOf(t, tk.CommitLeftTaskFiles)
	t.Setenv("PATH", path)
	if strings.Count(log, "couldn't be listed, so none is committed now") != 1 {
		t.Errorf("the log says %q; want one line of the store that can't be listed", log)
	}
	if left := r6TasksLeftIn(t, tk, "dev"); len(left) == 0 {
		t.Error("dev's are committed though git couldn't list them")
	}
	if left := r6TasksLeftIn(t, tk, "main"); len(left) != 0 {
		t.Errorf("main: %v left uncommitted", left)
	}
}

// On two roots a start that rereads the task files of both stores (no
// mark) files each store's in a landing of its own: hand-edited files in
// main and dev are both written in Zonewiki's format and committed.
func TestR6SetUpFilesTheTasksOfBothStores(t *testing.T) {
	tk := r6DevSpaceSplit(t)
	task := &access.Task{ID: foldersTaskID, Title: "Water"}
	for _, o := range []access.Owner{taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")} {
		if err := taskfiles.Write(tk.TaskFiles.OpenPath(o), []*access.Task{task}, false); err != nil {
			t.Fatal(err)
		}
		text, err := os.ReadFile(tk.TaskFiles.OpenPath(o))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(tk.TaskFiles.OpenPath(o), append([]byte("\n\n"), text...), 0o666); err != nil { // by hand
			t.Fatal(err)
		}
		rel, _ := tk.WikiRel(tk.TaskFiles.OpenPath(o))
		key, _, err := tk.HistoryOfRel(rel)
		if err != nil {
			t.Fatal(err)
		}
		r6TasksGit(t, tk, key, "add", "-A")
		r6TasksGit(t, tk, key, "commit", "-q", "-m", "By hand")
	}
	if err := os.Remove(tk.TasksCheckedPath()); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	tk.SetUpTasks()
	for _, key := range []storage.StoreKey{"main", "dev"} {
		if left := r6TasksLeftIn(t, tk, key); len(left) != 0 {
			t.Errorf("%s after the start: %v left uncommitted", key, left)
		}
	}
	for _, o := range []access.Owner{taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")} {
		if text, _ := os.ReadFile(tk.TaskFiles.OpenPath(o)); strings.HasPrefix(string(text), "\n") {
			t.Errorf("%v's file not written in Zonewiki's format: %.80q", o, text)
		}
	}
	if !tasksAllChecked(tk) {
		t.Error("the start's mark isn't taken")
	}
}

// r6TasksGit: git run in the store key's repository.
func r6TasksGit(t *testing.T, tk *Tasks, key storage.StoreKey, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", filepath.Join(tk.Cfg.Data, string(key))}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v in %s: %v %s", args, key, err, out)
	}
}

// A start while the spaces' files are away files no made space's tasks,
// so its mark leaves dev's line empty: once they are back, dev's task
// files alone are read again.
func TestAStartsMarkLeavesOutAStoreItDidntFile(t *testing.T) {
	tk := r5MarkSplit(t)
	dir := tk.StatePath(people.SpaceFilesDir)
	if err := errors.Join(os.Rename(dir, dir+"-away"), os.Symlink(dir+"-none", dir)); err != nil {
		t.Fatal(err)
	}
	tk.TakeSpacesNow()
	tk.SetUpTasks()
	if err := errors.Join(os.Remove(dir), os.Rename(dir+"-away", dir)); err != nil {
		t.Fatal(err)
	}
	tk.TakeSpacesNow()
	if got := slices.Collect(maps.Keys(tk.tasksUnchecked())); !slices.Equal(got, []storage.StoreKey{"dev"}) {
		t.Errorf("unchecked with the files back: %q, want dev alone", got)
	}
}

// A commit of dev's tasks by Zonewiki moves no line of the mark a start
// left empty, not having filed dev's: the next start reads them still.
// One in main, filed, moves main's; a store made since gets its line.
func TestACommitFillsNoLineAStartLeftEmpty(t *testing.T) {
	tk := r5MarkSplit(t)
	was := TaskMarkDelay
	TaskMarkDelay = time.Millisecond
	t.Cleanup(func() { TaskMarkDelay = was })
	tk.markTasksChecked(true, []access.Owner{taskmodel.SharedOwner()})
	for _, key := range []storage.StoreKey{"dev", "main", "ops"} {
		tk.NoteTaskCommit([]string{string(key) + "/_tasks/tasks.json"}, storage.VersionAt{Store: key, ID: "0123456789abcdef0123456789abcdef01234567"})
	}
	var heads map[storage.StoreKey]storage.Version
	for end := time.Now().Add(5 * time.Second); heads["ops"] == "" && time.Now().Before(end); time.Sleep(time.Millisecond) {
		mark, err := os.ReadFile(tk.TasksCheckedPath())
		if err != nil {
			t.Fatal(err)
		}
		heads = TasksMarkHeads(string(mark))
	}
	if heads["dev"] != "" || heads["main"] == "" || heads["main"] != heads["ops"] {
		t.Errorf("the mark: %q; want main and ops at their commit, dev at none", heads)
	}
}
