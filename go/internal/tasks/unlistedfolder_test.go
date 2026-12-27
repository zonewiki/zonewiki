package tasks

import (
	"context"
	"errors"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// unlistedFolder: a store that can't list the folders of the lists named.
type unlistedFolder struct {
	storage.Files
	list string
}

func (u unlistedFolder) Entries(ctx context.Context, in storage.Scope, see func(storage.Entry) bool) error {
	err := u.Files.Entries(ctx, in, func(e storage.Entry) bool { return strings.Contains(e.Rel, "/lists/"+u.list+"/") || see(e) })
	return errors.Join(err, errors.New("can't list "+u.list))
}

// A delete, of one task or of several, a tagging and a reorder of a task whose
// list's folder can't be listed aren't answered as done: tried again once it
// can be, they are. A task of another list is deleted meanwhile.
func TestADeleteBesideAFailedFolderIsntDoneOnEveryStore(t *testing.T) {
	alice := access.AsUser("alice")
	for name, write := range map[string]func(cn *Tasks, id string) error{
		"a delete": func(cn *Tasks, id string) error { return cn.DeleteTask(alice, id, "Delete") },
		"a delete of two": func(cn *Tasks, id string) error {
			return cn.DeleteTasks(alice, []string{id, "here"}, "Delete")
		},
		"a tagging": func(cn *Tasks, id string) error {
			_, _, err := cn.TagTasks(alice, []string{id, "here"}, []string{"x"}, nil, "Tag", nil)
			return err
		},
		"a reorder": func(cn *Tasks, id string) error {
			_, err := cn.ReorderTasks(alice, []string{id}, tasklogic.OrderPos{At: "top"}, "Reorder")
			return err
		},
		"a reorder by it": func(cn *Tasks, id string) error {
			_, err := cn.ReorderTasks(alice, []string{"here"}, tasklogic.OrderPos{At: "after", Task: id}, "Reorder")
			return err
		},
		"a place in the order after it": func(cn *Tasks, id string) error {
			return cn.PlaceTasks(alice, []tasksyntax.TaskMove{{ID: "here", After: id}})
		},
	} {
		t.Run(name, func(t *testing.T) {
			foldersOnStores(t, func(t *testing.T, cn *Tasks) {
				shared := taskmodel.SharedOwner()
				for list, id := range map[string]string{"board": "here", "beds": "there", "herbs": "other"} {
					storeTasksByHand(t, cn, cn.TaskFiles.PathIn(shared, list, "tasks.json"), &access.Task{ID: id, Title: id, List: list, CreatedAt: "2026-01-01T10:00:00", CreatedBy: "alice"})
				}
				files := cn.TaskFiles.Storage
				cn.TaskFiles.Storage = func() storage.Files { return unlistedFolder{files(), "beds"} }
				if err := write(cn, "there"); !errors.Is(err, taskfiles.ErrCorrupt) {
					t.Errorf("while its folder can't be listed: %v, want ErrCorrupt", err)
				}
				if err := cn.DeleteTask(alice, "other", "Delete"); err != nil || cn.TaskFiles.Find("other") != nil {
					t.Errorf("another list's task: %v", err)
				}
				cn.TaskFiles.Storage = files
				for _, id := range []string{"here", "there"} {
					if x := cn.TaskFiles.Find(id); x == nil || len(x.Tags) > 0 {
						t.Errorf("%s after the refusal: %+v", id, x)
					}
				}
				if err := write(cn, "there"); err != nil {
					t.Errorf("tried again: %v", err)
				}
			})
		})
	}
}
