package tasks

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// A task moved to another space takes its files along, to who sees the
// task: they lie under the new space's folder, committed, and nothing of
// them, not even an empty folder, stays under the old one (which
// TaskFolderAnywhere would find).
func TestACarriedTasksFilesGoToItsNewSpaceOnly(t *testing.T) {
	t.Parallel()
	cn, id, folder := carryTaskWiki(t)
	garden := taskmodel.SpaceOwner("garden")
	if err := carryToGarden(t, cn, id); err != nil {
		t.Fatal(err)
	}
	if storeFile(t, cn, filepath.Join(folder(garden), layouttest.Uploads(""), "scan.png")) != "scan" {
		t.Error("the file isn't in the new space's folder")
	}
	if left := x1Under(t, cn, folder(taskmodel.SharedOwner())); left != nil {
		t.Errorf("the old space's folder of the task's files: %v, want gone", left)
	}
	if left := must(cn.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Whole()})); len(left) != 0 {
		t.Errorf("left uncommitted: %v", left)
	}
}

// A file of the same name already in the new space's folder (an upload
// since, or one left there by hand) is never lost: it is kept beside
// under a free name, the carried one takes its name, which the task's
// text links, nothing stays where it was, and the task's move goes ahead
// (shared.carriedUpload). Free is a name none of the files that move
// along has (scan-2.png, so it is scan-3.png); the same bytes are kept
// once.
func TestACarryOntoAFileThereKeepsBoth(t *testing.T) {
	t.Parallel()
	carryOntoAFileThere(t)
}

// carryOntoAFileThere: TestACarryOntoAFileThereKeepsBoth on the store the
// test's wiki is kept in; before, on a store of one transaction, the
// same move refused as it is committed changes nothing.
func carryOntoAFileThere(t *testing.T) {
	t.Helper()
	cn, id, folder := carryTaskWiki(t)
	garden := taskmodel.SpaceOwner("garden")
	from, to := filepath.Join(folder(taskmodel.SharedOwner()), layouttest.Uploads("")), filepath.Join(folder(garden), layouttest.Uploads(""))
	seeded := map[string]string{
		filepath.Join(from, "scan-2.png"): "second", filepath.Join(from, "plan.png"): "plan",
		filepath.Join(to, "scan.png"): "newer", filepath.Join(to, "plan.png"): "plan",
	}
	for path, text := range seeded {
		if !storetest.KeptWhole() {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		storeByHandAt(t, cn, path, text)
	}
	seeded[filepath.Join(from, "scan.png")] = "scan"
	if storetest.KeptWhole() {
		x1RefuseCommit(cn, "")
		if err := carryToGarden(t, cn, id); err == nil {
			t.Fatal("the move went through with its commit refused")
		}
		cn.Steps = nil
		for path, want := range seeded {
			if got := storeFile(t, cn, path); got != want {
				t.Errorf("after the refused move %s holds %q, want %q", path, got, want)
			}
		}
	}
	if err := carryToGarden(t, cn, id); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"scan.png": "scan", "scan-2.png": "second", "scan-3.png": "newer", "plan.png": "plan"} {
		if got := storeFile(t, cn, filepath.Join(to, name)); got != want {
			t.Errorf("%s in the new space holds %q, want %q", name, got, want)
		}
	}
	if storeHas(cn, filepath.Join(to, "plan-2.png")) {
		t.Error("the file with the same bytes is there twice")
	}
	if left := x1Under(t, cn, folder(taskmodel.SharedOwner())); left != nil {
		t.Errorf("left where it was: %v", left)
	}
	if task := cn.TaskFiles.Find(id); task == nil || task.Owner != garden {
		t.Errorf("the task: %+v, want it in garden", task)
	}
	f, err := cn.OpenUpload(place.PlaceOfTask(id), "scan.png") // what the task's text links
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if got, err := io.ReadAll(f); err != nil || string(got) != "scan" {
		t.Errorf("the task's link to scan.png opens %q, %v", got, err)
	}
}

// A folder of the task's files that can't all be listed refuses the move
// before anything moves: never read as "no files".
func TestACarryWhoseFilesCantBeListedRefusesTheMove(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "a folder its mode makes unlistable")
	cn, id, folder := carryTaskWiki(t)
	assets := filepath.Join(folder(taskmodel.SharedOwner()), layouttest.Uploads(""))
	if err := os.Chmod(assets, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(assets, 0o755) })
	if err := carryToGarden(t, cn, id); err == nil {
		t.Fatal("the move went through")
	}
	_ = os.Chmod(assets, 0o755)
	if task := cn.TaskFiles.Find(id); task == nil || task.Owner != taskmodel.SharedOwner() {
		t.Errorf("the task: %+v, want it still in the main space", task)
	}
	if storeFile(t, cn, filepath.Join(assets, "scan.png")) != "scan" {
		t.Error("the file left its place")
	}
}
