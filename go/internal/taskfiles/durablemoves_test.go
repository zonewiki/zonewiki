package taskfiles

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// durableMovesSyncs: atomicfile.SyncFile swapped, till the test ends, for
// one that syncs nothing and keeps what it was asked to, each path relative
// to the store's root: a temp file as "<target>.tmp", a folder as
// "<folder>/ [<its files>]"; fail, when not nil, is what a file's sync (not
// a folder's) returns. Not for a test that runs in parallel.
func durableMovesSyncs(t *testing.T, f *fixture, fail error) func() []string {
	var synced []string
	var mu sync.Mutex // the store stages its texts side by side
	was := atomicfile.SyncFile
	atomicfile.SyncFile = func(file *os.File) error {
		mu.Lock()
		defer mu.Unlock()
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
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(synced)
	}
}

// durableMovesWrite: WriteBothLocked of open and closed tasks by alice.
func durableMovesWrite(f *fixture, open, closed []*Task) error {
	f.lockRead("alice")
	defer f.Unlock()
	return f.WriteBothLocked(asker.User("alice"), open, closed, "Write")
}

// durableMovesLandings: the writes of each landing of f from here on, as
// "rel" with " durable" where Durable and " removed" for a removal.
func durableMovesLandings(f *fixture) func() [][]string {
	var got [][]string
	land := f.Land
	f.Land = func(user string, message commitwords.Subject, in PartWords, tasks Touches, l storage.Landing) (storage.Landed, error) {
		var ws []string
		for _, w := range l.Writes {
			s := w.Rel
			if w.Text == nil {
				s += " removed"
			}
			if w.Durable {
				s += " durable"
			}
			ws = append(ws, s)
		}
		got = append(got, ws)
		return land(user, message, in, tasks, l)
	}
	return func() [][]string { return got }
}

// A task moved from the shared tasks to alice's own lands as her file,
// a barrier, then the shared file, a barrier too (every loss on disk
// before the write is done, a removal's folder among them); the folders
// of both synced, the shared one after the shared file is rewritten or
// removed.
func TestAMoveBetweenOwnersIsDurable(t *testing.T) {
	for _, c := range []struct {
		name     string
		closedAt string // the moved task's
		want     []string
	}{
		{"rewritten", "", []string{"~/alice/home/_tasks/tasks.json durable", "main/_tasks/tasks.json durable"}},
		{"removed", "2026-03-01T10:00:00", []string{"~/alice/home/_tasks/closed-2026-03.json durable", "main/_tasks/closed-2026-03.json removed durable"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newStore(t, "alice", "bob")
			open := []*Task{task("s1", taskmodel.SharedOwner(), ""), task("a1", taskmodel.UserOwner("alice"), "")}
			moved := task("m1", taskmodel.SharedOwner(), c.closedAt)
			split := func() ([]*Task, []*Task) {
				if c.closedAt != "" {
					return open, []*Task{moved}
				}
				return append(slices.Clip(open), moved), nil
			}
			if o, cl := split(); durableMovesWrite(f, o, cl) != nil {
				t.Fatal("the first write failed")
			}
			landings := durableMovesLandings(f)
			synced := durableMovesSyncs(t, f, nil)
			moved = task("m1", taskmodel.UserOwner("alice"), c.closedAt)
			if o, cl := split(); durableMovesWrite(f, o, cl) != nil {
				t.Fatal("the move failed")
			}
			if got := landings(); len(got) != 1 || !reflect.DeepEqual(got[0], c.want) {
				t.Errorf("landed %q,\nwant %q", got, c.want)
			}
			if !TasksFilesOnDisk {
				return // the folders' syncs are the git store's: a SQLite landing is one transaction
			}
			dirs := durableMovesFolders(synced())
			mine := slices.IndexFunc(dirs, func(d string) bool { return strings.HasPrefix(d, "~/alice/home/_tasks/ ") })
			shared := slices.IndexFunc(dirs, func(d string) bool { return strings.HasPrefix(d, "main/_tasks/ ") })
			if mine < 0 || shared < mine || strings.Contains(dirs[shared], "closed-2026-03.json") {
				t.Errorf("synced folders %q: want alice's, then the shared one without the removed file", dirs)
			}
		})
	}
}

// A task file made new is a barrier where the store doesn't sync
// (ZONE_SYNC), a rewrite of it none; where it syncs, neither.
func TestANewTaskFileIsDurable(t *testing.T) {
	for _, synced := range []bool{false, true} {
		f := newStore(t, "alice", "bob")
		f.Synced = func() bool { return synced }
		landings := durableMovesLandings(f)
		if err := durableMovesWrite(f, []*Task{task("a1", taskmodel.UserOwner("alice"), "")}, nil); err != nil {
			t.Fatal(err)
		}
		if err := durableMovesWrite(f, []*Task{task("a1", taskmodel.UserOwner("alice"), ""), task("a2", taskmodel.UserOwner("alice"), "")}, nil); err != nil {
			t.Fatal(err)
		}
		want := [][]string{{"~/alice/home/_tasks/tasks.json durable"}, {"~/alice/home/_tasks/tasks.json"}}
		if synced {
			want[0][0] = "~/alice/home/_tasks/tasks.json"
		}
		if got := landings(); !reflect.DeepEqual(got, want) {
			t.Errorf("synced %v: landed %q, want %q", synced, got, want)
		}
	}
}

// A file that both gains and loses tasks in a write between owners (two
// tasks swap files) is named once before the barrier, with both, and
// once after it, with its own alone; so it is too in one owner's files
// (a swap has no safe order of one write per file: killed between the
// two, a task would be in neither). Where no file both gains and loses
// (a task moved to another list of one owner's), no barrier: each file
// is named once, the loss after the gain.
func TestAFileThatGainsAndLosesIsNamedOncePerSegment(t *testing.T) {
	f := newStore(t, "alice", "bob")
	if err := durableMovesWrite(f, []*Task{task("s1", taskmodel.SharedOwner(), ""), task("a1", taskmodel.UserOwner("alice"), "")}, nil); err != nil {
		t.Fatal(err)
	}
	landings := durableMovesLandings(f)
	if err := durableMovesWrite(f, []*Task{task("s1", taskmodel.UserOwner("alice"), ""), task("a1", taskmodel.SharedOwner(), "")}, nil); err != nil {
		t.Fatal(err)
	}
	want := []string{"main/_tasks/tasks.json", "~/alice/home/_tasks/tasks.json durable", "main/_tasks/tasks.json", "~/alice/home/_tasks/tasks.json durable"}
	if got := landings(); len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Fatalf("swapped: landed %q, want %q", got, want)
	}
	if got := f.ids(t, "main/_tasks/tasks.json"); !reflect.DeepEqual(got, []string{"a1"}) {
		t.Errorf("the shared file holds %v", got)
	}
	if got := f.ids(t, "~/alice/home/_tasks/tasks.json"); !reflect.DeepEqual(got, []string{"s1"}) {
		t.Errorf("alice's file holds %v", got)
	}
	// One owner's: o1 to the list shop and s2 from it, the barrier.
	if err := durableMovesWrite(f, []*Task{task("o1", taskmodel.SharedOwner(), ""), in("shop", task("s2", taskmodel.SharedOwner(), ""))}, nil); err != nil {
		t.Fatal(err)
	}
	n := len(landings())
	if err := durableMovesWrite(f, []*Task{in("shop", task("o1", taskmodel.SharedOwner(), "")), task("s2", taskmodel.SharedOwner(), "")}, nil); err != nil {
		t.Fatal(err)
	}
	if got, want := landings()[n], []string{"main/_tasks/tasks.json", "main/_tasks/lists/shop/tasks.json durable", "main/_tasks/tasks.json", "main/_tasks/lists/shop/tasks.json"}; !reflect.DeepEqual(got, want) {
		t.Errorf("swapped in one owner's files: landed %q, want %q", got, want)
	}
	// o1 back from shop alone: shop only loses (left empty, removed), no
	// barrier.
	if err := durableMovesWrite(f, []*Task{task("o1", taskmodel.SharedOwner(), ""), task("s2", taskmodel.SharedOwner(), "")}, nil); err != nil {
		t.Fatal(err)
	}
	if got := landings()[n+1]; !reflect.DeepEqual(got, []string{"main/_tasks/tasks.json", "main/_tasks/lists/shop/tasks.json removed"}) {
		t.Errorf("moved in one owner's files: landed %q", got)
	}
}

// A removal in a write between owners is the write's last barrier: a
// sync of its folder that fails fails the write, taken back whole (the
// task back in its old file, none in the new), never an uncommitted
// write that says nothing of a removal not on disk.
func TestAFailedSyncOfARemovalFailsTheMove(t *testing.T) {
	tasksFilesOnDiskOnly(t, "a folder sync that fails (atomicfile.SyncFile); a SQLite landing is one transaction")
	f := newStore(t, "alice", "bob")
	if err := durableMovesWrite(f, []*Task{task("s1", taskmodel.SharedOwner(), "")}, []*Task{task("m1", taskmodel.SharedOwner(), "2026-03-01T10:00:00")}); err != nil {
		t.Fatal(err)
	}
	broken := errors.New("disk gone")
	was := atomicfile.SyncFile
	var once atomic.Bool // the barrier's sync fails, the take-back's goes through
	atomicfile.SyncFile = func(file *os.File) error {
		if st, err := file.Stat(); err == nil && st.IsDir() && file.Name() == filepath.Join(f.root, "main/_tasks") && once.CompareAndSwap(false, true) {
			return broken
		}
		return nil
	}
	t.Cleanup(func() { atomicfile.SyncFile = was })
	err := durableMovesWrite(f, []*Task{task("s1", taskmodel.SharedOwner(), "")}, []*Task{task("m1", taskmodel.UserOwner("alice"), "2026-03-01T10:00:00")})
	if !errors.Is(err, broken) || errors.Is(err, storage.ErrNotCommitted) {
		t.Errorf("the move: %v, want %v, nothing written", err, broken)
	}
	if got := f.text(t, "main/_tasks/closed-2026-03.json"); !strings.Contains(got, `"m1"`) {
		t.Errorf("the shared archive lost the task: %q", got)
	}
	if got := f.text(t, "~/alice/home/_tasks/closed-2026-03.json"); got != "" {
		t.Errorf("alice's archive stayed: %q", got)
	}
}

// A sync that fails fails the move, and the task stays in its old file.
func TestAFailedSyncFailsAMove(t *testing.T) {
	tasksFilesOnDiskOnly(t, "a sync that fails (atomicfile.SyncFile); a SQLite landing is one transaction")
	f := newStore(t, "alice", "bob")
	if err := durableMovesWrite(f, []*Task{task("s1", taskmodel.SharedOwner(), ""), task("m1", taskmodel.SharedOwner(), ""), task("a1", taskmodel.UserOwner("alice"), "")}, nil); err != nil {
		t.Fatal(err)
	}
	broken := errors.New("disk gone")
	durableMovesSyncs(t, f, broken)
	err := durableMovesWrite(f, []*Task{task("s1", taskmodel.SharedOwner(), ""), task("m1", taskmodel.UserOwner("alice"), ""), task("a1", taskmodel.UserOwner("alice"), "")}, nil)
	if !errors.Is(err, broken) {
		t.Errorf("the move: %v, want %v", err, broken)
	}
	if got := f.text(t, "main/_tasks/tasks.json"); !strings.Contains(got, `"m1"`) {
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
// tag on a shared task and one of alice's) has no barrier: no order to
// keep. A task moved from the shared tasks to alice's has its barrier
// after her file all the same.
func TestASyncedWriteOfTwoOwnersHasABarrierOnlyForAMove(t *testing.T) {
	f := newStore(t, "alice", "bob")
	f.Synced = func() bool { return true }
	s1, a1, m1 := task("s1", taskmodel.SharedOwner(), ""), task("a1", taskmodel.UserOwner("alice"), ""), task("m1", taskmodel.SharedOwner(), "")
	if durableMovesWrite(f, []*Task{s1, a1, m1}, nil) != nil {
		t.Fatal("the first write failed")
	}
	landings := durableMovesLandings(f)
	s1, a1 = task("s1", taskmodel.SharedOwner(), ""), task("a1", taskmodel.UserOwner("alice"), "")
	s1.Title, a1.Title = "tagged", "tagged"
	if err := durableMovesWrite(f, []*Task{s1, a1, m1}, nil); err != nil {
		t.Fatal(err)
	}
	if err := durableMovesWrite(f, []*Task{s1, a1, task("m1", taskmodel.UserOwner("alice"), "")}, nil); err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"main/_tasks/tasks.json", "~/alice/home/_tasks/tasks.json"}, {"~/alice/home/_tasks/tasks.json durable", "main/_tasks/tasks.json durable"}}
	if got := landings(); !reflect.DeepEqual(got, want) {
		t.Errorf("landed %q, want %q", got, want)
	}
}

// With ZONE_SYNC on, a folder sync that fails before the shared file
// loses a moved task fails the move, and the task stays in its old file.
func TestAFailedFolderSyncFailsASyncedMove(t *testing.T) {
	tasksFilesOnDiskOnly(t, "a folder sync that fails (atomicfile.SyncFile); a SQLite landing is one transaction")
	f := newStore(t, "alice", "bob")
	f.Synced = func() bool { return true }
	if err := durableMovesWrite(f, []*Task{task("s1", taskmodel.SharedOwner(), ""), task("m1", taskmodel.SharedOwner(), ""), task("a1", taskmodel.UserOwner("alice"), "")}, nil); err != nil {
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
	err := durableMovesWrite(f, []*Task{task("s1", taskmodel.SharedOwner(), ""), task("m1", taskmodel.UserOwner("alice"), ""), task("a1", taskmodel.UserOwner("alice"), "")}, nil)
	if !errors.Is(err, broken) {
		t.Errorf("the move: %v, want %v", err, broken)
	}
	if got := f.text(t, "main/_tasks/tasks.json"); !strings.Contains(got, `"m1"`) {
		t.Errorf("the shared file lost the task: %q", got)
	}
}
