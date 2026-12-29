package taskfiles

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/taskmodel"
)

// A task whose file can't be read is no "no task" to the strict reads
// (FindStrict, EveryStrict, IDsLocked): an unreadable open file, an
// unreadable archive, and a lists folder that can't be listed, of any
// owner, are ErrCorrupt. FindStrict and TakenLocked find a task of
// another owner all the same, and FindInEach, which says that one of the
// owners it was asked of can't be read, and nothing of any other.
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
			main, alices := taskmodel.SharedOwner(), taskmodel.UserOwner("alice")
			theirs, other := main, alices // whose file is locked, and who else there is
			if c.name == "archive" {
				theirs, other = alices, main
			}
			each := func(id string, owners ...Owner) string {
				found, unread := f.FindInEach(owners, id)
				return fmt.Sprint(found, unread)
			}
			if got, want := each("T1", other, theirs), fmt.Sprint([]Owner{theirs}, false); got != want || each("t1", other, theirs) != fmt.Sprint([]Owner(nil), false) {
				t.Errorf("FindInEach, readable: %s, want %s, and none by another case", got, want)
			}
			f.ForgetParsed()
			TasksFilesUnreadable(t, f.lander, f.root, f.relIn(c.lock(p)))
			if got, err := f.FindStrict("t1"); got != nil || !errors.Is(err, ErrCorrupt) {
				t.Errorf("FindStrict: %v, %v", got, err)
			}
			alicesT2 := []Owner{alices}
			if c.name == "archive" {
				alicesT2 = nil
			}
			if got := each("T1", other, theirs) + each("T1", other) + each("t2", main, alices); got != fmt.Sprint([]Owner(nil), true)+fmt.Sprint([]Owner(nil), false)+fmt.Sprint(alicesT2, true) {
				t.Errorf("FindInEach: %s", got)
			}
			got, err = f.FindStrict("t2")
			if c.name == "archive" { // alice's too: hers can't all be read
				if got != nil || !errors.Is(err, ErrCorrupt) {
					t.Errorf("FindStrict of a task whose owner's files can't all be read: %v, %v", got, err)
				}
			} else if err != nil || got == nil || got.Owner != taskmodel.UserOwner("alice") {
				t.Errorf("FindStrict of a task of another owner: %v, %v", got, err)
			}
			if got, err := f.FindStrict("T2"); got != nil || !errors.Is(err, ErrCorrupt) {
				t.Errorf("FindStrict of an id read in another case only: %v, %v", got, err)
			}
			if got, err := f.FindEachStrict([]string{"t2"}); got != nil || !errors.Is(err, ErrCorrupt) {
				t.Errorf("FindEachStrict: %v, %v", got, err)
			}
			if taken, err := f.TakenLocked([]string{"T2", "none"}); taken["T2"] != (c.name != "archive") || taken["none"] || !errors.Is(err, ErrCorrupt) {
				t.Errorf("TakenLocked: %v, %v", taken, err)
			}
			if got, err := f.EveryStrict(); got != nil || !errors.Is(err, ErrCorrupt) {
				t.Errorf("EveryStrict: %v, %v", ids(got), err)
			}
			if got, err := f.IDsLocked(); got != nil || !errors.Is(err, ErrCorrupt) {
				t.Errorf("IDsLocked: %v, %v", got, err)
			}
			if got, err := f.OpenOf(taskmodel.SharedOwner()); c.name == "archive" && err != nil || c.name != "archive" && (got != nil || !errors.Is(err, ErrCorrupt)) {
				t.Errorf("OpenOf the main space: %v, %v", ids(got), err)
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

// Where every file can be read, EveryStrict reads every owner's open
// tasks, then their closed ones, and IDsLocked their ids in lower case,
// so an id taken in another case is taken.
func TestTheStrictReadsReadEveryOwnersTasks(t *testing.T) {
	f := newStore(t, "alice")
	f.putTasks(t, f.OpenPath(taskmodel.UserOwner("alice")), []*Task{task("a1", taskmodel.UserOwner("alice"), "")})
	f.put(t, "~/alice/home/_tasks/closed.json", `[{"id":"C2","title":"C","closed_at":"2026-06-01T10:00:00Z"}]`)
	f.putTasks(t, f.OpenPath(taskmodel.SharedOwner()), []*Task{task("S1", taskmodel.SharedOwner(), "")})
	got, err := f.EveryStrict()
	if err != nil || !slices.Equal(ids(got), []string{"S1", "a1", "C2"}) {
		t.Errorf("EveryStrict: %v, %v; want S1 a1, then C2", ids(got), err)
	}
	taken, err := f.IDsLocked()
	if err != nil || !maps.Equal(taken, map[string]bool{"s1": true, "a1": true, "c2": true}) {
		t.Errorf("IDsLocked: %v, %v", taken, err)
	}
}

// Find looks through the open files, this month's closed ones, then the
// archives: an archived task is found; an id in another case finds the
// task (one folder on a file system that ignores case), the exact id
// first where both are there; an id no file holds is nil.
func TestFindReachesTheArchivesAndAnotherCase(t *testing.T) {
	f := newStore(t, "alice")
	f.putTasks(t, f.OpenPath(taskmodel.SharedOwner()), []*Task{task("Ab", taskmodel.SharedOwner(), ""), task("ab", taskmodel.SharedOwner(), "")})
	f.putTasks(t, f.ArchivePath(taskmodel.UserOwner("alice"), "2026-03"), []*Task{task("old", taskmodel.UserOwner("alice"), "2026-03-02T10:00:00Z")})
	for id, want := range map[string]string{"ab": "ab", "Ab": "Ab", "AB": "Ab", "old": "old", "OLD": "old", "none": ""} {
		got := ""
		if tk := f.Find(id); tk != nil {
			got = tk.ID
		}
		if got != want {
			t.Errorf("Find(%q): %q, want %q", id, got, want)
		}
	}
}

// IDsLocked and TakenLocked take the ids of the closed spaces' tasks too,
// which no other read finds: TakenLocked those of the spaces it can read
// where another can't be; which spaces there are, or one of their files, unread is
// ErrCorrupt, never none.
func TestTheClosedSpacesIDsAreTaken(t *testing.T) {
	f := newStore(t, "alice")
	takes := func(how string, found bool, want error) {
		t.Helper()
		if taken, err := f.TakenLocked([]string{"OPEN1", "none"}); taken["OPEN1"] != found || taken["none"] || !errors.Is(err, want) {
			t.Errorf("TakenLocked, %s: %v, %v", how, taken, err)
		}
	}
	shut := taskmodel.UserOwner("carol") // any owner EveryOwner leaves out: the fixture keeps no private spaces
	f.ClosedSpaces = func([]Owner) ([]Owner, error) { return []Owner{shut}, nil }
	f.putTasks(t, f.OpenPath(shut), []*Task{task("Open1", shut, "")})
	f.putTasks(t, f.ArchivePath(shut, "2026-03"), []*Task{task("old", shut, "2026-03-02T10:00:00Z")})
	if taken, err := f.IDsLocked(); err != nil || !maps.Equal(taken, map[string]bool{"open1": true, "old": true}) {
		t.Errorf("IDsLocked: %v, %v", taken, err)
	}
	takes("all read", true, nil)
	if got, err := f.EveryStrict(); err != nil || len(got) != 0 {
		t.Errorf("EveryStrict: %v, %v; want none of a closed space", ids(got), err)
	}
	f.put(t, "~/dora/home/_tasks/tasks.json", "[{")
	f.ClosedSpaces = func([]Owner) ([]Owner, error) { return []Owner{taskmodel.UserOwner("dora"), shut}, nil }
	takes("another closed space unread", true, ErrCorrupt)
	f.put(t, "~/carol/home/_tasks/closed.json", "[{")
	f.ClosedSpaces = func([]Owner) ([]Owner, error) { return []Owner{shut}, nil }
	if taken, err := f.IDsLocked(); taken != nil || !errors.Is(err, ErrCorrupt) {
		t.Errorf("a file unread: %v, %v", taken, err)
	}
	takes("its own file unread", false, ErrCorrupt)
	f.ClosedSpaces = func([]Owner) ([]Owner, error) { return nil, errors.New("not listed") }
	if taken, err := f.IDsLocked(); taken != nil || !errors.Is(err, ErrCorrupt) {
		t.Errorf("the spaces unread: %v, %v", taken, err)
	}
	takes("the spaces unread", false, ErrCorrupt)
}
