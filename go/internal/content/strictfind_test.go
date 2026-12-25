package content

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
)

const strictFindID = "0a1b2c3d-0000-4000-8000-00000000eeee"

// strictFindWiki: membersWiki; on the SQLite store, which has no file
// mode, its members on a store whose Open of bob's private task file
// fails (storetest.FailingStore), as strictFindHidden makes it.
func strictFindWiki(t *testing.T) *Content {
	t.Helper()
	if !storetest.KeptWhole() {
		return membersWiki(t)
	}
	cn, fail := x3FailingWiki(t, "", nil)
	accesstest.Groups(t, cn.Access, map[string][]string{"product": {"dev", "design"}, "old": {}}, "alice:dev,ops", "bob:design", "carol:dev", "dana", "vera:ops")
	rel, _ := cn.WikiRel(cn.TaskFiles.OpenPath(taskmodel.UserOwner("bob")))
	text := `[{"id":"` + strictFindID + `","title":"Bob's","created_at":"2026-01-01T00:00:00Z"}]`
	accesstest.ByHand(t, cn.Access, rel, &text)
	*fail = "Open " + rel
	return cn
}

// strictFindHidden: a task of the id strictFindID in bob's private file,
// which alice doesn't see, made unreadable (where modes hold; on the
// SQLite store strictFindWiki's store fails to open it).
func strictFindHidden(t *testing.T, cn *Content) {
	t.Helper()
	if storetest.KeptWhole() {
		return
	}
	storetest.GitOn(t, cn.Store, storage.StoreKey(layouttest.Own("bob"))) // bob's home a store, so its task file is looked into
	path := cn.TaskFiles.OpenPath(taskmodel.UserOwner("bob"))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	text := `[{"id":"` + strictFindID + `","title":"Bob's","created_at":"2026-01-01T00:00:00Z"}]`
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	modetest.Unreadable(t, path)
}

// An id held by a task in a file that can't be read, of any owner, isn't
// free: while it can't be told, a task sent with it (a dialog's id) is
// created under the server's own, and an undo brings none back under it
// (ErrCorrupt), so no two tasks share it.
func TestAnIdIsntTakenWhileAnyTaskFileCantBeRead(t *testing.T) {
	parallel := func(t *testing.T) { // the SQLite store's double is set in the package's storetest.OpenerInUse(): one at a time
		if !storetest.KeptWhole() {
			t.Parallel()
		}
	}
	parallel(t)
	alice := access.AsUser("alice")
	t.Run("create", func(t *testing.T) {
		parallel(t)
		cn := strictFindWiki(t)
		strictFindHidden(t, cn)
		data := jsonobj.Obj{}
		data.Set("title", "Water the plants")
		ph := sharedtest.HoldPages(t, cn)
		data.Set("list", ownList(t, ph, cn, "alice"))
		data.Set("id", strictFindID)
		if task, err := cn.CreateTask(alice, data, commitwords.TaskCreated.Say()); err != nil || task.ID == strictFindID || !tasklogic.UUID4RE.MatchString(task.ID) {
			t.Errorf("created under an id a file that can't be read may hold, or not at all: %+v, %v", task, err)
		}
	})
	t.Run("undo", func(t *testing.T) {
		parallel(t)
		cn := strictFindWiki(t)
		strictFindHidden(t, cn)
		back := &access.Task{ID: strictFindID, Title: "Back", Owner: cn.InboxOwner(alice), CreatedAt: "2026-01-01T00:00:00Z"}
		cn.TaskFiles.Lock()
		_, err := cn.TaskUndoLocked(alice, []*tasklogic.TaskUndo{{ID: strictFindID, To: back}})
		cn.TaskFiles.Unlock()
		if !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("brought back under an id a file that can't be read may hold: %v", err)
		}
	})
}

// What alice unfollowed stays unfollowed where its task can't be told
// apart from one that is gone (its file can't be read): following a list
// drops only the ids found gone or in that list.
func TestAnUnfollowedIdIsKeptWhileItsTaskCantBeRead(t *testing.T) {
	storeOnDiskOnly(t, "a task file whose mode keeps it unreadable; SQLite's case: TestOnSQLiteAnUnfollowedIdIsKeptWhileItsTaskCantBeRead")
	t.Parallel()
	cn := membersWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	teamList(t, ph, cn, "alice")
	strictFindHidden(t, cn)
	cn.ChangeWatches("alice", func(w *shared.Watched) bool {
		w.Unfollowed = append(w.Unfollowed, strictFindID)
		return true
	})
	if _, err := cn.FollowListOp(access.AsUser("alice"), "team", true); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(cn.WatchesOf("alice").Unfollowed, strictFindID) {
		t.Error("an unfollowed id dropped while its task can't be read")
	}
}
