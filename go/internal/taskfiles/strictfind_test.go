package taskfiles

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/taskmodel"
)

// A task whose file can't be read is no "no task" to the strict reads
// (FindStrict, EveryStrict, IDsLocked): an unreadable open file, an
// unreadable archive, and a lists folder that can't be listed, of any
// owner, are ErrCorrupt; what is there to read is found as before.
func TestTheStrictFindsFailWhereATaskFileCantBeRead(t *testing.T) {
	for _, c := range []struct {
		name string
		path func(f *fixture) string // the file the task is in
		lock func(path string) string
	}{
		{"open file", func(f *fixture) string { return f.OpenPath(taskmodel.SharedOwner()) }, func(p string) string { return p }},
		{"archive", func(f *fixture) string { return f.ArchivePath(taskmodel.UserOwner("alice"), "2026-03") }, func(p string) string { return p }},
		{"lists folder", func(f *fixture) string {
			return filepath.Join(f.Dir(taskmodel.SharedOwner()), ListsDirName, "beds", "tasks.json")
		}, func(p string) string { return filepath.Dir(filepath.Dir(p)) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.name == "lists folder" {
				tasksFilesOnDiskOnly(t, "a folder the store can't list, which a store with no folders never holds")
			}
			f := newStore(t, "alice")
			p := c.path(f)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			closed := ""
			if c.name == "archive" {
				closed = "2026-03-02T10:00:00Z"
			}
			f.putTasks(t, p, []*Task{task("T1", taskmodel.SharedOwner(), closed)})
			f.putTasks(t, f.OpenPath(taskmodel.UserOwner("alice")), []*Task{task("t2", taskmodel.SharedOwner(), "")})
			got, err := f.FindStrict("t1")
			if err != nil || got == nil || got.ID != "T1" {
				t.Fatalf("readable, by another case: %v, %v", got, err)
			}
			f.ForgetParsed()
			TasksFilesUnreadable(t, f.lander, f.root, f.relIn(c.lock(p)))
			if got, err := f.FindStrict("t1"); got != nil || !errors.Is(err, ErrCorrupt) {
				t.Errorf("FindStrict: %v, %v", got, err)
			}
			if got, err := f.FindStrict("t2"); got != nil || !errors.Is(err, ErrCorrupt) {
				t.Errorf("FindStrict of a task in a file read: %v, %v", got, err)
			}
			if got, err := f.EveryStrict(); got != nil || !errors.Is(err, ErrCorrupt) {
				t.Errorf("EveryStrict: %v, %v", ids(got), err)
			}
			if got, err := f.IDsLocked(); got != nil || !errors.Is(err, ErrCorrupt) {
				t.Errorf("IDsLocked: %v, %v", got, err)
			}
			if got := f.Find("t2"); got == nil {
				t.Error("Find, lenient, lost the task it can read")
			}
		})
	}
}

// FindEachStrict finds each id as FindStrict would, the files read once:
// an exact id over one that differs in case only, a case-only match where
// there is no exact one, an absent id not in the answer; no ids read nothing.
func TestFindEachStrictFindsEachIDInOneRead(t *testing.T) {
	f := newStore(t, "alice")
	f.putTasks(t, f.OpenPath(taskmodel.SharedOwner()), []*Task{task("ab", taskmodel.SharedOwner(), ""), task("AB", taskmodel.SharedOwner(), ""), task("Cd", taskmodel.SharedOwner(), "")})
	f.putTasks(t, f.ArchivePath(taskmodel.UserOwner("alice"), "2026-03"), []*Task{task("ef", taskmodel.SharedOwner(), "2026-03-02T10:00:00Z")})
	before := f.Looked()
	found, err := f.FindEachStrict([]string{"AB", "cd", "ef", "gone"})
	if err != nil {
		t.Fatal(err)
	}
	one := f.Looked() - before
	for id, want := range map[string]string{"AB": "AB", "cd": "Cd", "ef": "ef"} {
		if got := found[id]; got == nil || got.ID != want {
			t.Errorf("%s: found %v, want %s", id, got, want)
		}
	}
	if _, has := found["gone"]; has || len(found) != 3 {
		t.Errorf("found %v", found)
	}
	before = f.Looked()
	if _, err := f.FindStrict("ab"); err != nil || f.Looked()-before != one {
		t.Errorf("one id looked at %d files, four at %d (%v)", f.Looked()-before, one, err)
	}
	before = f.Looked()
	if found, err := f.FindEachStrict(nil); err != nil || len(found) != 0 || f.Looked() != before {
		t.Errorf("no ids: %v, %v, %d looked", found, err, f.Looked()-before)
	}
}
