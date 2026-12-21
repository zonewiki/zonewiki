package spaces

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/refusal"

	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// spacesPutTestFile: the wiki's putTestFile for spaces' tests, a copy of
// it (the wiki's viewback_test.go holds the original, which the wiki's
// tests call).
func spacesPutTestFile(t *testing.T, wk *spacesTestWiki, rel, text string) {
	t.Helper()
	spacesByHand(t, wk, rel, text)
}

const oneTaskJSON = `[{"id":"t1","title":"Water","created_at":"2026-01-01T00:00:00Z"}]`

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
		{"unreadable registry", layouttest.ListsFile(layouttest.Space("garden")), map[string]string{
			layouttest.ListsFile(layouttest.Space("garden")):      "{not json",
			layouttest.TasksFile(layouttest.Space("garden"), "x"): oneTaskJSON,
		}},
		{"unreadable tasks in no list", "garden/_tasks/ can't be read", map[string]string{layouttest.TasksFile(layouttest.Space("garden")): "{not json"}},
	} {
		wk := spacesOpsWiki(t)
		for rel, text := range c.files {
			spacesPutTestFile(t, wk, rel, text)
		}
		if _, err := spacesEndIt(t, wk, access.AsUser("alice"), "garden", SpacePagesDelete, "", ""); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
		for rel := range c.files {
			if !spacesExists(t, wk, filepath.Join(wk.Cfg.Data, rel)) {
				t.Errorf("%s: %s removed", c.name, rel)
			}
		}
		if sp, _ := wk.Space("garden"); sp.Ended || !spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Space("garden", "beds.md"))) {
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
	wk := spacesGitOpsWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	alice, garden := access.AsUser("alice"), taskmodel.SpaceOwner("garden")
	if _, err := wk.CreateListOp(ph, alice, "chores", false, false, "garden", ""); err != nil {
		t.Fatal(err)
	}
	head := storetest.HeadSHA(t, wk.Store, "garden")
	wk.TaskFiles.Lock()
	err := wk.MoveListTo(ph, alice, tasksyntax.ListInfo{Name: "chores", Owner: garden}, taskmodel.SpaceOwner("nowhere"), "Move", "", nil, nil)
	wk.TaskFiles.Unlock()
	if ref, ok := refusal.RefusalOf(err); !ok || ref.Kind != refusal.RefusedConflict {
		t.Errorf("moved: %v", err)
	}
	if reg, err := wk.TaskFiles.ReadListsStrict(garden); err != nil || reg.Find("chores") == nil {
		t.Errorf("the list left its registry: %v", err)
	}
	if storetest.HeadSHA(t, wk.Store, "garden") != head {
		t.Error("committed")
	}
}

// An end never follows a link: a space's folder, or its task folder, that
// is a link (made on the host; Zonewiki writes none) refuses it with
// nothing changed, as a folder that can't be read does (the delete used
// to empty the folder linked to, whose files are in no history); a linked
// folder among its pages is removed as a link, what it leads to kept.
func TestAnEndNeverFollowsALink(t *testing.T) {
	spacesOnDiskOnly(t, "a link in the wiki's folder")
	t.Parallel()
	for _, c := range []struct {
		name, link, want string
	}{
		{"linked space folder", layouttest.Space("garden"), "garden/ can't be read"},
		{"linked task folder", layouttest.Tasks(layouttest.Space("garden")), "garden/_tasks/ can't be read"},
		{"linked folder among its pages", layouttest.Space("garden", "sub"), ""},
	} {
		wk := spacesOpsWiki(t)
		outside := t.TempDir()
		mustDo(t, os.WriteFile(filepath.Join(outside, "kept.md"), []byte("# Kept\n"), 0o644))
		at := filepath.Join(wk.Cfg.Data, c.link)
		if c.link == layouttest.Space("garden") {
			entries, err := os.ReadDir(at) // its pages, task folder and repository go with it
			mustDo(t, err)
			for _, e := range entries {
				mustDo(t, os.Rename(filepath.Join(at, e.Name()), filepath.Join(outside, e.Name())))
			}
			mustDo(t, os.Remove(at))
		}
		mustDo(t, os.Symlink(outside, at))
		_, err := spacesEndIt(t, wk, access.AsUser("alice"), "garden", SpacePagesDelete, "", "")
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: %v", c.name, err)
		}
		if !spacesExists(t, wk, filepath.Join(outside, "kept.md")) {
			t.Errorf("%s: the file linked to is gone", c.name)
		}
		if sp, _ := wk.Space("garden"); c.want != "" && sp.Ended {
			t.Errorf("%s: ended", c.name)
		}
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
			wk := spacesOpsWiki(t)
			alice := access.AsUser("alice")
			if c.list {
				wk.WithPagesLocked(func(ph shared.PagesHeld) {
					if _, err := wk.CreateListOp(ph, alice, "chores", false, false, "garden", ""); err != nil {
						t.Fatal(err)
					}
				})
				wk.WithPagesLocked(func(ph shared.PagesHeld) {
					spacesNewTestTask(ph, t, wk, "alice", "Rake", false, "list", "garden/chores")
				})
			}
			spacesPutTestFile(t, wk, layouttest.TasksFile(layouttest.Space("garden")), c.tasks)
			if spacesOpenByID(wk, "alice")["t1"] == nil {
				t.Fatal("alice doesn't see the open space's task")
			}
			for who, want := range map[string]string{"alice": c.said, "dana": c.counted} {
				var err error
				wk.WithPagesLocked(func(ph shared.PagesHeld) {
					_, err = wk.EndSpaceOp(ph, access.AsUser(who), "garden", SpacePagesDelete, "", "", "", false)
				})
				if !strings.Contains(fmt.Sprint(err), want) {
					t.Errorf("%s is asked %v", who, err)
				}
			}
			if _, err := spacesEndIt(t, wk, alice, "garden", SpacePagesDelete, "", ""); err != nil {
				t.Fatal(err)
			}
			if got, _ := spacesReadFile(t, wk, filepath.Join(wk.Cfg.Data, layouttest.TasksFile(layouttest.Space("garden")))); string(got) != c.tasks {
				t.Errorf("the end changed the tasks in no list: %s", got)
			}
			if spacesOpenByID(wk, "alice")["t1"] != nil {
				t.Error("alice sees the ended space's task")
			}
			if a, err := wk.restoreAsk(alice, mustSpace(t, wk, "garden")); err != nil || !strings.Contains(a.String(), c.back) {
				t.Errorf("restore asks %q, %v", a, err)
			}
			if err := wk.RestoreSpaceOp(alice, "garden", spacesRestoreSpaceYes(wk, alice, "garden")); err != nil {
				t.Fatal(err)
			}
			if spacesOpenByID(wk, "alice")["t1"] == nil {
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
	wk := spacesOpsWiki(t)
	alice := access.AsUser("alice")
	spacesPutTestFile(t, wk, layouttest.TasksFile(layouttest.Space("garden")), oneTaskJSON)
	if _, err := spacesEndIt(t, wk, alice, "garden", SpacePagesDelete, "", ""); err != nil {
		t.Fatal(err)
	}
	spacesPutTestFile(t, wk, layouttest.TasksFile(layouttest.Space("garden")), "{not json")
	if yes := spacesRestoreSpaceYes(wk, alice, "garden"); yes != "" {
		t.Errorf("a yes to restore: %q", yes)
	}
	if err := wk.RestoreSpaceOp(alice, "garden", ""); err == nil || !strings.Contains(err.Error(), "garden/_tasks/ can't be read") {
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
	wk := spacesOpsWiki(t)
	spacesPutTestFile(t, wk, layouttest.TasksFile(layouttest.Space("garden")), oneTaskJSON)
	path, unlock, err := wk.LockSpaceFile("garden")
	if err != nil {
		t.Fatal(err)
	}
	mk := makePrivate{space: mustSpace(t, wk, "garden"), from: layouttest.Space("garden"), to: "Garden"}
	var left error
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		left, err = wk.endEmptyMadePrivate(ph, access.AsUser("alice"), mk, path, nil)
	})
	unlock()
	if left == nil || err != nil || !strings.Contains(left.Error(), "still holds 1 task") {
		t.Errorf("left %v, err %v", left, err)
	}
	if mustSpace(t, wk, "garden").Ended || !spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.TasksFile(layouttest.Space("garden")))) {
		t.Error("ended, or its task gone")
	}
}

// A private space's Remove, and Share's "lists left", count its tasks in
// no list beside its lists; one task in no list alone closes, singular.
func TestAPrivateSpacesTasksInNoListAreCountedBesideItsLists(t *testing.T) {
	t.Parallel()
	wk := spacesSpacesWiki(t)
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		journalWithLists(t, ph, wk)
	})
	alice := access.AsUser("alice")
	spacesWriteTasks(t, wk, journalOwner,
		&access.Task{ID: "j1", Title: "milk", List: "errands", Owner: journalOwner},
		&access.Task{ID: "j2", Title: "bread", List: "errands", Owner: journalOwner},
		&access.Task{ID: "j3", Title: "a book", List: "reading", Owner: journalOwner},
		&access.Task{ID: "j5", Title: "loose", Owner: journalOwner})
	const both = "task lists #errands, #reading and 1 task in no list (4 open tasks)"
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.RemovePrivateSpaceOp(ph, alice, "journal", ""); err == nil || !strings.Contains(err.Error(), "Its "+both+" close with it") {
			t.Errorf("Remove asks %v", err)
		}
	})
	if err := wk.shareEnd(alice, "journal", people.Space{Name: "garden", Title: "The garden"}, nil); err == nil || !strings.Contains(err.Error(), "still holds "+both) {
		t.Errorf("Share's lists left: %v", err)
	}
	wk = spacesSpacesWiki(t)
	spacesWriteSpace(t, wk, "~alice/journal", "title = Journal\n")
	spacesWriteTasks(t, wk, journalOwner, &access.Task{ID: "j5", Title: "loose", Owner: journalOwner})
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.RemovePrivateSpaceOp(ph, alice, "journal", ""); err == nil || !strings.Contains(err.Error(), "Its 1 task in no list (1 open task) closes with it: no one sees it") {
			t.Errorf("Remove of one task asks %v", err)
		}
	})
}
