package tasks

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
)

// A task, several tasks, a list and a deleted list's tasks bound for garden,
// whose git ignores a task file of theirs, are refused, nothing written; the
// file is named, as alice sees garden.
func TestAMoveOfTasksNamesTheIgnoredFile(t *testing.T) {
	storetest.OnDiskOnly(t, "a .gitignore of one space's")
	alice := access.AsUser("alice")
	to := func(more, yes string) jsonobj.Obj {
		return changeTaskData(`{` + more + `"list": "garden/beds", "confirm": "` + yes + `"}`)
	}
	for name, move := range map[string]func(cn *Tasks, a, b string) error{
		"a task": func(cn *Tasks, a, _ string) error {
			_, err := cn.UpdateTask(alice, a, to("", ""), "")
			if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
				_, err = cn.UpdateTask(alice, a, to("", ask.Yes()), "")
			}
			return err
		},
		"several tasks": func(cn *Tasks, a, b string) error {
			var changes []jsonobj.Obj
			for _, id := range []string{a, b} {
				_, err := cn.UpdateTask(alice, id, to("", ""), "")
				ask := (*shared.AskError)(nil)
				if !errors.As(err, &ask) {
					return err
				}
				changes = append(changes, to(`"id": "`+id+`", `, ask.Yes()))
			}
			_, _, err := cn.ChangeTasks(alice, changes, tasklogic.Undos{})
			return err
		},
		"a list": func(cn *Tasks, _, _ string) (err error) {
			cn.WithPagesLocked(func(ph shared.PagesHeld) {
				_, err = cn.SetListPlaceOp(ph, alice, "board", "garden", "", "")
				if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
					_, err = cn.SetListPlaceOp(ph, alice, "board", "garden", ask.Digest(), "")
				}
			})
			return err
		},
		"a list's delete": func(cn *Tasks, _, _ string) error { return partDeleteAgain(cn, "board", "garden/beds") },
	} {
		t.Run(name, func(t *testing.T) {
			cn, ids := taskMoveWiki(t), []string{}
			storetest.GitOn(t, cn.Store)
			cn.WithPagesLocked(func(ph shared.PagesHeld) {
				for _, title := range []string{"Sow", "Weed"} {
					ids = append(ids, newTestTask(t, ph, cn, "alice", title, false, "list", "board").ID)
				}
			})
			if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "garden", ".gitignore"), []byte("tasks.json\n"), 0o666); err != nil {
				t.Fatal(err)
			}
			err := move(cn, ids[0], ids[1])
			if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedConflict || !strings.Contains(err.Error(), "a .gitignore names “garden/_tasks/lists/") {
				t.Errorf("answers %v, want a refusal that names garden's file", err)
			}
			tasks := openByID(cn, "alice")
			for _, id := range ids {
				if x := tasks[id]; x == nil || x.Owner != taskmodel.SharedOwner() || x.List != "board" {
					t.Errorf("%s is no longer on board: %+v", id, x)
				}
			}
			partListed(t, cn, "refused", "board", "garden/beds")
			if cn.TaskFiles.ReadLists(taskmodel.SpaceOwner("garden")).Find("board") != nil {
				t.Error("garden has the list board")
			}
		})
	}
}

// A task bound for a list of garden's whose task file git was told not to look
// at is refused, the file named, and stays where it was.
func TestAMoveOfATaskNamesTheMarkedFile(t *testing.T) {
	storetest.OnDiskOnly(t, "a mark in git's index")
	const rel = "_tasks/lists/beds/tasks.json"
	alice, cn, id := access.AsUser("alice"), taskMoveWiki(t), ""
	storetest.GitOn(t, cn.Store)
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		newTestTask(t, ph, cn, "alice", "Dig", false, "list", "garden/beds")
		id = newTestTask(t, ph, cn, "alice", "Sow", false, "list", "board").ID
	})
	if r := storetest.GitIn(t, cn.Store, "garden", "update-index", "--assume-unchanged", rel); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	_, err := cn.UpdateTask(alice, id, changeTaskData(`{"list": "garden/beds"}`), "")
	if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
		_, err = cn.UpdateTask(alice, id, changeTaskData(`{"list": "garden/beds", "confirm": "`+ask.Yes()+`"}`), "")
	}
	if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedConflict || !strings.Contains(err.Error(), "git was told not to look at “garden/"+rel+"”") {
		t.Errorf("answers %v, want a refusal that names garden's file", err)
	}
	if x := openByID(cn, "alice")[id]; x == nil || x.Owner != taskmodel.SharedOwner() || x.List != "board" {
		t.Errorf("it is no longer on board: %+v", x)
	}
}

// A list's rename takes its task file to the folder of its new name, so one
// git was told not to look at refuses it, named, nothing written.
func TestAListsRenameNamesTheMarkedFile(t *testing.T) {
	storetest.OnDiskOnly(t, "a mark in git's index")
	const rel = "_tasks/lists/board/tasks.json"
	cn := taskMoveWiki(t)
	storetest.GitOn(t, cn.Store)
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		newTestTask(t, ph, cn, "alice", "Sow", false, "list", "board")
		if r := storetest.GitIn(t, cn.Store, "main", "update-index", "--assume-unchanged", rel); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
		_, err := cn.RenameListOp(ph, access.AsUser("alice"), "board", "plank", "")
		if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedConflict || !strings.Contains(err.Error(), "git was told not to look at “main/"+rel+"”") {
			t.Errorf("answers %v, want a refusal that names main's file", err)
		}
	})
	partListed(t, cn, "refused", "board")
	if _, err := os.Stat(filepath.Join(cn.Cfg.Data, "main", filepath.FromSlash(rel))); err != nil {
		t.Error(err)
	}
}
