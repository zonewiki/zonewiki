package tasks

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagedisk"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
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
	return openMoveDeletedAt(t, store.StepPart, part, after)
}

// openMoveDeletedAt: openMoveDeleted, after called at the n-th step at.
func openMoveDeletedAt(t *testing.T, at store.Step, n int, after func(cn *Tasks) error) (*Tasks, map[string]string, error) {
	t.Helper()
	storetest.OnDiskOnly(t, "a change across spaces landed part by part")
	cn, ids := partContent(t)
	door := partDoors[slices.IndexFunc(partDoors, func(d partDoor) bool { return d.name == "a list deleted into another space" })]
	landed := 0
	cn.Steps = func(step store.Step, _ store.Landing) error {
		if step == at {
			if landed++; landed == n {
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

// Copies of tasks' files in a space the tasks never came to, as a list's
// delete refused halfway left them once: they are no one's: the task's
// files are its own space's alone, and where a task moves after all its
// copy is kept beside, or once where the bytes are the same.
func TestTheCopiesOfARefusedMoveStayNoOnes(t *testing.T) {
	storetest.OnDiskOnly(t, "files put in a space's folder by hand")
	cn, ids := partContent(t)
	garden := taskmodel.SpaceOwner("garden")
	note := func(title, name string) string {
		return filepath.Join(cn.Cfg.Data, filepath.FromSlash(layouttest.Uploads(layouttest.TaskFiles(place.OwnerFolder(garden), ids[title]), name)))
	}
	for _, title := range partTitles[:4] {
		text := "a note of " + title
		if title == "Sow" {
			text = "the copy" // told from the task's own
		}
		if err := os.MkdirAll(filepath.Dir(note(title, "note.txt")), 0o755); err != nil {
			t.Fatal(err)
		}
		accesstest.ByHandAt(t, cn.Access, note(title, "note.txt"), text)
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
	if got := plaintest.FileText(t, note("Sow", "note-2.txt")); got != "the copy" {
		t.Errorf("the copy with other bytes, kept beside: %q", got)
	}
	if pagedisk.Exists(note("Reap", "note-2.txt")) {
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
	text := plaintest.FileText(t, file) + "\n"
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
	if rels, err := cn.OpenSequenceRels(); err == nil {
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

// A list's delete into another space refused, or cut off, leaves the list
// among the lists for as long as its tasks name it: refused as a file of
// the space they go to changed since, trying again deletes it; stopped
// after a part, the start finishes it.
func TestARefusedDeleteOfAListCanBeTriedAgain(t *testing.T) {
	alice := access.AsUser("alice")
	listed := func(cn *Tasks) bool {
		_, ok := cn.TaskLists(alice)["board"]
		return ok
	}
	gone := func(t *testing.T, cn *Tasks, ids map[string]string) {
		t.Helper()
		if listed(cn) {
			t.Error("the list deleted is among the lists")
		}
		open := openByID(cn, "alice")
		if x := open[ids["Sow"]]; x == nil || x.List != "beds" || x.Owner != taskmodel.SpaceOwner("garden") {
			t.Errorf("Sow is %+v, want it in garden's beds", x)
		}
		d := lookAtTasks(t, cn)
		for _, title := range partTitles[:4] {
			if held := d.tasks[ids[title]]; len(held) != 1 || held[0].owner != taskmodel.SpaceOwner("garden") || held[0].task.List != "beds" {
				t.Errorf("%s is held by %+v, want garden's beds", title, held)
			}
		}
	}
	again := func(t *testing.T, cn *Tasks) {
		t.Helper()
		cn.WithPagesLocked(func(ph shared.PagesHeld) {
			_, err := cn.DeleteListOp(ph, alice, "board", "garden/beds", false, "", "")
			if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
				_, err = cn.DeleteListOp(ph, alice, "board", "garden/beds", false, ask.Digest(), "")
			}
			if err != nil {
				t.Errorf("tried again: %v", err)
			}
		})
	}
	edit := func(rel func(cn *Tasks) string) func(cn *Tasks) error {
		return func(cn *Tasks) error {
			path := rel(cn)
			return os.WriteFile(path, []byte(plaintest.FileText(t, path)+"\n"), 0o644)
		}
	}
	gains := func(cn *Tasks) string {
		return cn.TaskFiles.PathIn(taskmodel.SpaceOwner("garden"), "beds", "tasks.json")
	}
	for name, c := range map[string]struct {
		step    store.Step
		refused bool // else made: the change comes too late to matter
	}{
		"before the first part": {store.StepIntent, true},
		"after the first part":  {store.StepPart, false},
	} {
		t.Run("the file they go to changed "+name, func(t *testing.T) {
			cn, ids, err := openMoveDeletedAt(t, c.step, 1, edit(gains))
			if (err != nil) != c.refused || listed(cn) != c.refused {
				t.Errorf("answered %v, the list among the lists: %v", err, listed(cn))
			}
			if c.refused {
				if sow := openByID(cn, "alice")[ids["Sow"]]; sow == nil || sow.List != "board" || !sow.Owner.Shared() {
					t.Errorf("refused, Sow is %+v, want it in board as before", sow)
				}
				again(t, cn)
			}
			gone(t, cn, ids)
		})
	}
	// The registry itself changed by hand while the first part landed: the
	// tasks are in garden, once, and the list is there still, so the delete
	// isn't said to be made. The old copies are an admin's to settle, as any
	// move's whose old part was left.
	t.Run("the registry changed after the first part", func(t *testing.T) {
		cn, ids, err := openMoveDeleted(t, 1, edit(func(cn *Tasks) string { return cn.TaskFiles.ListsPath(taskmodel.SharedOwner()) }))
		if err == nil || !listed(cn) {
			t.Errorf("answered %v, the list among the lists: %v", err, listed(cn))
		}
		if sow := openByID(cn, "alice")[ids["Sow"]]; sow == nil || sow.List != "beds" || sow.Owner != taskmodel.SpaceOwner("garden") {
			t.Errorf("Sow is %+v, want it in garden's beds", sow)
		}
	})
	// The registry's part failed otherwise (a full disk): not made, the words
	// say what is, a second try before the start is refused, and the start
	// takes the list away.
	t.Run("the registry's part failed", func(t *testing.T) {
		cn, ids, err := openMoveDeletedAt(t, store.StepLand, 1, func(*Tasks) error { return errors.New("no space left on device") })
		if err == nil || !strings.HasPrefix(err.Error(), "Its tasks are in the list they go to, but the list itself is still there") || pagefiles.WrittenAnyway(err) || !listed(cn) {
			t.Errorf("answered %v, the list among the lists: %v", err, listed(cn))
		}
		if sow := openByID(cn, "alice")[ids["Sow"]]; sow == nil || sow.List != "beds" || sow.Owner != taskmodel.SpaceOwner("garden") {
			t.Errorf("Sow is %+v, want it in garden's beds", sow)
		}
		cn.WithPagesLocked(func(ph shared.PagesHeld) {
			if _, err := cn.DeleteListOp(ph, alice, "board", "garden/beds", false, "", ""); err == nil {
				t.Error("deleted again before the start")
			}
		})
		if err := cn.FinishSequences(t.Context()); err != nil {
			t.Fatal(err)
		}
		gone(t, cn, ids)
	})
	for part := 1; part <= 4; part++ {
		t.Run("stopped after part "+strconv.Itoa(part), func(t *testing.T) {
			cn, ids, err := openMoveDeleted(t, part, func(*Tasks) error { return errPartStopped })
			if err != nil {
				if open := openByID(cn, "alice"); open[ids["Sow"]] == nil || open[ids["Sow"]].List == "board" && !listed(cn) {
					t.Errorf("stopped: Sow is %+v, its list there: %v", open[ids["Sow"]], listed(cn))
				}
				if err := cn.FinishSequences(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			gone(t, cn, ids)
		})
	}
}
