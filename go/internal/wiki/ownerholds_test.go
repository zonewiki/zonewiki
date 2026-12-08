package wiki

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"

	"zonewiki/internal/taskmodel"
)

// putTestFile writes text to rel in wk's data, for a test.
func putTestFile(t *testing.T, wk *Wiki, rel, text string) {
	t.Helper()
	path := filepath.Join(wk.Cfg.Data, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

const oneTaskJSON = `[{"id":"t1","title":"Water","created_at":"2026-01-01T00:00:00Z"}]`

// What a space's task folder holds is said by a strict read: a list folder
// the registry doesn't name is a list (by its folder's name), a task in no
// list is counted, and a registry that can't be read is an error, never
// "nothing".
func TestOwnerHoldsReadsTheFilesStrictly(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	garden := taskmodel.SpaceOwner("garden")
	if held, err := wk.OwnerHolds(garden); err != nil || held.Any() {
		t.Fatalf("an empty space holds %+v, %v", held, err)
	}
	putTestFile(t, wk, "spaces/garden/_tasks/lists/x/tasks.json", oneTaskJSON)
	held, err := wk.OwnerHolds(garden)
	if err != nil || !slices.Equal(held.lists, []string{"x"}) || held.tasks != 1 {
		t.Errorf("a list folder with no entry: %+v, %v", held, err)
	}
	putTestFile(t, wk, "spaces/garden/_tasks/lists.json", "{not json")
	if _, err := wk.OwnerHolds(garden); err == nil {
		t.Error("an unreadable registry read as an answer")
	}
}

// Whatever in the task folder can't be read, or isn't what Zonewiki
// writes there, is an error naming it (relative to the data folder), not
// "nothing": a registry that is a link leading nowhere or of the wrong
// shape, a link among the list folders, a folder or file it may not read.
func TestOwnerHoldsNamesWhatItCantRead(t *testing.T) {
	t.Parallel()
	const dir = "spaces/garden/_tasks"
	for _, c := range []struct {
		name, want string
		put        func(t *testing.T, root string)
	}{
		{"dangling registry", dir + "/lists.json", func(t *testing.T, root string) {
			mustDo(t, os.Symlink("/nowhere", filepath.Join(root, dir, "lists.json")))
		}},
		{"registry's shape", dir + "/lists.json", func(t *testing.T, root string) {
			mustDo(t, os.WriteFile(filepath.Join(root, dir, "lists.json"), []byte(`{"lists": 5}`), 0o644))
		}},
		{"linked list folder", dir + "/lists/x", func(t *testing.T, root string) {
			mustDo(t, os.MkdirAll(filepath.Join(root, dir, "lists"), 0o755))
			mustDo(t, os.Symlink(t.TempDir(), filepath.Join(root, dir, "lists/x")))
		}},
		{"lists folder", dir + "/lists/", func(t *testing.T, root string) {
			mustDo(t, os.MkdirAll(filepath.Join(root, dir, "lists/x"), 0o755))
			mustDo(t, os.Chmod(filepath.Join(root, dir, "lists"), 0))
		}},
		{"task folder", dir + "/", func(t *testing.T, root string) {
			mustDo(t, os.Chmod(filepath.Join(root, dir), 0))
		}},
	} {
		wk := opsWiki(t)
		mustDo(t, os.MkdirAll(filepath.Join(wk.Cfg.Data, dir), 0o755))
		c.put(t, wk.Cfg.Data)
		if _, err := os.ReadDir(filepath.Join(wk.Cfg.Data, c.want)); strings.HasSuffix(c.want, "/") && err == nil {
			continue // root reading past the mode: run with DAC_OVERRIDE and DAC_READ_SEARCH dropped
		}
		_, err := wk.OwnerHolds(taskmodel.SpaceOwner("garden"))
		if err == nil || !strings.HasPrefix(err.Error(), c.want+" ") {
			t.Errorf("%s: %v", c.name, err)
		}
		os.Chmod(filepath.Join(wk.Cfg.Data, dir), 0o755)
		os.Chmod(filepath.Join(wk.Cfg.Data, dir, "lists"), 0o755)
	}
}

func mustDo(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// End of a space whose registry can't be read is refused, the file named,
// and removes nothing (it used to read as "no lists" and delete the folder
// with every list in it); a file of tasks in no list that can't be read,
// in a space with no list, refuses it as well, never read as "none".
func TestAnEndIsRefusedOnTaskFilesItCantRead(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, want string
		files      map[string]string
	}{
		{"unreadable registry", "spaces/garden/_tasks/lists.json", map[string]string{
			"spaces/garden/_tasks/lists.json":         "{not json",
			"spaces/garden/_tasks/lists/x/tasks.json": oneTaskJSON,
		}},
		{"unreadable tasks in no list", "spaces/garden/_tasks/ can't be read", map[string]string{"spaces/garden/_tasks/tasks.json": "{not json"}},
	} {
		wk := opsWiki(t)
		for rel, text := range c.files {
			putTestFile(t, wk, rel, text)
		}
		if _, err := endIt(t, wk, AsUser("alice"), "garden", SpacePagesDelete, "", ""); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
		for rel := range c.files {
			if !pagefiles.Exists(filepath.Join(wk.Cfg.Data, rel)) {
				t.Errorf("%s: %s removed", c.name, rel)
			}
		}
		if sp, _ := wk.Space("garden"); sp.Ended || !pagefiles.Exists(filepath.Join(wk.Cfg.Data, "spaces/garden/beds.md")) {
			t.Errorf("%s: ended, or its page gone", c.name)
		}
	}
}

// A list's move to a place that isn't one of the mover's (not in Owners)
// is refused before anything is written: its registry still names it and
// nothing is committed (it used to be taken out of its registry, then
// refused at the other's, so it was in none).
func TestAListMovesOnlyBetweenPlacesTheMoverWrites(t *testing.T) {
	t.Parallel()
	wk := gitOpsWiki(t)
	alice, garden := AsUser("alice"), taskmodel.SpaceOwner("garden")
	if _, err := wk.CreateListOp(alice, "chores", false, false, "garden", ""); err != nil {
		t.Fatal(err)
	}
	head := headSHA(t, wk)
	wk.TaskFiles.Lock()
	err := wk.moveListTo(alice, ListInfo{Name: "chores", Owner: garden}, taskmodel.SpaceOwner("nowhere"), "Move", nil, nil)
	wk.TaskFiles.Unlock()
	if ref, ok := refusal.RefusalOf(err); !ok || ref.Kind != refusal.RefusedConflict {
		t.Errorf("moved: %v", err)
	}
	if reg, err := wk.TaskFiles.ReadListsStrict(garden); err != nil || reg.Find("chores") == nil {
		t.Errorf("the list left its registry: %v", err)
	}
	if headSHA(t, wk) != head {
		t.Error("committed")
	}
}

// A start files no task of an ended space, nor of one whose file can't be
// read (whether it is ended isn't known): a hand-written task file there,
// which a start writes again in Zonewiki's format in an open space, is
// left as it is until Restore.
func TestAStartFilesNothingOfAClosedSpace(t *testing.T) {
	t.Parallel()
	const rel = "spaces/garden/_tasks/lists/x/tasks.json"
	for _, c := range []struct {
		name, file string
		filed      bool
	}{
		{"open", "title = The garden\nmembers = alice:owns\n", true},
		{"ended", "title = The garden\nmembers = alice:owns\nended = yes\n", false},
		{"unreadable", "members = alice:owns\n[x\n", false},
	} {
		wk := opsWiki(t)
		putTestFile(t, wk, "spaces/garden/_tasks/lists.json", `{"lists":[{"name":"x"}]}`)
		putTestFile(t, wk, rel, oneTaskJSON)
		writeSpace(t, wk, "garden", c.file)
		wk.TakeSpacesNow()
		_ = os.Remove(wk.TasksCheckedPath())
		wk.SetUpTasks()
		got, _ := os.ReadFile(filepath.Join(wk.Cfg.Data, rel))
		if filed := string(got) != oneTaskJSON; filed != c.filed {
			t.Errorf("%s: filed %v: %s", c.name, filed, got)
		}
	}
}

// An end never follows a link: a space's folder, or its task folder, that
// is a link (made on the host; Zonewiki writes none) refuses it with
// nothing changed, as a folder that can't be read does (the delete used
// to empty the folder linked to, whose files are in no history); a linked
// folder among its pages is removed as a link, what it leads to kept.
func TestAnEndNeverFollowsALink(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, link, want string
	}{
		{"linked space folder", "spaces/garden", "spaces/garden/ can't be read"},
		{"linked task folder", "spaces/garden/_tasks", "spaces/garden/_tasks/ can't be read"},
		{"linked folder among its pages", "spaces/garden/sub", ""},
	} {
		wk := opsWiki(t)
		outside := t.TempDir()
		mustDo(t, os.WriteFile(filepath.Join(outside, "kept.md"), []byte("# Kept\n"), 0o644))
		at := filepath.Join(wk.Cfg.Data, c.link)
		if c.link == "spaces/garden" {
			mustDo(t, os.Rename(filepath.Join(at, "beds.md"), filepath.Join(outside, "beds.md")))
			mustDo(t, os.Remove(at))
		}
		mustDo(t, os.Symlink(outside, at))
		_, err := endIt(t, wk, AsUser("alice"), "garden", SpacePagesDelete, "", "")
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: %v", c.name, err)
		}
		if !pagefiles.Exists(filepath.Join(outside, "kept.md")) {
			t.Errorf("%s: the file linked to is gone", c.name)
		}
		if sp, _ := wk.Space("garden"); c.want != "" && sp.Ended {
			t.Errorf("%s: ended", c.name)
		}
	}
}

// The removal itself refuses a place's folder that is a link, whoever
// calls it: nothing of the folder linked to is deleted.
func TestRemovePlaceFolderNeverReadsThroughALink(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	outside := t.TempDir()
	mustDo(t, os.WriteFile(filepath.Join(outside, "kept.md"), []byte("# Kept\n"), 0o644))
	mustDo(t, os.Symlink(outside, filepath.Join(wk.Cfg.Data, "spaces/linked")))
	if err := wk.RemovePlaceFolder(AsUser("alice"), "spaces/linked", "Remove", true); err == nil {
		t.Error("a linked folder was removed")
	}
	if !pagefiles.Exists(filepath.Join(outside, "kept.md")) {
		t.Error("the file linked to is gone")
	}
}

// A space's tasks in no list close with its end as its lists do, alone or
// beside a list, and so does a task whose list is neither in the registry
// nor in lists/ (a list's move cut off between the registries): the
// question counts them, to an admin outside it too, nobody sees them while
// it is ended, and Restore names them and brings them back.
func TestASpacesTasksInNoListCloseWithItsEndAndComeBackWithRestore(t *testing.T) {
	t.Parallel()
	const gone = `[{"id":"t1","title":"Water","list":"gone","created_at":"2026-01-01T00:00:00Z"}]`
	for _, c := range []struct {
		name, tasks, said, counted, back string
		list                             bool
	}{
		{"no list", oneTaskJSON, "Its 1 task in no list (1 open task) closes with it: no one sees it", "Its 1 task in no list (1 open task) closes", "Its 1 task in no list (1 open task) comes back as it was.", false},
		{"beside a list", oneTaskJSON, "Its task lists #chores and 1 task in no list (2 open tasks) close", "Its task lists (1 task list and 1 task in no list, 2 open tasks) close", "Its task lists #chores and 1 task in no list (2 open tasks) come back", true},
		{"cut-off move", gone, "Its 1 task in no list (1 open task) closes", "Its 1 task in no list (1 open task) closes", "Its 1 task in no list (1 open task) comes back", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			wk := opsWiki(t)
			alice := AsUser("alice")
			if c.list {
				if _, err := wk.CreateListOp(alice, "chores", false, false, "garden", ""); err != nil {
					t.Fatal(err)
				}
				newTestTask(t, wk, "alice", "Rake", false, "list", "garden/chores")
			}
			putTestFile(t, wk, "spaces/garden/_tasks/tasks.json", c.tasks)
			if openByID(wk, "alice")["t1"] == nil {
				t.Fatal("alice doesn't see the open space's task")
			}
			for who, want := range map[string]string{"alice": c.said, "dana": c.counted} {
				wk.PagesMu.Lock()
				_, err := wk.EndSpaceOp(AsUser(who), "garden", SpacePagesDelete, "", "", "", false)
				wk.PagesMu.Unlock()
				if !strings.Contains(fmt.Sprint(err), want) {
					t.Errorf("%s is asked %v", who, err)
				}
			}
			if _, err := endIt(t, wk, alice, "garden", SpacePagesDelete, "", ""); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(filepath.Join(wk.Cfg.Data, "spaces/garden/_tasks/tasks.json")); string(got) != c.tasks {
				t.Errorf("the end changed the tasks in no list: %s", got)
			}
			if openByID(wk, "alice")["t1"] != nil {
				t.Error("alice sees the ended space's task")
			}
			if a, err := wk.restoreAsk(alice, mustSpace(t, wk, "garden")); err != nil || !strings.Contains(a.String(), c.back) {
				t.Errorf("restore asks %q, %v", a, err)
			}
			if err := wk.RestoreSpaceOp(alice, "garden", restoreSpaceYes(wk, alice, "garden")); err != nil {
				t.Fatal(err)
			}
			if openByID(wk, "alice")["t1"] == nil {
				t.Error("the task didn't come back")
			}
		})
	}
}

// Restore of a space whose file of tasks in no list can't be read is
// refused, naming its task folder, and leaves it ended: never read as
// "none".
func TestARestoreIsRefusedOnTaskFilesItCantRead(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	alice := AsUser("alice")
	putTestFile(t, wk, "spaces/garden/_tasks/tasks.json", oneTaskJSON)
	if _, err := endIt(t, wk, alice, "garden", SpacePagesDelete, "", ""); err != nil {
		t.Fatal(err)
	}
	putTestFile(t, wk, "spaces/garden/_tasks/tasks.json", "{not json")
	if yes := restoreSpaceYes(wk, alice, "garden"); yes != "" {
		t.Errorf("a yes to restore: %q", yes)
	}
	if err := wk.RestoreSpaceOp(alice, "garden", ""); err == nil || !strings.Contains(err.Error(), "spaces/garden/_tasks/ can't be read") {
		t.Errorf("restored: %v", err)
	}
	if !mustSpace(t, wk, "garden").Ended {
		t.Error("not ended")
	}
}

// Make private's end refuses a space whose task folder holds a task after
// all when the end counts it (one written in since Make private found it
// empty and let the task lock go): it would be closed for good, never
// restored. Nothing is written: the space isn't ended, the task stays.
func TestAMadePrivateEndRefusesATaskWrittenSinceItsCount(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	putTestFile(t, wk, "spaces/garden/_tasks/tasks.json", oneTaskJSON)
	path, unlock, err := wk.LockSpaceFile("garden")
	if err != nil {
		t.Fatal(err)
	}
	mk := makePrivate{space: mustSpace(t, wk, "garden"), from: "spaces/garden", to: "Garden"}
	wk.PagesMu.Lock()
	left, err := wk.endEmptyMadePrivate(AsUser("alice"), mk, path, nil)
	wk.PagesMu.Unlock()
	unlock()
	if left == nil || err != nil || !strings.Contains(left.Error(), "still holds 1 task") {
		t.Errorf("left %v, err %v", left, err)
	}
	if mustSpace(t, wk, "garden").Ended || !pagefiles.Exists(filepath.Join(wk.Cfg.Data, "spaces/garden/_tasks/tasks.json")) {
		t.Error("ended, or its task gone")
	}
}

// A private space's Remove, and Share's "lists left", count its tasks in
// no list beside its lists; one task in no list alone closes, singular.
func TestAPrivateSpacesTasksInNoListAreCountedBesideItsLists(t *testing.T) {
	t.Parallel()
	wk := spacesWiki(t)
	journalWithLists(t, wk)
	alice := AsUser("alice")
	writeTasks(t, wk, journalOwner,
		&Task{ID: "j1", Title: "milk", List: "errands", Owner: journalOwner},
		&Task{ID: "j2", Title: "bread", List: "errands", Owner: journalOwner},
		&Task{ID: "j3", Title: "a book", List: "reading", Owner: journalOwner},
		&Task{ID: "j5", Title: "loose", Owner: journalOwner})
	const both = "task lists #errands, #reading and 1 task in no list (4 open tasks)"
	if err := wk.RemovePrivateSpaceOp(alice, "journal", ""); err == nil || !strings.Contains(err.Error(), "Its "+both+" close with it") {
		t.Errorf("Remove asks %v", err)
	}
	if err := wk.shareEnd(alice, "journal", Space{Name: "garden", Title: "The garden"}, nil); err == nil || !strings.Contains(err.Error(), "still holds "+both) {
		t.Errorf("Share's lists left: %v", err)
	}
	wk = spacesWiki(t)
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	writeTasks(t, wk, journalOwner, &Task{ID: "j5", Title: "loose", Owner: journalOwner})
	if err := wk.RemovePrivateSpaceOp(alice, "journal", ""); err == nil || !strings.Contains(err.Error(), "Its 1 task in no list (1 open task) closes with it: no one sees it") {
		t.Errorf("Remove of one task asks %v", err)
	}
}
