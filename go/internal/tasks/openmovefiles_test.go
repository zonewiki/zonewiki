package tasks

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// openMoveStopped: partContent's wiki, its list board deleted into
// garden's beds and stopped after the stop-th part of that sequence.
func openMoveStopped(t *testing.T, stop int) (*Tasks, map[string]string) {
	t.Helper()
	cn, ids, err := openMoveDeleted(t, stop, func(*Tasks) error { return errPartStopped })
	if !errors.Is(err, errPartStopped) {
		t.Fatalf("stopped after part %d, the delete answers %v", stop, err)
	}
	return cn, ids
}

// openMoveDeleted: partContent's wiki, its list board deleted into
// garden's beds, after called once the part-th part of that sequence
// landed (its error stops it there); what the delete answers.
func openMoveDeleted(t *testing.T, part int, after func(cn *Tasks) error) (*Tasks, map[string]string, error) {
	t.Helper()
	storeOnDiskOnly(t, "a change across spaces landed part by part")
	cn, ids := partContent(t)
	door := partDoors[slices.IndexFunc(partDoors, func(d partDoor) bool { return d.name == "a list deleted into another space" })]
	landed := 0
	cn.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			if landed++; landed == part {
				return after(cn)
			}
		}
		return nil
	}
	var err error
	cn.WithPagesLocked(func(ph shared.PagesHeld) { err = door.write(t, ph, cn, ids) })
	cn.Steps = nil
	return cn, ids, err
}

// Deleting the list is refused as garden's task file changed once the
// files' copies landed: the tasks stay, and the copies too, for good:
// no start takes them away, once an admin closed the change neither.
// They are no one's: the task's files are its own space's alone, and
// where a task moves after all its copy is kept beside, or once where the
// bytes are the same.
func TestTheCopiesOfARefusedMoveStayNoOnes(t *testing.T) {
	cn, ids, err := openMoveDeleted(t, 1, func(cn *Tasks) error {
		path := cn.TaskFiles.PathIn(taskmodel.SpaceOwner("garden"), "beds", "tasks.json")
		return os.WriteFile(path, []byte(fileText(t, path)+"\n"), 0o644)
	})
	if err == nil {
		t.Fatal("the delete went through")
	}
	open, err := cn.OpenSequences()
	if err != nil || len(open) != 1 {
		t.Fatalf("open: %+v %v", open, err)
	}
	if err := os.RemoveAll(cn.StatePath("sequences", open[0].ID)); err != nil {
		t.Fatal(err)
	}
	if err := cn.FinishSequences(t.Context()); err != nil {
		t.Fatal(err)
	}
	garden := taskmodel.SpaceOwner("garden")
	note := func(title, name string) string {
		return filepath.Join(cn.Cfg.Data, filepath.FromSlash(layouttest.Uploads(layouttest.TaskFiles(place.OwnerFolder(garden), ids[title]), name)))
	}
	if err := os.WriteFile(note("Sow", "note.txt"), []byte("the copy"), 0o644); err != nil { // told from the task's own
		t.Fatal(err)
	}
	opens := func(when string) {
		t.Helper()
		for _, title := range partTitles[:4] {
			f, err := cn.OpenUpload(place.PlaceOfTask(ids[title]), "note.txt")
			if err != nil {
				t.Fatalf("%s: %s: %v", when, title, err)
			}
			if got, err := io.ReadAll(f); err != nil || string(got) != "a note of "+title {
				t.Errorf("%s the file of %s is %q, %v", when, title, got, err)
			}
			_ = f.Close()
		}
	}
	opens("before the move")
	d := lookAtTasks(t, cn)
	for _, title := range partTitles[:4] {
		id, main := ids[title], taskmodel.SharedOwner()
		if len(d.tasks[id]) != 1 || !d.in(id, main) || len(d.files[id]) != 2 {
			t.Errorf("%s held by %+v, its files in %v", title, d.tasks[id], d.files[id])
		}
	}
	for _, title := range []string{"Sow", "Reap"} {
		if err := partMoveAsked(t, cn, ids[title], "garden/beds"); err != nil {
			t.Fatal(err)
		}
	}
	opens("after it")
	if got := fileText(t, note("Sow", "note-2.txt")); got != "the copy" {
		t.Errorf("the copy with other bytes, kept beside: %q", got)
	}
	if pagefiles.Exists(note("Reap", "note-2.txt")) {
		t.Error("the copy with the same bytes is there twice")
	}
}

// A task file of an open sequence's part not in place, uncommitted at a
// start (its landing failed there again): CommitLeftTaskFiles leaves it
// so, as committed alone it would be half of the change, while the intent
// can't be read too; once it is gone it commits it, as any other.
func TestCommitLeftTaskFilesLeavesAnOpenSequencesFile(t *testing.T) {
	cn, _ := openMoveStopped(t, 1)
	open, err := cn.OpenSequences()
	if err != nil || len(open) != 1 {
		t.Fatalf("open sequences %v, %v; want one", open, err)
	}
	var file string
	for _, p := range open[0].Parts {
		for _, rel := range p.Rels {
			if _, ok := cn.TaskFiles.FileOwner(rel); ok && !p.Placed() {
				file = filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
			}
		}
	}
	text := fileText(t, file) + "\n"
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	left := func() bool {
		files, err := cn.UnversionedFiles(t.Context(), storage.UnversionedAsk{In: storage.Under(cn.taskDirs()...)})
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if filepath.Join(cn.Cfg.Data, filepath.FromSlash(f.Rel)) == file {
				return true
			}
		}
		return false
	}
	if !left() {
		t.Fatalf("%s isn't uncommitted before", file)
	}
	cn.CommitLeftTaskFiles()
	if !left() {
		t.Error("the file of the part still to land committed")
	}
	if err := os.WriteFile(cn.StatePath("sequences", open[0].ID, "intent.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Asked itself: the store refuses every landing then too (openLosses).
	if rels, err := cn.openSequenceRels(); err == nil {
		t.Errorf("an open sequence that can't be read names %v, no error", rels)
	}
	cn.CommitLeftTaskFiles()
	if !left() {
		t.Error("the file committed while the open sequence can't be read")
	}
	if err := os.RemoveAll(cn.StatePath("sequences")); err != nil {
		t.Fatal(err)
	}
	cn.CommitLeftTaskFiles()
	if left() {
		t.Error("the file still uncommitted with no sequence open")
	}
}
