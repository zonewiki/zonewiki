package taskfiles

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/modetest"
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
		{"open file", func(f *fixture) string { return f.OpenPath(taskmodel.SharedOwner) }, func(p string) string { return p }},
		{"archive", func(f *fixture) string { return f.ArchivePath(taskmodel.UserOwner("alice"), "2026-03") }, func(p string) string { return p }},
		{"lists folder", func(f *fixture) string {
			return filepath.Join(f.Dir(taskmodel.SharedOwner), ListsDirName, "beds", "tasks.json")
		}, func(p string) string { return filepath.Dir(filepath.Dir(p)) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newStore(t, "alice")
			p := c.path(f)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			closed := ""
			if c.name == "archive" {
				closed = "2026-03-02T10:00:00Z"
			}
			if err := Write(p, []*Task{task("T1", "", closed)}, false); err != nil {
				t.Fatal(err)
			}
			if err := Write(f.OpenPath(taskmodel.UserOwner("alice")), []*Task{task("t2", "", "")}, false); err != nil {
				t.Fatal(err)
			}
			got, err := f.FindStrict("t1")
			if err != nil || got == nil || got.ID != "T1" {
				t.Fatalf("readable, by another case: %v, %v", got, err)
			}
			ForgetParsed()
			modetest.Unreadable(t, c.lock(p))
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
