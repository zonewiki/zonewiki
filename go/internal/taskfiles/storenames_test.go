package taskfiles

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/taskmodel"
)

// A list whose folder's name the store won't name (CleanList lets through
// "git~1", which some disk reads as .git): its tasks are no "none there".
// A folder of that name already on the disk (made before, or by hand) is
// found, not moved: a strict read of its owner's tasks is ErrCorrupt, so a
// write into the list or beside it is refused and the file keeps its
// tasks; a write that would make such a folder is refused before it
// writes. (Review b6-3a1b, F1: the second write replaced t1.)
func TestAListFolderTheStoreWontNameKeepsItsTasks(t *testing.T) {
	tasksFilesOnDiskOnly(t, "a folder put by hand under a name the store refuses, which a store with no disk can never hold")
	for _, list := range []string{"git~1", "zone~2", "zone~3."} {
		t.Run(list, func(t *testing.T) {
			f := newStore(t, "alice")
			rel := "main/_tasks/lists/" + list + "/tasks.json"
			f.put(t, rel, `[{"id":"t1","title":"Kept","list":"`+list+`"}]`)
			if open, _, err := f.OwnerTasksStrict(taskmodel.SharedOwner()); !errors.Is(err, ErrCorrupt) {
				t.Errorf("read strictly: %v, %v; want ErrCorrupt", ids(open), err)
			}
			f.Lock()
			active, closed, err := f.ReadForWriteLocked(asker.User("alice"))
			if err == nil {
				err = f.WriteBothLocked(asker.User("alice"), append(active, in(list, task("t2", taskmodel.SharedOwner(), ""))), closed, "Add")
			}
			f.Unlock()
			if !errors.Is(err, ErrCorrupt) {
				t.Errorf("the write: %v; want ErrCorrupt", err)
			}
			if got := f.ids(t, rel); !slices.Equal(got, []string{"t1"}) {
				t.Errorf("the list's file holds %v, want [t1]", got)
			}
		})
	}
	t.Run("a new one", func(t *testing.T) {
		f := newStore(t, "alice")
		f.Lock()
		err := f.WriteBothLocked(asker.User("alice"), []*Task{in("git~1", task("t1", taskmodel.SharedOwner(), ""))}, nil, "Add")
		f.Unlock()
		if err == nil {
			t.Error("a write made a list folder the store won't name")
		}
		if _, err := os.Lstat(filepath.Join(f.root, "main/_tasks/lists/git~1")); err == nil {
			t.Error("the folder is there")
		}
	})
}

// A scoped write that moves a task to a month whose archive is a link is
// refused, the link left as it is: the archive's look (exists) is an
// error there, never "not there, write it fresh". (Review b6-3a1b's
// probe of exists.)
func TestAScopedWriteKeepsALinkedArchive(t *testing.T) {
	tasksFilesOnDiskOnly(t, "a linked archive, which a store with no disk never holds")
	f := newStore(t, "alice", "bob")
	f.put(t, "~/bob/home/_tasks/closed-2025-01.json", `[{"id":"bob2","title":"Bob's closed","closed_at":"2025-01-02T10:00:00"}]`)
	f.put(t, "main/_tasks/closed.json", `[{"id":"c1","title":"Mine","created_at":"2026-06-01T09:00:00","closed_at":"2026-06-01T10:00:00"}]`)
	throughStoreLink(t, f, "~/bob/home/_tasks/closed-2025-01.json", "main/_tasks/closed-2025-01.json")
	f.Lock()
	active, closed, err := f.ReadTasksForWriteLocked(asker.User("alice"), taskmodel.RefsOf(map[string]bool{"c1": true}))
	if err == nil {
		for _, x := range closed {
			if x.ID == "c1" {
				x.ClosedAt = "2025-01-05T10:00:00"
			}
		}
		err = f.WriteBothLocked(asker.User("alice"), active, closed, "Move")
	}
	f.Unlock()
	if !errors.Is(err, ErrCorrupt) {
		t.Errorf("the write: %v; want ErrCorrupt", err)
	}
	if st, err := os.Lstat(filepath.Join(f.root, "main/_tasks/closed-2025-01.json")); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link is gone: %v", err)
	}
	if got := f.ids(t, "~/bob/home/_tasks/closed-2025-01.json"); !slices.Equal(got, []string{"bob2"}) {
		t.Errorf("bob's archive holds %v", got)
	}
}
