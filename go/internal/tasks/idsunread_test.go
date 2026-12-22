package tasks

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/taskmodel"
)

// An id no task has is one deleted for good only where every task could be
// read: while bob's file can't be, it is in neither answer, for anyone; and
// bob is said unread. One found is seen all the same.
func TestAnIdIsntGoneWhileSomeonesTasksCantBeReadOnSQLiteToo(t *testing.T) {
	cn := testTasks(t, nil)
	withUsers(t, cn, "alice", "bob")
	ph := sharedtest.HoldPages(t, cn)
	mine := newTestTask(t, ph, cn, "alice", "Own", true).ID
	bobs := newTestTask(t, ph, cn, "bob", "Bob's", true).ID
	const none = "0a1b2c3d-0000-4000-8000-0000000000e1"
	ids := map[string]bool{mine: true, bobs: true, none: true}
	alice := access.AsUser("alice")
	if seen, gone := cn.TasksOfIDs(alice, ids); seen[mine] == nil || len(seen) != 1 || !gone[none] || len(gone) != 1 {
		t.Fatalf("all read: seen %v, gone %v", seen, gone)
	}
	key, _ := cn.TasksMtimes()
	file := cn.TaskFiles.PathIn(taskmodel.UserOwner("bob"), "own", "tasks.json")
	putFile(t, cn, storeRel(cn, file), []byte("{not tasks"))
	if seen, gone := cn.TasksOfIDs(alice, ids); seen[mine] == nil || len(seen) != 1 || len(gone) != 0 {
		t.Errorf("bob's unread: seen %v, gone %v; want none gone", seen, gone)
	}
	a, unread := cn.TasksMtimes()
	b, _ := cn.TasksMtimes()
	if len(unread) != 1 || unread[0] != taskmodel.UserOwner("bob") || a != b || a == key {
		t.Errorf("unread %v, one key %v, another than before %v", unread, a == b, a != key)
	}
}

// A new task sent with an id that has files, while whose they are can't be
// told (the claims' file is broken), gets the server's id: neither those
// files nor a refusal for good.
func TestANewTaskPastBrokenClaimsOnSQLiteToo(t *testing.T) {
	cn := testTasks(t, nil)
	withUsers(t, cn, "alice", "bob")
	const id = "0a1b2c3d-0000-4000-8000-0000000000e2"
	putFile(t, cn, "main/_tasks/files/"+id+"/a.txt", []byte("x"))
	path := cn.StatePath("unsaved-files.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	data := jsonobj.Obj{}
	data.Set("title", "Water")
	data.Set("id", id)
	made, err := cn.CreateTask(access.AsUser("alice"), data, commitwords.TaskCreated.Say())
	if err != nil || made.ID == id || made.ID == "" {
		t.Errorf("made %v, %v; want under another id", made, err)
	}
}
