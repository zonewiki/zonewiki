package content

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/modetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
)

const strictFindID = "0a1b2c3d-0000-4000-8000-00000000eeee"

// strictFindHidden: a task of the id strictFindID in bob's private file,
// which alice doesn't see, made unreadable (where modes hold).
func strictFindHidden(t *testing.T, cn *Content) {
	t.Helper()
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
// free: a task isn't created under it (a dialog's id), nor brought back by
// an undo, while it can't be told (ErrCorrupt), so no two tasks share it.
func TestAnIdIsntTakenWhileAnyTaskFileCantBeRead(t *testing.T) {
	t.Parallel()
	alice := access.AsUser("alice")
	t.Run("create", func(t *testing.T) {
		t.Parallel()
		cn := membersWiki(t)
		strictFindHidden(t, cn)
		data := jsonobj.Obj{}
		data.Set("title", "Water the plants")
		data.Set("list", ownList(t, cn, "alice"))
		data.Set("id", strictFindID)
		if _, err := cn.CreateTask(alice, data, commitwords.TaskCreated.Say()); !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("created under an id a file that can't be read may hold: %v", err)
		}
	})
	t.Run("undo", func(t *testing.T) {
		t.Parallel()
		cn := membersWiki(t)
		strictFindHidden(t, cn)
		back := &access.Task{ID: strictFindID, Title: "Back", Owner: cn.InboxOwner(alice), CreatedAt: "2026-01-01T00:00:00Z"}
		cn.TaskFiles.Lock()
		_, err := cn.taskUndoLocked(alice, []*tasklogic.TaskUndo{{ID: strictFindID, To: back}})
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
	storeOnDiskOnly(t, "a task file whose mode keeps it unreadable")
	t.Parallel()
	cn := membersWiki(t)
	teamList(t, cn, "alice")
	strictFindHidden(t, cn)
	cn.ChangeWatches("alice", func(w *Watched) bool {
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
