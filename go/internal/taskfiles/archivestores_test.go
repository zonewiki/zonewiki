package taskfiles

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// archiveStoresFixture: a store whose owners' task files lie in stores
// of their own (StoreOf): the shared tasks in main, alice's in
// ~/alice/home, bob's in none (an error); each owner with a task closed
// in an earlier month (2026-02) and one of this one in closed.json.
func archiveStoresFixture(t *testing.T) *fixture {
	t.Helper()
	f := newStore(t, "alice", "bob")
	f.StoreOf = func(o Owner) (storage.StoreKey, error) {
		switch {
		case o.Shared():
			return "main", nil
		case o == taskmodel.UserOwner("alice"):
			return "~/alice/home", nil
		}
		return "", errors.New("no store: " + o.String())
	}
	for owner, id := range map[Owner]string{taskmodel.SharedOwner(): "s", taskmodel.UserOwner("alice"): "a", taskmodel.UserOwner("bob"): "b"} {
		f.putTasks(t, f.ClosedPath(owner), []*Task{task(id+"-spring", owner, "2026-02-03T10:00:00"), task(id+"-new", owner, "2026-06-01T08:00:00")})
	}
	return f
}

// archiveStoresOf: the owners shared and alice, as EveryOwner gives
// them (bob left out: he is no store's).
func archiveStoresOf(f *fixture) []Owner {
	return slices.DeleteFunc(f.EveryOwner(), func(o Owner) bool { return o == taskmodel.UserOwner("bob") })
}

// Owners of two stores in one call: two landings, main's then
// ~/alice/home's (the keys' order), each a whole write of its own: the
// second names none of the first's files or tasks.
func TestArchiveStoresOneLandingPerStore(t *testing.T) {
	f := archiveStoresFixture(t)
	if err := f.ArchiveOldClosed(archiveStoresOf(f), archivedWords); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"|Archive closed tasks|main/_tasks/closed-2026-02.json main/_tasks/closed.json",
		"|Archive closed tasks|~/alice/home/_tasks/closed-2026-02.json ~/alice/home/_tasks/closed.json",
	}
	if !slices.Equal(f.commits, want) {
		t.Fatalf("landings %q, want %q", f.commits, want)
	}
	if len(f.touched) != 2 || slices.ContainsFunc(f.touched[1], func(id string) bool { return !strings.HasPrefix(id, "a-") }) {
		t.Errorf("the tasks each landing names: %q", f.touched)
	}
	for rel, want := range map[string][]string{"main/_tasks/closed-2026-02.json": {"s-spring"}, "~/alice/home/_tasks/closed-2026-02.json": {"a-spring"}} {
		if got := f.ids(t, rel); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", rel, got, want)
		}
	}
}

// The second store's files unreadable: the first store is archived, the
// second left as it was, and the call's error says so (the start then
// doesn't take the files for filed).
func TestArchiveStoresSecondUnreadable(t *testing.T) {
	f := archiveStoresFixture(t)
	f.put(t, "~/alice/home/_tasks/closed.json", "[{not json")
	err := f.ArchiveOldClosed(archiveStoresOf(f), archivedWords)
	if err == nil {
		t.Error("no error for the unreadable store")
	}
	if want := []string{"|Archive closed tasks|main/_tasks/closed-2026-02.json main/_tasks/closed.json"}; !slices.Equal(f.commits, want) {
		t.Errorf("landings %q, want %q", f.commits, want)
	}
	if got := f.ids(t, "main/_tasks/closed-2026-02.json"); !slices.Equal(got, []string{"s-spring"}) {
		t.Errorf("main's archive: %v", got)
	}
	if got, _ := f.read("~/alice/home/_tasks/closed.json"); got != "[{not json" {
		t.Errorf("alice's file: %q", got)
	}
}

// An owner of no store is an error, nothing of theirs written; the
// others' stores still land.
func TestArchiveStoresOwnerOfNoStore(t *testing.T) {
	f := archiveStoresFixture(t)
	before, err := f.read("~/bob/home/_tasks/closed.json")
	if err != nil {
		t.Fatal(err)
	}
	err = f.ArchiveOldClosed(f.EveryOwner(), archivedWords)
	if err == nil || !strings.Contains(err.Error(), "no store") {
		t.Errorf("the error: %v", err)
	}
	if len(f.commits) != 2 || strings.Contains(strings.Join(f.commits, "\n"), "bob") {
		t.Errorf("landings %q, want main's and alice's, none of bob's", f.commits)
	}
	if after, _ := f.read("~/bob/home/_tasks/closed.json"); after != before {
		t.Errorf("bob's file rewritten:\n%s", after)
	}
	if slices.Contains(f.names(t), "~/bob/home/_tasks/closed-2026-02.json") {
		t.Error("bob's archive written")
	}
}

// The first store's files unreadable: the stores after it still land
// (alice's archived), the first is left as it was, and the call's error
// says so.
func TestArchiveStoresFirstUnreadable(t *testing.T) {
	f := archiveStoresFixture(t)
	f.put(t, "main/_tasks/closed.json", "[{not json")
	err := f.ArchiveOldClosed(archiveStoresOf(f), archivedWords)
	if err == nil {
		t.Error("no error for the unreadable store")
	}
	if want := []string{"|Archive closed tasks|~/alice/home/_tasks/closed-2026-02.json ~/alice/home/_tasks/closed.json"}; !slices.Equal(f.commits, want) {
		t.Errorf("landings %q, want %q", f.commits, want)
	}
	if got := f.ids(t, "~/alice/home/_tasks/closed-2026-02.json"); !slices.Equal(got, []string{"a-spring"}) {
		t.Errorf("alice's archive: %v", got)
	}
	if got, _ := f.read("main/_tasks/closed.json"); got != "[{not json" {
		t.Errorf("main's file: %q", got)
	}
}

// OwnerStore without a StoreOf: every owner's store is the one store "",
// no error (a caller that asks it never fails on a nil door).
func TestArchiveStoresOwnerStoreWithoutDoor(t *testing.T) {
	f := newStore(t, "alice")
	for _, o := range f.EveryOwner() {
		if key, err := f.OwnerStore(o); key != "" || err != nil {
			t.Errorf("%s: %q, %v", o, key, err)
		}
	}
}

// A write files old closed tasks only in the one store whose tasks it
// changes, and leaves another's files as they lie; one that changes both
// stores' tasks (a move) files in both, one that changes none in neither. A
// write of an owner of no store is refused, nothing written. So by either
// read, of everything or of the one task.
func TestArchiveStoresAWriteFilesItsOwn(t *testing.T) {
	const main, alices = "main/_tasks/closed-2026-02.json", "~/alice/home/_tasks/closed-2026-02.json"
	for _, c := range []struct {
		name, user, id string
		change         func(t *Task)
		files          []string // the archives written
		refused        bool
	}{
		{"an edit in main", "alice", "s-open", func(t *Task) { t.Title = "New" }, []string{main}, false},
		{"an edit in alice's", "alice", "a-open", func(t *Task) { t.Title = "New" }, []string{alices}, false},
		{"a move", "alice", "a-open", func(t *Task) { t.Owner = taskmodel.SharedOwner() }, []string{main, alices}, false},
		{"no change", "alice", "a-open", func(*Task) {}, nil, false},
		{"an owner of no store", "bob", "b-open", func(t *Task) { t.Title = "New" }, nil, true},
	} {
		for _, whole := range []bool{true, false} {
			f := archiveStoresFixture(t)
			for id, owner := range map[string]Owner{"s-open": taskmodel.SharedOwner(), "a-open": taskmodel.UserOwner("alice"), "b-open": taskmodel.UserOwner("bob")} {
				f.putTasks(t, f.OpenPath(owner), []*Task{task(id, owner, "")})
			}
			before := map[string]string{}
			for _, rel := range f.names(t) {
				before[rel] = f.text(t, rel)
			}
			err := archiveStoresWrite(f, asker.User(c.user), c.id, whole, c.change)
			if c.refused != (err != nil && strings.Contains(err.Error(), "no store")) || !c.refused && err != nil {
				t.Errorf("%s (whole %v): %v, want it refused %v", c.name, whole, err, c.refused)
			}
			for _, archive := range []string{main, alices} {
				folder := strings.TrimSuffix(archive, "closed-2026-02.json")
				if slices.Contains(c.files, archive) {
					if !slices.Contains(f.names(t), archive) || strings.Contains(f.text(t, folder+"closed.json"), "-spring") {
						t.Errorf("%s (whole %v): %s not filed", c.name, whole, archive)
					}
					continue
				}
				for _, rel := range f.names(t) {
					if strings.HasPrefix(rel, folder) && f.text(t, rel) != before[rel] {
						t.Errorf("%s (whole %v): %s written", c.name, whole, rel)
					}
				}
			}
			if c.refused && (len(f.commits) != 0 || f.text(t, "~/bob/home/_tasks/tasks.json") != before["~/bob/home/_tasks/tasks.json"]) {
				t.Errorf("%s (whole %v): written: %q", c.name, whole, f.commits)
			}
		}
	}
}

// archiveStoresWrite: a write of user's that changes the open task id, after
// a read of everything (whole) or of what that task needs; its error.
func archiveStoresWrite(f *fixture, user asker.Asker, id string, whole bool, change func(*Task)) error {
	f.Lock()
	defer f.Unlock()
	read := f.ReadForWriteLocked
	if !whole {
		read = func(user asker.Asker) ([]*Task, []*Task, error) {
			return f.ReadTaskForWriteLocked(user, taskmodel.TaskRef{ID: id})
		}
	}
	active, closed, err := read(user)
	if err != nil {
		return err
	}
	change(pick(active, closed, id))
	return f.WriteBothLocked(user, active, closed, "Write")
}
