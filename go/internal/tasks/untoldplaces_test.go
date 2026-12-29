package tasks

import (
	"errors"
	"os"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// The tasks of untoldPlacesWiki, by where each is.
const (
	untoldInMain    = "0a1b2c3d-0000-4000-8000-0000000000f1"
	untoldInDev     = "0a1b2c3d-0000-4000-8000-0000000000f2"
	untoldInJournal = "0a1b2c3d-0000-4000-8000-0000000000f3"
	untoldOwn       = "0a1b2c3d-0000-4000-8000-0000000000f4"
	untoldOwnClosed = "0a1b2c3d-0000-4000-8000-0000000000f5"
	untoldGone      = "0a1b2c3d-0000-4000-8000-0000000000f6" // no task's
)

// untoldPlacesWiki: a task of alice's in each kind of place she has: the main
// space, dev, her private space journal, and her own, there a closed one too.
func untoldPlacesWiki(t *testing.T) *Tasks {
	t.Helper()
	cn := membersWiki(t)
	accesstest.WriteSpace(t, cn.Access, "~alice/journal", "title = Journal\n")
	put := func(owner access.Owner, id, closedAt string) {
		path := cn.TaskFiles.OpenPath(owner)
		if closedAt != "" {
			path = cn.TaskFiles.ClosedPath(owner)
		}
		storeTasksByHand(t, cn, path, &access.Task{ID: id, Title: id, CreatedAt: "2026-01-01T10:00:00", CreatedBy: "alice", ClosedAt: closedAt})
	}
	put(taskmodel.SharedOwner(), untoldInMain, "")
	put(taskmodel.SpaceOwner("dev"), untoldInDev, "")
	put(taskmodel.PrivateSpaceOwner("alice", "journal"), untoldInJournal, "")
	put(taskmodel.UserOwner("alice"), untoldOwn, "")
	put(taskmodel.UserOwner("alice"), untoldOwnClosed, cn.Timestamp())
	cn.TakeSpacesNow() // the stores are read again with the tasks
	cn.TaskFiles.ForgetParsed()
	return cn
}

// untoldPlacesText: her task files' texts, those of a place left out too.
func untoldPlacesText(t *testing.T, cn *Tasks) string {
	t.Helper()
	out := plaintest.FileText(t, cn.TaskFiles.ClosedPath(taskmodel.UserOwner("alice")))
	for _, o := range []access.Owner{taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev"), taskmodel.PrivateSpaceOwner("alice", "journal"), taskmodel.UserOwner("alice")} {
		out += plaintest.FileText(t, cn.TaskFiles.OpenPath(o))
	}
	return out
}

// While a file that says which places alice has can't be read, no change by a
// task's id answers done, or that there is no such task, for a task of hers in
// the place left out: it is to be tried again, and nothing is written, not
// what else a batch names either. A task she still has is changed beside it,
// also next to one that is closed there.
func TestAChangeByIdInAPlaceLeftOutIsntDone(t *testing.T) {
	alice := access.AsUser("alice")
	change := func(id string) jsonobj.Obj {
		data := jsonobj.Obj{}
		data.Set("id", id)
		data.Set("title", "Changed")
		return data
	}
	changes := map[string]func(cn *Tasks, id string) error{
		"delete":       func(cn *Tasks, id string) error { return cn.DeleteTask(alice, id, "Delete") },
		"batch delete": func(cn *Tasks, id string) error { return cn.DeleteTasks(alice, []string{untoldOwn, id}, "Delete") },
		"batch complete": func(cn *Tasks, id string) error {
			_, err := cn.CompleteTasks(alice, []string{untoldOwn, id}, tasklogic.StatusDone, jsonobj.Obj{}, nil)
			return err
		},
		"batch tag": func(cn *Tasks, id string) error {
			_, _, err := cn.TagTasks(alice, []string{untoldOwn, id}, []string{"x"}, nil, "Tag", nil)
			return err
		},
		"batch update": func(cn *Tasks, id string) error {
			_, _, err := cn.ChangeTasks(alice, []jsonobj.Obj{change(untoldOwn), change(id)}, nil)
			return err
		},
		"update": func(cn *Tasks, id string) error {
			data := jsonobj.Obj{}
			data.Set("title", "Changed")
			_, err := cn.UpdateTask(alice, id, data, "")
			return err
		},
		"reorder": func(cn *Tasks, id string) error {
			return cn.PlaceTasks(alice, []tasksyntax.TaskMove{{ID: id, After: untoldOwn}})
		},
	}
	link := func(name string) func(*testing.T, *Tasks) {
		return func(t *testing.T, cn *Tasks) {
			p := cn.StatePath(people.SpaceFilesDir, name)
			if err := errors.Join(os.RemoveAll(p), os.Symlink("nowhere", p)); err != nil {
				t.Fatal(err)
			}
			cn.TakeSpacesNow()
		}
	}
	broken := func(name string) func(*testing.T, *Tasks) {
		return func(t *testing.T, cn *Tasks) { accesstest.WriteSpace(t, cn.Access, name, "nonsense = 1\n") }
	}
	for name, c := range map[string]struct {
		breaks  func(*testing.T, *Tasks)
		hidden  string // the task in the place left out
		idsTold bool   // which ids are taken can still be told
	}{
		"the spaces' folder a dead link":           {link(""), untoldInDev, false},
		"a made space's file broken":               {broken("dev"), untoldInDev, true},
		"her folder of private spaces a dead link": {link("~alice"), untoldInJournal, false},
		"the main space's file broken":             {broken("main"), untoldInMain, true},
		"one private space's file broken":          {broken("~alice/journal"), untoldInJournal, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cn := untoldPlacesWiki(t)
			c.breaks(t, cn)
			before := untoldPlacesText(t, cn)
			for how, write := range changes {
				if err := write(cn, c.hidden); !errors.Is(err, taskfiles.ErrCorrupt) {
					t.Errorf("%s: %v, want ErrCorrupt", how, err)
				}
			}
			// A copy in a space that isn't hers is answered alike, whether
			// that space has the task or not.
			for _, has := range []bool{false, true} {
				if has {
					storeTasksByHand(t, cn, cn.TaskFiles.OpenPath(taskmodel.UserOwner("bob")), &access.Task{ID: untoldInJournal, Title: "Bob's", CreatedAt: "2026-01-01T10:00:00", CreatedBy: "bob"})
				}
				for how, write := range changes {
					for _, space := range []string{"nowhere", "~/bob/home"} {
						if err := write(cn, untoldInJournal+"@"+space); !errors.Is(err, taskfiles.ErrCorrupt) {
							t.Errorf("%s of the copy in %s, bob has one: %v: %v, want ErrCorrupt", how, space, has, err)
						}
					}
				}
			}
			if untoldPlacesText(t, cn) != before {
				t.Error("a refused change wrote a task file")
			}
			if err := changes["reorder"](cn, untoldOwnClosed); err != nil {
				t.Errorf("a reorder beside a task closed in her own place: %v", err)
			}
			// One that is gone for certain keeps its answer.
			wantOne, wantMany := error(taskfiles.ErrCorrupt), error(taskfiles.ErrCorrupt)
			if c.idsTold {
				wantOne, wantMany = refusal.ErrNotFound, nil
			}
			if err := changes["update"](cn, untoldGone); !errors.Is(err, wantOne) {
				t.Errorf("an update of a task that is gone: %v, want %v", err, wantOne)
			}
			if err := changes["batch tag"](cn, untoldGone); !errors.Is(err, wantMany) {
				t.Errorf("a batch with a task that is gone: %v, want %v", err, wantMany)
			}
			if own := cn.TaskFiles.Find(untoldOwn); own == nil || (len(own.Tags) == 1) != c.idsTold {
				t.Errorf("her own task after that batch: %+v", own)
			}
		})
	}
}

// A task deleted beside a space's file with a bad line comes back by the
// undo: its id is no task's, so it is gone for certain.
func TestADeleteBesideABrokenSpaceFileIsUndone(t *testing.T) {
	t.Parallel()
	alice, cn := access.AsUser("alice"), untoldPlacesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "dev", "nonsense = 1\n")
	was := cn.TaskFiles.Find(untoldOwn)
	if err := cn.DeleteTask(alice, untoldOwn, "Delete"); err != nil {
		t.Fatal(err)
	}
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	tw, err := cn.TaskUndoLocked(alice, []*tasklogic.TaskUndo{{ID: untoldOwn, To: was}})
	if err != nil || len(tw.Returned) != 1 {
		t.Fatalf("the undo: %+v, %v", tw, err)
	}
	if err := cn.TaskFiles.WriteBothLocked(alice, tw.Active, tw.Closed, "Undo"); err != nil {
		t.Errorf("the undo's write: %v", err)
	}
}
