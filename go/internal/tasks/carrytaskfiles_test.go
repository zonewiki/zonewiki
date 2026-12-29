package tasks

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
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
	if accesstest.File(t, cn.Access, filepath.Join(folder(garden), layouttest.Uploads(""), "scan.png")) != "scan" {
		t.Error("the file isn't in the new space's folder")
	}
	if left := x1Under(t, cn, folder(taskmodel.SharedOwner())); left != nil {
		t.Errorf("the old space's folder of the task's files: %v, want gone", left)
	}
	if left := plaintest.Must(cn.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Whole()})); len(left) != 0 {
		t.Errorf("left uncommitted: %v", left)
	}
}

// A file of the same name already in the new space's folder (an upload
// since, or one left there by hand) is never lost: it is kept beside
// under a free name, the carried one takes its name, which the task's
// text links, nothing stays where it was, and the task's move goes ahead
// (shared.carriedUpload). Free is a name none of the files that move
// along has (scan-2.png) and none there (scan-3.png), so it is
// scan-4.png; the same bytes are kept once.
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
		filepath.Join(to, "scan-3.png"): "third",
	}
	for path, text := range seeded {
		if !storetest.KeptWhole() {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		accesstest.ByHandAt(t, cn.Access, path, text)
	}
	seeded[filepath.Join(from, "scan.png")] = "scan"
	if storetest.KeptWhole() {
		x1RefuseCommit(cn, "")
		if err := carryToGarden(t, cn, id); err == nil {
			t.Fatal("the move went through with its commit refused")
		}
		cn.Steps = nil
		for path, want := range seeded {
			if got := accesstest.File(t, cn.Access, path); got != want {
				t.Errorf("after the refused move %s holds %q, want %q", path, got, want)
			}
		}
	}
	if err := carryToGarden(t, cn, id); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"scan.png": "scan", "scan-2.png": "second", "scan-3.png": "third", "scan-4.png": "newer", "plan.png": "plan"} {
		if got := accesstest.File(t, cn.Access, filepath.Join(to, name)); got != want {
			t.Errorf("%s in the new space holds %q, want %q", name, got, want)
		}
	}
	if accesstest.Has(cn.Access, filepath.Join(to, "plan-2.png")) {
		t.Error("the file with the same bytes is there twice")
	}
	if left := x1Under(t, cn, folder(taskmodel.SharedOwner())); left != nil {
		t.Errorf("left where it was: %v", left)
	}
	if task := cn.TaskFiles.Find(id); task == nil || task.Owner != garden {
		t.Errorf("the task: %+v, want it in garden", task)
	}
	f, err := cn.OpenUpload(place.PlaceOfTask(id, garden), "scan.png") // what the task's text links
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if got, err := io.ReadAll(f); err != nil || string(got) != "scan" {
		t.Errorf("the task's link to scan.png opens %q, %v", got, err)
	}
}

// A file there of a name as long as a file system lets one be is kept
// beside too: its stem loses whole characters until the free name can be
// written, its suffix stays; two whose names come to one get a name each;
// and one whose suffix is nearly all of its name loses its end.
func TestACarryOntoALongNamedFileKeepsBoth(t *testing.T) {
	t.Parallel()
	storetest.OnDiskOnly(t, "a file system's longest name")
	cn, id, folder := carryTaskWiki(t)
	from, to := filepath.Join(folder(taskmodel.SharedOwner()), layouttest.Uploads("")), filepath.Join(folder(taskmodel.SpaceOwner("garden")), layouttest.Uploads(""))
	if err := os.MkdirAll(to, 0o755); err != nil {
		t.Fatal(err)
	}
	stem := strings.Repeat("ä", 124)
	euro, lira, titled := stem+"€.png", stem+"₤.png", "1."+strings.Repeat("ä", 126)+"z"
	for _, name := range []string{euro, lira, titled} {
		if len(name) != 255 {
			t.Fatalf("%s has %d bytes, want 255", name, len(name))
		}
		accesstest.ByHandAt(t, cn.Access, filepath.Join(from, name), "moved "+name)
		accesstest.ByHandAt(t, cn.Access, filepath.Join(to, name), "there "+name)
	}
	if err := carryToGarden(t, cn, id); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{euro, lira, titled} {
		if got := accesstest.File(t, cn.Access, filepath.Join(to, name)); got != "moved "+name {
			t.Errorf("%s in the new space holds %q", name, got)
		}
	}
	beside := []string{accesstest.File(t, cn.Access, filepath.Join(to, stem+"-2.png")), accesstest.File(t, cn.Access, filepath.Join(to, stem+"-3.png"))}
	slices.Sort(beside)
	if want := []string{"there " + lira, "there " + euro}; !slices.Equal(beside, want) {
		t.Errorf("kept beside: %q, want %q", beside, want)
	}
	if got := accesstest.File(t, cn.Access, filepath.Join(to, "1."+strings.Repeat("ä", 125)+"-2")); got != "there "+titled {
		t.Errorf("the one with a long suffix kept beside: %q", got)
	}
}

// A folder of the task's files that can't all be listed refuses the move
// before anything moves: never read as "no files".
func TestACarryWhoseFilesCantBeListedRefusesTheMove(t *testing.T) {
	t.Parallel()
	storetest.OnDiskOnly(t, "a folder its mode makes unlistable")
	cn, id, folder := carryTaskWiki(t)
	assets := filepath.Join(folder(taskmodel.SharedOwner()), layouttest.Uploads(""))
	if err := os.Chmod(assets, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(assets, 0o755) })
	if err, want := carryToGarden(t, cn, id), msgTaskFilesUnread.With("beds").String(); err == nil || err.Error() != want {
		t.Fatalf("the move: %v, want %q", err, want)
	}
	_ = os.Chmod(assets, 0o755)
	if task := cn.TaskFiles.Find(id); task == nil || task.Owner != taskmodel.SharedOwner() {
		t.Errorf("the task: %+v, want it still in the main space", task)
	}
	if accesstest.File(t, cn.Access, filepath.Join(assets, "scan.png")) != "scan" {
		t.Error("the file left its place")
	}
}
