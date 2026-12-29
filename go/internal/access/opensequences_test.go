package access

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// An open record is an admin's to see: dana, in main but not dev, is shown
// the deletion of dev by its key and one that can't be read, here a move
// Zonewiki 0.10 left that no start set aside, by its id alone, none of its
// files named; alice, in dev but no admin, is refused, nothing listed. Beside
// the one that can't be read a task's write is refused as any other, nothing
// written.
func TestOpenSequencesSeenByAdminsAlone(t *testing.T) {
	ac := placeSpacedAccess(t)
	const id = "0123456789abcdef"
	si, err := ac.WriteSpaceIntent(store.SpaceIntent{User: "alice", Key: "dev", Direction: store.SpaceErase, Erase: &store.SpaceErased{}})
	mustDo(t, err)
	dir := ac.StatePath("sequences", id)
	mustDo(t, os.MkdirAll(dir, 0o700))
	mustDo(t, os.WriteFile(filepath.Join(dir, "intent.json"), []byte(`{"format": 1, "id": "`+id+`", "kind": "move", "user": "alice", "at": "2026-12-20T10:00:00Z", "pairs": [["dev/secret.md", "main/plan.md"]],
		"parts": [{"store": "main", "before": "", "state": "landed", "version": ""}, {"store": "dev", "before": "", "state": "left", "version": ""}]}`), 0o600))
	open, err := ac.OpenSequencesSeen(AsUser("dana"))
	mustDo(t, err)
	unread := store.OpenSequence{ID: id, Unreadable: true}
	if i := slices.IndexFunc(open, func(o store.OpenSequence) bool { return o.ID == si.ID }); len(open) != 2 || i < 0 || open[i].Erase != "dev" || open[1-i] != unread {
		t.Errorf("dana is shown %+v, want the deletion of dev and %+v", open, unread)
	}
	tf, dana := ac.TaskFiles, AsUser("dana")
	tf.Lock()
	defer tf.Unlock()
	tasks, closed, err := tf.ReadForWriteLocked(dana)
	mustDo(t, err)
	err = tf.WriteBothLocked(dana, append(tasks, &Task{ID: "t1", Title: "T", Owner: taskmodel.SharedOwner()}), closed, "Add task")
	if _, words := refusal.RefusalOf(err); !words || !errors.Is(err, storage.ErrSequenceUnread) {
		t.Errorf("a task's write beside one that can't be read: %v, want it refused", err)
	}
	if _, err := os.Stat(tf.OpenPath(taskmodel.SharedOwner())); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the task is written: %v", err)
	}
	if open, err := ac.OpenSequencesSeen(AsUser("alice")); err == nil || open != nil {
		t.Errorf("%+v, %v: a user who isn't an admin shown the open sequences", open, err)
	}
}
