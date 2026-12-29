package taskfiles

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/taskmodel"
)

// archivesStrictStore: alice's store with an open task, a closed one of
// this month and one archived, and a link in an archive's name beside
// them, which the store reads through none: the folder's archives can't
// be told (archivesListed's error), its files still read. On a store with
// no disk, an archive there whose entry it can't read (TasksFilesUnreadable).
func archivesStrictStore(t *testing.T) *fixture {
	f := newStore(t, "alice")
	f.write(t, "alice", []*Task{task("o1", taskmodel.SharedOwner(), "")}, []*Task{task("c1", taskmodel.SharedOwner(), f.Now().Format("2006-01-02T15:04:05")), task("a1", taskmodel.SharedOwner(), "2026-02-03T09:00:00")}, "Make")
	if !TasksFilesOnDisk { // no links in a store with no disk: an archive it can't read
		f.put(t, "main/_tasks/closed-2025-01.json", "[]")
		TasksFilesUnreadable(t, f.lander, f.root, "main/_tasks/closed-2025-01.json")
		return f
	}
	if err := os.Symlink("closed.json", filepath.Join(f.root, "main/_tasks", "closed-2025-01.json")); err != nil {
		t.Fatal(err)
	}
	return f
}

// A write's basis (baseOwner) and its look for a task among the archives
// (ReadTasksForWriteLocked) that doesn't find it, and the plan of the closed
// files refuse where a folder's archives can't be told, never taking it for
// one with none (a task there would be missed, its id free, its archive
// written without it).
func TestAWriteRefusesWhereTheArchivesCantBeListed(t *testing.T) {
	alice, shared := asker.User("alice"), taskmodel.SharedOwner()
	for name, read := range map[string]func(f *fixture) error{
		"the basis": func(f *fixture) error { return f.baseOwner(f.newRead(alice, []Owner{shared}), shared, true) },
		"the look among the archives": func(f *fixture) error {
			if _, c, err := f.ReadTaskForWriteLocked(alice, taskmodel.TaskRef{ID: "a1"}); err != nil || !plannedIDs(c)["a1"] {
				t.Errorf("a1, in an archive that can be read: %d closed tasks, %v", len(c), err)
			}
			_, _, err := f.ReadTaskForWriteLocked(alice, taskmodel.TaskRef{ID: "a2"})
			return err
		},
		"the plan of the closed files": func(f *fixture) error {
			r := f.newRead(alice, []Owner{shared})
			r.every = true
			_, err := f.planClosed(r, shared, nil)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := archivesStrictStore(t)
			f.Lock()
			err := read(f)
			f.Unlock()
			if !errors.Is(err, ErrCorrupt) {
				t.Errorf("%v, want ErrCorrupt", err)
			}
		})
	}
}

// A tasks folder without archives (none made yet) has none: a write
// isn't refused for it.
func TestAWriteWhereNoArchiveIsGoesAhead(t *testing.T) {
	f := newStore(t, "alice")
	f.write(t, "alice", []*Task{task("o1", taskmodel.SharedOwner(), "")}, nil, "Make")
	f.Lock()
	defer f.Unlock()
	shared := taskmodel.SharedOwner()
	r := f.newRead(asker.User("alice"), []Owner{shared})
	r.every = true
	if err := f.baseOwner(r, shared, true); err != nil {
		t.Error(err)
	}
	if _, err := f.planClosed(r, shared, nil); err != nil {
		t.Error(err)
	}
}
