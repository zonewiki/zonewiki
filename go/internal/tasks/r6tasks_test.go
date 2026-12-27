package tasks

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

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

// On two roots a start files each store's closed tasks of a month that
// ended in a landing of its own: main's and dev's are both committed.
func TestR6SetUpFilesTheTasksOfBothStores(t *testing.T) {
	tk := r6DevSpaceSplit(t)
	task := &access.Task{ID: foldersTaskID, Title: "Water", ClosedAt: "2001-05-01T10:00:00"}
	owners := []access.Owner{taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")}
	for _, o := range owners {
		if err := taskfiles.Write(tk.TaskFiles.ClosedPath(o), []*access.Task{task}, false); err != nil {
			t.Fatal(err)
		}
	}
	tk.FileEndedMonths()
	for _, key := range []storage.StoreKey{"main", "dev"} {
		if left := r6TasksLeftIn(t, tk, key); len(left) != 0 {
			t.Errorf("%s after the start: %v left uncommitted", key, left)
		}
	}
	for _, o := range owners {
		if text, _ := os.ReadFile(tk.TaskFiles.ArchivePath(o, "2001-05")); !strings.Contains(string(text), foldersTaskID) {
			t.Errorf("%v's closed task isn't in its month's archive: %.80q", o, text)
		}
	}
}

// r6TasksGit: git run in the store key's repository.
func r6TasksGit(t *testing.T, tk *Tasks, key storage.StoreKey, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", filepath.Join(tk.Cfg.Data, string(key))}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v in %s: %v %s", args, key, err, out)
	}
}
