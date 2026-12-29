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
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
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
			f, err := cn.OpenUpload(place.PlaceOfTask(ids[title], cn.TaskFiles.Find(ids[title]).Owner), "note.txt")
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

// The task files a killed move left uncommitted are committed by the start as
// any other, the new copy and the old one edited by hand, each in its own
// store, in words that name neither a title nor the other space.
func TestCommitLeftTaskFilesCommitsAKilledMovesCopies(t *testing.T) {
	tk := listMove4g2Tasks(t)
	task := listMove4g2Stopped(t, sharedtest.HoldPages(t, tk), tk)
	listMove4g2Git(t, tk, "dev", "reset", "-q", "HEAD~1") // as killed before dev's commit
	old := filepath.Join(tk.Cfg.Data, "main", "_tasks", "lists", "board", "tasks.json")
	if err := os.WriteFile(old, []byte(strings.Replace(plaintest.FileText(t, old), `"Own"`, `"By hand"`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"main", "dev"} {
		if listMove4g2Git(t, tk, key, "status", "--porcelain", "-uall", "_tasks") == "" {
			t.Fatalf("%s: nothing uncommitted before", key)
		}
	}
	partStart(t, tk)
	for key, title := range map[string]string{"main": "By hand", "dev": "Own"} {
		if left := listMove4g2Git(t, tk, key, "status", "--porcelain", "-uall", "_tasks"); left != "" {
			t.Errorf("%s: uncommitted still: %s", key, left)
		}
		if text := listMove4g2Git(t, tk, key, "show", "HEAD:_tasks/lists/board/tasks.json"); !strings.Contains(text, task.ID) || !strings.Contains(text, title) {
			t.Errorf("%s: committed %s, want the task titled %q", key, text, title)
		}
		if said := listMove4g2Git(t, tk, key, "log", "-1", "--format=%an%n%B"); !strings.HasPrefix(said, "Zonewiki\nSave tasks not committed before") || strings.Contains(said, title) || strings.Contains(said, "dev") || strings.Contains(said, "main") {
			t.Errorf("%s: the commit says %q", key, said)
		}
	}
}

// A list's delete into another space refused, or cut off, leaves the list
// among the lists for as long as its tasks name it: refused as a file of
// the space they go to changed since, trying again deletes it; that file
// changed after the first part, every task stays in both; killed
// after a part, every task is in one of them at least, and a start changes
// nothing.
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
	t.Run("the file they go to changed before the first part", func(t *testing.T) {
		cn, ids, err := openMoveDeletedAt(t, store.StepIntent, 1, edit(gains))
		if err == nil || !listed(cn) {
			t.Errorf("answered %v, the list among the lists: %v", err, listed(cn))
		}
		if sow := openByID(cn, "alice")[ids["Sow"]]; sow == nil || sow.List != "board" || !sow.Owner.Shared() {
			t.Errorf("refused, Sow is %+v, want it in board as before", sow)
		}
		again(t, cn)
		gone(t, cn, ids)
	})
	t.Run("the file they go to changed after the first part", func(t *testing.T) {
		cn, ids, err := openMoveDeleted(t, 1, edit(gains))
		if !errors.Is(err, taskfiles.ErrListPartly) {
			t.Errorf("answered %v, want %v", err, taskfiles.ErrListPartly)
		}
		partStart(t, cn)
		d := lookAtTasks(t, cn)
		for _, title := range partTitles[:4] {
			if held := d.tasks[ids[title]]; len(held) != 2 {
				t.Errorf("%s is held by %+v, want garden and the old list", title, held)
			}
		}
		if !listed(cn) {
			t.Error("the list isn't among the lists")
		}
	})
	for part := 1; part <= 4; part++ {
		t.Run("stopped after part "+strconv.Itoa(part), func(t *testing.T) {
			cn, ids, err := openMoveDeleted(t, part, func(*Tasks) error { return errPartStopped })
			if err == nil { // it has fewer parts
				gone(t, cn, ids)
				return
			}
			for _, when := range []string{"stopped", "after the start"} {
				d := lookAtTasks(t, cn)
				for _, title := range partTitles[:4] {
					held := d.tasks[ids[title]]
					if len(held) == 0 {
						t.Errorf("%s: %s is nowhere", when, title)
					}
					for _, h := range held {
						if h.task.List == "board" && !listed(cn) {
							t.Errorf("%s: %s is on board, which isn't among the lists", when, title)
						}
					}
				}
				partStart(t, cn)
			}
		})
	}
}
