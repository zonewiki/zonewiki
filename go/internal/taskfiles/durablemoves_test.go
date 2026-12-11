package taskfiles

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/atomicfile"
)

// durableMovesSyncs: atomicfile.SyncFile swapped, till the test ends, for
// one that syncs nothing and keeps what it was asked to, each path relative
// to the store's root: a temp file as "<target>.tmp", a folder as
// "<folder>/ [<its files>]"; fail, when not nil, is what a file's sync (not
// a folder's) returns. Not for a test that runs in parallel.
func durableMovesSyncs(t *testing.T, f *fixture, fail error) func() []string {
	var synced []string
	was := atomicfile.SyncFile
	atomicfile.SyncFile = func(file *os.File) error {
		rel, _ := filepath.Rel(f.root, file.Name())
		rel = filepath.ToSlash(rel)
		if st, err := file.Stat(); err == nil && st.IsDir() {
			var names []string
			entries, _ := os.ReadDir(file.Name())
			for _, e := range entries {
				if !e.IsDir() {
					names = append(names, e.Name())
				}
			}
			synced = append(synced, rel+"/ "+strings.Join(names, " "))
			return nil
		}
		dir, base := filepath.Split(rel)
		base, _, _ = strings.Cut(strings.TrimPrefix(base, "."), ".tmp-")
		synced = append(synced, dir+base+".tmp")
		return fail
	}
	t.Cleanup(func() { atomicfile.SyncFile = was })
	return func() []string { return synced }
}

// durableMovesWrite: WriteBothLocked of open and closed tasks by alice.
func durableMovesWrite(f *fixture, open, closed []*Task) error {
	f.Lock()
	defer f.Unlock()
	return f.WriteBothLocked(asker.User("alice"), open, closed, "Write")
}

// A task moved from the shared tasks to alice's own is written durably:
// her file first, its temp file and then its folder, the shared one after;
// a shared file left with no task (a month's closed tasks) is removed, and
// its folder synced after the remove.
func TestAMoveBetweenOwnersIsDurable(t *testing.T) {
	for _, c := range []struct {
		name     string
		closedAt string // the moved task's
		want     []string
	}{
		{"rewritten", "", []string{
			"spaces/~/alice/_tasks/tasks.json.tmp", "spaces/~/alice/_tasks/ tasks.json",
			"_tasks/tasks.json.tmp", "_tasks/ tasks.json"}},
		{"removed", "2026-03-01T10:00:00", []string{
			"spaces/~/alice/_tasks/closed-2026-03.json.tmp", "spaces/~/alice/_tasks/ closed-2026-03.json tasks.json",
			"_tasks/ tasks.json"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newStore(t, "alice", "bob")
			open := []*Task{task("s1", "", ""), task("a1", "alice", "")}
			moved := task("m1", "", c.closedAt)
			split := func() ([]*Task, []*Task) {
				if c.closedAt != "" {
					return open, []*Task{moved}
				}
				return append(slices.Clip(open), moved), nil
			}
			if o, cl := split(); durableMovesWrite(f, o, cl) != nil {
				t.Fatal("the first write failed")
			}
			synced := durableMovesSyncs(t, f, nil)
			moved = task("m1", "alice", c.closedAt)
			if o, cl := split(); durableMovesWrite(f, o, cl) != nil {
				t.Fatal("the move failed")
			}
			if got := synced(); !reflect.DeepEqual(got, c.want) {
				t.Errorf("synced %q,\nwant %q", got, c.want)
			}
		})
	}
}

// A task file made new is written durably, a rewrite of it without a sync.
func TestANewTaskFileIsDurable(t *testing.T) {
	f := newStore(t, "alice", "bob")
	synced := durableMovesSyncs(t, f, nil)
	if err := durableMovesWrite(f, []*Task{task("a1", "alice", "")}, nil); err != nil {
		t.Fatal(err)
	}
	want := []string{"spaces/~/alice/_tasks/tasks.json.tmp", "spaces/~/alice/_tasks/ tasks.json"}
	if got := synced(); !reflect.DeepEqual(got, want) {
		t.Errorf("made new: synced %q, want %q", got, want)
	}
	if err := durableMovesWrite(f, []*Task{task("a1", "alice", ""), task("a2", "alice", "")}, nil); err != nil {
		t.Fatal(err)
	}
	if got := synced(); len(got) != len(want) {
		t.Errorf("rewritten: synced %q", got[len(want):])
	}
}

// A sync that fails fails the move, and the task stays in its old file.
func TestAFailedSyncFailsAMove(t *testing.T) {
	f := newStore(t, "alice", "bob")
	if err := durableMovesWrite(f, []*Task{task("s1", "", ""), task("m1", "", ""), task("a1", "alice", "")}, nil); err != nil {
		t.Fatal(err)
	}
	broken := errors.New("disk gone")
	durableMovesSyncs(t, f, broken)
	err := durableMovesWrite(f, []*Task{task("s1", "", ""), task("m1", "alice", ""), task("a1", "alice", "")}, nil)
	if !errors.Is(err, broken) {
		t.Errorf("the move: %v, want %v", err, broken)
	}
	if got := f.text(t, "_tasks/tasks.json"); !strings.Contains(got, `"m1"`) {
		t.Errorf("the shared file lost the task: %q", got)
	}
}

// durableMovesFolders: the folders among synced (durableMovesSyncs), in
// order.
func durableMovesFolders(synced []string) []string {
	var dirs []string
	for _, s := range synced {
		if strings.Contains(s, "/ ") {
			dirs = append(dirs, s)
		}
	}
	return dirs
}

// With ZONE_SYNC on, a write of two owners' files that moves no task (a
// tag on a shared task and one of alice's) syncs only the files' bytes:
// no order to keep, the write's Land syncs the folders. A task moved from
// the shared tasks to alice's has her file's folder synced after it and
// before the shared file loses the task, and no folder synced after that.
func TestASyncedWriteOfTwoOwnersSyncsFoldersOnlyBeforeAMove(t *testing.T) {
	f := newStore(t, "alice", "bob")
	f.Synced = func() bool { return true }
	s1, a1, m1 := task("s1", "", ""), task("a1", "alice", ""), task("m1", "", "")
	if durableMovesWrite(f, []*Task{s1, a1, m1}, nil) != nil {
		t.Fatal("the first write failed")
	}
	synced := durableMovesSyncs(t, f, nil)
	s1, a1 = task("s1", "", ""), task("a1", "alice", "")
	s1.Title, a1.Title = "tagged", "tagged"
	if err := durableMovesWrite(f, []*Task{s1, a1, m1}, nil); err != nil {
		t.Fatal(err)
	}
	if got := synced(); len(got) != 2 || len(durableMovesFolders(got)) != 0 {
		t.Errorf("no task moved: synced %q, want the two files' bytes alone", got)
	}
	before := len(synced())
	if err := durableMovesWrite(f, []*Task{s1, a1, task("m1", "alice", "")}, nil); err != nil {
		t.Fatal(err)
	}
	got := synced()[before:]
	mine := slices.Index(got, "spaces/~/alice/_tasks/ tasks.json")
	shared := slices.Index(got, "_tasks/tasks.json.tmp")
	if mine < 0 || shared < mine || len(durableMovesFolders(got[shared:])) != 0 {
		t.Errorf("moved: synced %q, want alice's folder before the shared file and no folder after it", got)
	}
}

// With ZONE_SYNC on, a folder sync that fails before the shared file
// loses a moved task fails the move, and the task stays in its old file.
func TestAFailedFolderSyncFailsASyncedMove(t *testing.T) {
	f := newStore(t, "alice", "bob")
	f.Synced = func() bool { return true }
	if err := durableMovesWrite(f, []*Task{task("s1", "", ""), task("m1", "", ""), task("a1", "alice", "")}, nil); err != nil {
		t.Fatal(err)
	}
	broken := errors.New("disk gone")
	was := atomicfile.SyncFile
	atomicfile.SyncFile = func(file *os.File) error {
		if st, err := file.Stat(); err == nil && st.IsDir() {
			return broken
		}
		return nil
	}
	t.Cleanup(func() { atomicfile.SyncFile = was })
	err := durableMovesWrite(f, []*Task{task("s1", "", ""), task("m1", "alice", ""), task("a1", "alice", "")}, nil)
	if !errors.Is(err, broken) {
		t.Errorf("the move: %v, want %v", err, broken)
	}
	if got := f.text(t, "_tasks/tasks.json"); !strings.Contains(got, `"m1"`) {
		t.Errorf("the shared file lost the task: %q", got)
	}
}
