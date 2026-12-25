package tasks

import (
	"os"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/people"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/taskmodel"
)

// A new task never gets the id of a closed private space's task: one read
// there refuses it as any task's does; while the space's tasks can't be
// read, the task is made under an id of the server's own, unless its
// uploader claimed the id while every task was read.
func TestANewTaskTakesNoClosedSpacesTasksId(t *testing.T) {
	cn := membersWiki(t)
	const shut, free, draft = "0a1b2c3d-0000-4000-8000-0000000000e1", "0a1b2c3d-0000-4000-8000-0000000000e2", "0a1b2c3d-0000-4000-8000-0000000000e3"
	path := cn.TaskFiles.OpenPath(taskmodel.PrivateSpaceOwner("bob", "journal"))
	accesstest.ByHandAt(t, cn.Access, path, `[{"id":"`+shut+`","title":"Water","created_at":"2026-01-01T00:00:00Z"}]`)
	accesstest.WriteSpace(t, cn.Access, "~bob/journal", "title = Journal\nended = yes\n") // after its tasks: the stores are read again with it
	cn.TaskFiles.ForgetParsed()
	alice, ph := access.AsUser("alice"), sharedtest.HoldPages(t, cn)
	list := ownList(t, ph, cn, "alice")
	made := func(id string) (string, error) {
		t.Helper()
		data := jsonobj.Obj{}
		data.Set("title", "New")
		data.Set("list", list)
		data.Set("id", id)
		task, err := cn.CreateTask(alice, data, commitwords.TaskCreated.Say())
		if err != nil {
			return "", err
		}
		return task.ID, nil
	}
	if cn.ClaimUnsaved(alice, shut) {
		t.Error("a file for a new task claims the id of a closed space's task")
	}
	if !cn.ClaimUnsaved(alice, draft) {
		t.Fatal("no claim of a free id")
	}
	if id, err := made(shut); err == nil {
		t.Errorf("the id of a closed space's task: made as %s", id)
	}
	garden := cn.StatePath(people.SpaceFilesDir, "garden")
	if err := os.MkdirAll(garden, 0o700); err != nil { // a made space's file that is a folder: its tasks can't be told either
		t.Fatal(err)
	}
	cn.TakeSpacesNow()
	if got, err := made(free); err != nil || got == free {
		t.Errorf("while a made space's file can't be told apart: made as %q, %v; want an id of the server's", got, err)
	}
	if err := os.Remove(garden); err != nil {
		t.Fatal(err)
	}
	cn.TakeSpacesNow()
	accesstest.ByHandAt(t, cn.Access, path, "[{")
	cn.TaskFiles.ForgetParsed()
	if cn.ClaimUnsaved(alice, free) {
		t.Error("a file claims an id that may be a closed space's task's")
	}
	for _, id := range []string{shut, free} {
		if got, err := made(id); err != nil || got == id {
			t.Errorf("%s, the closed space's tasks unread: made as %q, %v; want another id", id, got, err)
		}
	}
	if got, err := made(draft); err != nil || got != draft {
		t.Errorf("the claimed id, the closed space's tasks unread: %q, %v", got, err)
	}
}
