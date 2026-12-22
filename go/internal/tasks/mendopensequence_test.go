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
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// mendOpenStopped: partContent's wiki, its list board deleted into
// garden's beds and stopped after the stop-th part of that sequence.
func mendOpenStopped(t *testing.T, stop int) (*Tasks, map[string]string) {
	t.Helper()
	storeOnDiskOnly(t, "a change across spaces landed part by part")
	cn, ids := partContent(t)
	door := partDoors[slices.IndexFunc(partDoors, func(d partDoor) bool { return d.name == "a list deleted into another space" })]
	landed := 0
	cn.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			if landed++; landed == stop {
				return errPartStopped
			}
		}
		return nil
	}
	var err error
	cn.WithPagesLocked(func(ph shared.PagesHeld) { err = door.write(t, ph, cn, ids) })
	cn.Steps = nil
	if !errors.Is(err, errPartStopped) {
		t.Fatalf("%d parts landed, the delete answers %v", landed, err)
	}
	return cn, ids
}

// mendOpenNote: where garden keeps the file of the task id (partContent's).
func mendOpenNote(cn *Tasks, id string) string {
	return filepath.Join(cn.Cfg.Data, filepath.FromSlash(layouttest.Uploads(layouttest.TaskFiles(cn.Layout().OwnerFolder(taskmodel.SpaceOwner("garden")), id))), "note.txt")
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
