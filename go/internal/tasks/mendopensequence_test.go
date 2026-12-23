package tasks

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// mendOpenStopped: partContent's wiki, its list board deleted into
// garden's beds and stopped after the stop-th part of that sequence.
func mendOpenStopped(t *testing.T, stop int) (*Tasks, map[string]string) {
	t.Helper()
	cn, ids, err := mendOpenDeleted(t, stop, func(*Tasks) error { return errPartStopped })
	if !errors.Is(err, errPartStopped) {
		t.Fatalf("stopped after part %d, the delete answers %v", stop, err)
	}
	return cn, ids
}

// mendOpenDeleted: partContent's wiki, its list board deleted into
// garden's beds, after called once the part-th part of that sequence
// landed (its error stops it there); what the delete answers.
func mendOpenDeleted(t *testing.T, part int, after func(cn *Tasks) error) (*Tasks, map[string]string, error) {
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

// mendOpenNote: where garden keeps the file of the task id (partContent's).
func mendOpenNote(cn *Tasks, id string) string {
	return filepath.Join(cn.Cfg.Data, filepath.FromSlash(layouttest.Uploads(layouttest.TaskFiles(place.OwnerFolder(taskmodel.SpaceOwner("garden")), id))), "note.txt")
}

// mendOpenLog: what f writes in Zonewiki's log. It swaps os.Stderr, the
// process's: never from a test that runs in parallel.
func mendOpenLog(t *testing.T, f func()) string {
	t.Helper()
	log, err := os.Create(filepath.Join(t.TempDir(), "log"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	was := os.Stderr
	os.Stderr = log
	defer func() { os.Stderr = was }()
	f()
	return fileText(t, log.Name())
}

// A list deleted into another space, its tasks' files with it, stopped
// after any of its parts: a start that can't land the rest leaves the
// files' copies alone (the mend, too, which would find them away from
// their tasks), so the next start that can ends it whole: each task once
// and its files beside it, in the new space alone, nothing left open.
func TestMendLeavesTheFilesOfAnOpenSequence(t *testing.T) {
	t.Parallel()
	if !modetest.FolderModeHolds(t) {
		t.Skip("this process writes past a folder's mode")
	}
	garden := taskmodel.SpaceOwner("garden")
	for stop := 1; stop <= 4; stop++ {
		t.Run("stopped after part "+strconv.Itoa(stop), func(t *testing.T) {
			t.Parallel()
			cn, ids := mendOpenStopped(t, stop)
			beds := filepath.Dir(cn.TaskFiles.PathIn(garden, "beds", "tasks.json"))
			if err := os.Chmod(beds, 0o555); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(beds, 0o755) })
			_ = cn.FinishSequences(t.Context()) // logged and left open where the gain can't land
			cn.MendTaskFiles()
			if err := os.Chmod(beds, 0o755); err != nil {
				t.Fatal(err)
			}
			for _, title := range partTitles[:4] {
				if got := fileText(t, mendOpenNote(cn, ids[title])); got != "a note of "+title {
					t.Errorf("after the start that couldn't, garden's file of %s: %q", title, got)
				}
			}
			if open, err := cn.OpenSequences(); err != nil || (len(open) == 1) != (stop < 3) {
				t.Errorf("after the start that couldn't, open: %+v %v", open, err)
			}
			if err := cn.FinishSequences(t.Context()); err != nil {
				t.Fatal(err)
			}
			cn.MendTaskFiles()
			d := lookAtTasks(t, cn)
			for _, title := range partTitles[:4] {
				id := ids[title]
				if len(d.tasks[id]) != 1 || !d.in(id, garden) {
					t.Errorf("%s is held by %+v, want garden once", title, d.tasks[id])
				}
				if got := fileText(t, mendOpenNote(cn, id)); got != "a note of "+title || !slices.Equal(d.files[id], []access.Owner{garden}) {
					t.Errorf("the files of %s are in %v (%q), want garden alone", title, d.files[id], got)
				}
			}
			if open, err := cn.OpenSequences(); err != nil || len(open) != 0 {
				t.Errorf("left open: %+v %v", open, err)
			}
		})
	}
}

// Where an open sequence can't be read, a start takes no task's file
// anywhere, and says so in the log: the copies on both sides stay.
func TestMendTakesNothingWhereAnOpenSequenceIsUnread(t *testing.T) {
	cn, ids := mendOpenStopped(t, 1)
	open, err := cn.OpenSequences()
	if err != nil || len(open) != 1 {
		t.Fatalf("open: %+v %v", open, err)
	}
	if err := os.WriteFile(cn.StatePath("sequences", open[0].ID, "intent.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if said := mendOpenLog(t, cn.MendTaskFiles); !strings.Contains(said, "still open can't be read: the open sequence "+open[0].ID+" can't be read") {
		t.Errorf("the log says %q", said)
	}
	d := lookAtTasks(t, cn)
	for _, title := range partTitles[:4] {
		if n := len(d.files[ids[title]]); n != 2 {
			t.Errorf("the files of %s are in %v, want both spaces", title, d.files[ids[title]])
		}
	}
}

// Deleting the list is refused as garden's task file changed once the
// files' copies landed: the tasks stay, and the copies too while the
// change is open; once an admin closed it a start takes them out of
// garden's folder.
func TestMendTakesTheCopiesOfARefusedMoveOnceItIsClosed(t *testing.T) {
	cn, ids, err := mendOpenDeleted(t, 1, func(cn *Tasks) error {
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
	for _, c := range []struct {
		when string
		want int
	}{{"open", 2}, {"closed", 1}} {
		if c.when == "closed" {
			if err := os.RemoveAll(cn.StatePath("sequences", open[0].ID)); err != nil {
				t.Fatal(err)
			}
		}
		if err := cn.FinishSequences(t.Context()); err != nil && c.when == "closed" {
			t.Fatal(err)
		}
		cn.MendTaskFiles()
		d := lookAtTasks(t, cn)
		for _, title := range partTitles[:4] {
			id, main := ids[title], taskmodel.SharedOwner()
			if len(d.tasks[id]) != 1 || !d.in(id, main) || len(d.files[id]) != c.want || !slices.Contains(d.files[id], main) {
				t.Errorf("the change %s: %s held by %+v, its files in %v", c.when, title, d.tasks[id], d.files[id])
			}
		}
	}
}

// A file an open sequence names stays, whichever end of the mend's move it
// is: the one that would go, and the one at the name it would take. One it
// doesn't name goes.
func TestMendMovesNeitherEndAnOpenSequenceNames(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	from, to := "main/_tasks/files/t1/_assets/a.txt", "main/_tasks/files/t2/_assets/a.txt"
	for name, c := range map[string]struct {
		open map[string]bool
		goes bool
	}{"neither": {nil, true}, "the file": {map[string]bool{from: true}, false}, "the name it takes": {map[string]bool{to: true}, false}} {
		m := taskFilesMend{files: cn.FileStore(), layout: cn.Layout(), storeOf: cn.StoreOf, open: c.open, taken: map[string]bool{}}
		if went := m.addOne(storage.Entry{Rel: from}, to); went != c.goes || (len(m.writes) == 1) != c.goes {
			t.Errorf("%s open: goes %v, writes %+v; want %v", name, went, m.writes, c.goes)
		}
	}
}

// A task file of an open sequence's part not in place, uncommitted at a
// start (its landing failed there again): CommitLeftTaskFiles leaves it
// so, as committed alone it would be half of the change; once the intent
// is gone it commits it, as any other.
func TestCommitLeftTaskFilesLeavesAnOpenSequencesFile(t *testing.T) {
	cn, _ := mendOpenStopped(t, 1)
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
	if err := os.RemoveAll(cn.StatePath("sequences")); err != nil {
		t.Fatal(err)
	}
	cn.CommitLeftTaskFiles()
	if left() {
		t.Error("the file still uncommitted with no sequence open")
	}
}
