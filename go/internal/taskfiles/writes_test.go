package taskfiles

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/asker"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// A write changes, and commits, only the files whose tasks it changed, and
// the others it neither reads nor encodes: a change to an open task leaves
// the closed files alone, however large they are.
func TestAWriteSkipsTheFilesItLeavesAlone(t *testing.T) {
	f := newStore(t, "alice")
	var closed []*Task
	long := strings.Repeat("A long description, as tasks have them. ", 40)
	for i := range 6000 {
		at := time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC).AddDate(0, 0, i%880) // 2024-01 … 2026-05
		x := task("c"+strconv.Itoa(i), taskmodel.SharedOwner(), at.Format("2006-01-02T15:04:05"))
		x.Description, x.Tags = long, []string{"a", "b"}
		x.History = []taskmodel.HistoryEntry{{At: x.ClosedAt, Event: "done"}}
		closed = append(closed, x)
	}
	closed = append(closed, task("june", taskmodel.SharedOwner(), "2026-06-01T10:00:00"), task("hers", taskmodel.UserOwner("alice"), "2026-02-01T10:00:00"))
	f.write(t, "alice", []*Task{task("s1", taskmodel.SharedOwner(), ""), task("s2", taskmodel.SharedOwner(), ""), task("a1", taskmodel.UserOwner("alice"), "")}, closed, "Write")
	archives := append(f.Archives(taskmodel.SharedOwner()), f.ClosedPath(taskmodel.SharedOwner()), f.ArchivePath(taskmodel.UserOwner("alice"), "2026-02"))
	if len(archives) != 31 {
		t.Fatalf("%d closed files", len(archives))
	}
	if info, err := f.lander.Files().Stat(context.Background(), "main/_tasks/closed-2025-01.json"); err != nil || info.Size < 300_000 {
		t.Fatalf("a month's file isn't large: %v, %v", info, err)
	}
	// Each file's stamp, as the store gives it: another where it was
	// written (on the git store its inode and time; on SQLite its row's).
	stat := func() map[string]storage.Stamp {
		out := map[string]storage.Stamp{}
		for _, p := range archives {
			info, err := f.lander.Files().Stat(context.Background(), f.relIn(p))
			if err != nil {
				t.Fatal(err)
			}
			out[p] = info.At
		}
		return out
	}
	check := func(what string, before map[string]storage.Stamp, want ...string) {
		t.Helper()
		for p, at := range stat() {
			if at != before[p] {
				t.Errorf("%s: %s was written", what, p)
			}
		}
		if !reflect.DeepEqual(f.commits, want) {
			t.Errorf("%s: commits %q, want %q", what, f.commits, want)
		}
		f.commits = nil
	}
	// As written, and as read anew (another process's cache: none).
	for _, fresh := range []bool{false, true} {
		if fresh {
			f.ForgetParsed()
		}
		before := stat()
		f.commits = nil
		var read []*Task
		f.rewrite(t, "alice", "Retitle", func(active, closed []*Task) ([]*Task, []*Task) {
			active[1].Title += "!"
			read = closed
			return active, closed
		})
		check("a shared open task", before, "alice|Retitle|main/_tasks/tasks.json")
		// What the write was handed is what the files are known to hold.
		byPath := map[string][]*Task{}
		for _, x := range read {
			p := f.ClosedPath(x.Owner)
			if m := pastMonthOf(x, f.currentMonth()); m != "" {
				p = f.ArchivePath(x.Owner, m)
			}
			byPath[p] = append(byPath[p], x)
		}
		for _, p := range archives {
			if !f.holds(p, byPath[p]) {
				t.Errorf("%s isn't known to hold its tasks (fresh %v)", p, fresh)
			}
		}
		f.rewrite(t, "alice", "Hers", func(active, closed []*Task) ([]*Task, []*Task) {
			active[2].Title += "!"
			return active, closed
		})
		check("her open task", before, "alice|Hers|~/alice/home/_tasks/tasks.json")
		f.rewrite(t, "alice", "Nothing", func(active, closed []*Task) ([]*Task, []*Task) { return active, closed })
		check("nothing", before)
		f.Lock()
		active, err := f.ReadOpenStrict(asker.User("alice"))
		if err == nil {
			active[0].Title += "?"
			err = f.WriteOpenLocked(asker.User("alice"), active, "Open only")
		}
		f.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		check("the open tasks alone", before, "alice|Open only|main/_tasks/tasks.json")
	}
	// One closed task changes: its month's file, and no other.
	before := stat()
	f.rewrite(t, "alice", "Edit", func(active, closed []*Task) ([]*Task, []*Task) {
		i := slices.IndexFunc(closed, func(x *Task) bool { return x.ID == "c400" })
		closed[i].Title = "Edited"
		return active, closed
	})
	month := f.ArchivePath(taskmodel.SharedOwner(), "2025-02") // day 400 of 2024-01-01 on
	if !reflect.DeepEqual(f.commits, []string{"alice|Edit|main/_tasks/closed-2025-02.json"}) || !strings.Contains(f.text(t, "main/_tasks/closed-2025-02.json"), `"title": "Edited"`) {
		t.Errorf("a closed task's edit: %q", f.commits)
	}
	for p, at := range stat() {
		if (p == month) == (at == before[p]) {
			t.Errorf("%s: written %v", p, p != month)
		}
	}
}

// A file that is there but unreadable refuses the write: nothing is
// overwritten with a list that lacks its tasks.
func TestACorruptFileRefusesTheWrite(t *testing.T) {
	f := newStore(t)
	for _, text := range []string{"", "{", `{"not": "a list"}`} {
		f.put(t, "main/_tasks/tasks.json", text)
		f.Lock()
		_, _, err := f.ReadForWriteLocked(asker.User(""))
		f.Unlock()
		if !errors.Is(err, ErrCorrupt) {
			t.Errorf("%q read for a write: %v", text, err)
		}
		if _, err := f.ReadOpenStrict(asker.User("")); !errors.Is(err, ErrCorrupt) {
			t.Errorf("%q read strictly: %v", text, err)
		}
		if got := f.Open(asker.User("")); len(got) != 0 {
			t.Errorf("%q read for showing: %v", text, got)
		}
		if got := f.text(t, "main/_tasks/tasks.json"); got != text {
			t.Errorf("the file changed: %q", got)
		}
	}
	// A file that isn't there is an empty list, also for a write.
	f.drop(t, "main/_tasks/tasks.json")
	if got, err := f.ReadOpenStrict(asker.User("")); err != nil || len(got) != 0 {
		t.Errorf("no file: %v %v", got, err)
	}
}

// Every write asks who may write, and takes only tasks of the files it
// read for that user.
func TestWhoMayWrite(t *testing.T) {
	f := newStore(t, "alice", "bob", "carol")
	f.viewer = "carol"
	f.lockRead("bob")
	defer f.Unlock()
	for name, err := range map[string]error{
		"open": f.WriteOpenLocked(asker.User("carol"), []*Task{task("c", taskmodel.SharedOwner(), "")}, "x"),
		"both": f.WriteBothLocked(asker.User("carol"), []*Task{task("c", taskmodel.SharedOwner(), "")}, nil, "x"),
	} {
		if err == nil || err.Error() != "read only" {
			t.Errorf("a viewer's write (%s): %v", name, err)
		}
	}
	if err := f.WriteOpenLocked(asker.User("bob"), []*Task{task("a", taskmodel.UserOwner("alice"), "")}, "x"); err == nil || !strings.Contains(err.Error(), "alice") {
		t.Errorf("alice's task in bob's write: %v", err)
	}
	if len(f.commits) != 0 || f.text(t, "main/_tasks/tasks.json") != "" || f.text(t, "~/alice/home/_tasks/tasks.json") != "" {
		t.Errorf("something was written: %q", f.commits)
	}
	// Without users no one has files of their own.
	if got := newStore(t).Owners(asker.User("alice")); !reflect.DeepEqual(got, []Owner{taskmodel.SharedOwner()}) {
		t.Errorf("owners without users: %v", got)
	}
	if got := f.Owners(asker.User("alice")); !reflect.DeepEqual(got, []Owner{taskmodel.SharedOwner(), taskmodel.UserOwner("alice")}) {
		t.Errorf("alice's owners: %v", got)
	}
	if got := f.EveryOwner(); !reflect.DeepEqual(got, []Owner{taskmodel.SharedOwner(), taskmodel.UserOwner("alice"), taskmodel.UserOwner("bob"), taskmodel.UserOwner("carol")}) {
		t.Errorf("every owner: %v", got)
	}
}

// A write of one task reads the open tasks and, of the closed ones, the
// file that holds it: no other closed file is read, copied or written, so
// an archive that can't be read doesn't stop it, and what a file holds that
// the write didn't read is there afterwards.
func TestAWriteOfOneTaskReadsItsOwnFile(t *testing.T) {
	f := newStore(t, "alice")
	f.write(t, "alice", []*Task{in("shop", task("o1", taskmodel.SharedOwner(), "")), in("shop", task("o2", taskmodel.SharedOwner(), "")), task("i1", taskmodel.SharedOwner(), "")},
		[]*Task{in("shop", task("c-now", taskmodel.SharedOwner(), "2026-06-01T09:00:00")), in("shop", task("c-may", taskmodel.SharedOwner(), "2026-05-02T09:00:00")),
			in("shop", task("c-may2", taskmodel.SharedOwner(), "2026-05-03T09:00:00")), in("team", task("c-old", taskmodel.SharedOwner(), "2025-01-02T09:00:00"))}, "Write")
	f.put(t, "main/_tasks/lists/team/closed-2024-01.json", "not json")
	move := func(id string, closeIt bool, at string) func(active, closed []*Task) ([]*Task, []*Task) {
		return func(active, closed []*Task) ([]*Task, []*Task) {
			if closeIt {
				for i, x := range active {
					if x.ID == id {
						x.ClosedAt = at
						return slices.Delete(active, i, i+1), append(closed, x)
					}
				}
			} else {
				for i, x := range closed {
					if x.ID == id {
						x.ClosedAt = ""
						return append(active, x), slices.Delete(closed, i, i+1)
					}
				}
			}
			t.Fatalf("%s isn't there to move", id)
			return nil, nil
		}
	}
	// An open task changes: its file, and nothing of the closed ones.
	f.commits = nil
	f.one(t, "alice", "o1", "Retitle", func(active, closed []*Task) ([]*Task, []*Task) {
		if len(closed) != 0 {
			t.Errorf("closed tasks read for an open one: %v", ids(closed))
		}
		for _, x := range active {
			if x.ID == "o1" {
				x.Title = "Another"
			}
		}
		return active, closed
	})
	if want := []string{"alice|Retitle|main/_tasks/lists/shop/tasks.json"}; !reflect.DeepEqual(f.commits, want) {
		t.Errorf("commits %q, want %q", f.commits, want)
	}
	// It is completed: this month's file of its list takes it, beside what was there.
	f.commits = nil
	f.one(t, "alice", "o1", "Done", move("o1", true, "2026-06-01T10:00:00"))
	if got := f.ids(t, "main/_tasks/lists/shop/closed.json"); !reflect.DeepEqual(got, []string{"c-now", "o1"}) {
		t.Errorf("this month's closed tasks: %v", got)
	}
	if want := []string{"alice|Done|main/_tasks/lists/shop/closed.json main/_tasks/lists/shop/tasks.json"}; !reflect.DeepEqual(f.commits, want) {
		t.Errorf("commits %q, want %q", f.commits, want)
	}
	// A task of an archive changes: that archive, with its other task.
	f.commits = nil
	f.one(t, "alice", "c-may", "Retitle", func(active, closed []*Task) ([]*Task, []*Task) {
		if got := ids(closed); !reflect.DeepEqual(got, []string{"c-may", "c-may2"}) {
			t.Errorf("read for a task of May's archive: %v", got)
		}
		closed[0].Title = "Another"
		return active, closed
	})
	if want := []string{"alice|Retitle|main/_tasks/lists/shop/closed-2026-05.json"}; !reflect.DeepEqual(f.commits, want) {
		t.Errorf("commits %q, want %q", f.commits, want)
	}
	// It is reopened: out of its archive, which keeps the other; the last one out takes the file away.
	f.one(t, "alice", "c-may", "Reopen", move("c-may", false, ""))
	if got := f.ids(t, "main/_tasks/lists/shop/closed-2026-05.json"); !reflect.DeepEqual(got, []string{"c-may2"}) {
		t.Errorf("May's archive: %v", got)
	}
	f.one(t, "alice", "c-may2", "Reopen", move("c-may2", false, ""))
	if f.holdsAt(t, "main/_tasks/lists/shop/closed-2026-05.json") {
		t.Error("the emptied archive is still there")
	}
	if got := f.ids(t, "main/_tasks/lists/shop/tasks.json"); !reflect.DeepEqual(got, []string{"o2", "c-may", "c-may2"}) {
		t.Errorf("the open tasks: %v", got)
	}
	// Nothing else was touched, the file that can't be read included.
	if got := f.ids(t, "main/_tasks/lists/team/closed-2025-01.json"); !reflect.DeepEqual(got, []string{"c-old"}) {
		t.Errorf("another list's archive: %v", got)
	}
	if f.text(t, "main/_tasks/lists/team/closed-2024-01.json") != "not json" {
		t.Error("the unreadable archive was written")
	}
	// A task no file that can be read has may be in the unreadable one.
	f.Lock()
	_, closed, err := f.ReadTaskForWriteLocked(asker.User("alice"), taskmodel.TaskRef{ID: "nope"})
	f.Unlock()
	if !errors.Is(err, ErrCorrupt) || len(closed) != 0 {
		t.Errorf("a task that isn't found: %v, %v, want ErrCorrupt", ids(closed), err)
	}
	// A write that reads everything still refuses over the unreadable file.
	f.Lock()
	_, _, err = f.ReadForWriteLocked(asker.User("alice"))
	f.Unlock()
	if !errors.Is(err, ErrCorrupt) {
		t.Errorf("a full read beside an unreadable archive: %v", err)
	}
}

// A write of several tasks (a batch, a delete) reads the open tasks and the
// closed files that hold one of them, each once: no other closed file is
// read or written, so an archive that can't be read doesn't stop it.
func TestAWriteOfSeveralTasksReadsTheirFiles(t *testing.T) {
	f := newStore(t, "alice")
	f.write(t, "alice", []*Task{in("shop", task("o1", taskmodel.SharedOwner(), "")), task("i1", taskmodel.SharedOwner(), ""), task("mine", taskmodel.UserOwner("alice"), "")},
		[]*Task{in("shop", task("c-now", taskmodel.SharedOwner(), "2026-06-01T09:00:00")), in("shop", task("c-may", taskmodel.SharedOwner(), "2026-05-02T09:00:00")),
			in("shop", task("c-may2", taskmodel.SharedOwner(), "2026-05-03T09:00:00")), in("shop", task("c-apr", taskmodel.SharedOwner(), "2026-04-02T09:00:00")),
			in("team", task("c-old", taskmodel.SharedOwner(), "2025-01-02T09:00:00")), task("mine-old", taskmodel.UserOwner("alice"), "2025-03-02T09:00:00")}, "Write")
	f.put(t, "main/_tasks/lists/team/closed-2024-01.json", "not json")
	some := func(message string, named []string, want []string, change func(active, closed []*Task) ([]*Task, []*Task)) {
		t.Helper()
		f.commits = nil
		f.Lock()
		defer f.Unlock()
		set := map[string]bool{}
		for _, id := range named {
			set[id] = true
		}
		active, closed, err := f.ReadTasksForWriteLocked(asker.User("alice"), taskmodel.RefsOf(set))
		if err != nil {
			t.Fatal(err)
		}
		if got := ids(closed); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: closed tasks read %v, want %v", message, got, want)
		}
		active, closed = change(active, closed)
		if err := f.WriteBothLocked(asker.User("alice"), active, closed, commitwords.Subject(message)); err != nil {
			t.Fatal(err)
		}
	}
	retitle := func(named ...string) func(active, closed []*Task) ([]*Task, []*Task) {
		return func(active, closed []*Task) ([]*Task, []*Task) {
			for _, x := range slices.Concat(active, closed) {
				if slices.Contains(named, x.ID) {
					x.Title = "Another"
				}
			}
			return active, closed
		}
	}
	// Open tasks only, of two owners: no closed file is read.
	some("Open ones", []string{"o1", "mine"}, []string{}, retitle("o1", "mine"))
	if want := []string{"alice|Open ones|main/_tasks/lists/shop/tasks.json ~/alice/home/_tasks/tasks.json"}; !reflect.DeepEqual(f.commits, want) {
		t.Errorf("commits %q, want %q", f.commits, want)
	}
	// One that isn't found may be in the unreadable file: none is written.
	f.Lock()
	if _, _, err := f.ReadTasksForWriteLocked(asker.User("alice"), taskmodel.RefsOf(map[string]bool{"i1": true, "nope": true})); !errors.Is(err, ErrCorrupt) {
		t.Errorf("with one that isn't found: %v, want ErrCorrupt", err)
	}
	f.Unlock()
	// An open one, two of one archive and one of another owner's: each file
	// once, April's and the unreadable one not at all.
	some("Mixed", []string{"i1", "c-may", "c-may2", "mine-old"}, []string{"c-may", "c-may2", "mine-old"},
		retitle("i1", "c-may", "c-may2", "mine-old"))
	if want := []string{"alice|Mixed|main/_tasks/tasks.json main/_tasks/lists/shop/closed-2026-05.json ~/alice/home/_tasks/closed-2025-03.json"}; !reflect.DeepEqual(f.commits, want) {
		t.Errorf("commits %q, want %q", f.commits, want)
	}
	// Tasks of two files are deleted: both files written without them, and
	// the one left without a task removed.
	some("Delete", []string{"c-now", "c-may"}, []string{"c-now", "c-may", "c-may2"}, func(active, closed []*Task) ([]*Task, []*Task) {
		return active, slices.DeleteFunc(closed, func(x *Task) bool { return x.ID == "c-now" || x.ID == "c-may" })
	})
	if got := f.ids(t, "main/_tasks/lists/shop/closed-2026-05.json"); !reflect.DeepEqual(got, []string{"c-may2"}) {
		t.Errorf("May's archive: %v", got)
	}
	if f.holdsAt(t, "main/_tasks/lists/shop/closed.json") {
		t.Error("the list's emptied closed.json is still there")
	}
	// One is closed and one reopened in one write: this month's file takes
	// the one, the archive loses the other.
	some("Both ways", []string{"o1", "c-may2"}, []string{"c-may2"}, func(active, closed []*Task) ([]*Task, []*Task) {
		var a, c []*Task
		for _, x := range slices.Concat(active, closed) {
			switch x.ID {
			case "o1":
				x.ClosedAt = "2026-06-01T10:00:00"
				c = append(c, x)
			case "c-may2":
				x.ClosedAt = ""
				a = append(a, x)
			default:
				if x.ClosedAt == "" {
					a = append(a, x)
				} else {
					c = append(c, x)
				}
			}
		}
		return a, c
	})
	if got := f.ids(t, "main/_tasks/lists/shop/closed.json"); !reflect.DeepEqual(got, []string{"o1"}) {
		t.Errorf("this month's closed tasks: %v", got)
	}
	if got := f.ids(t, "main/_tasks/lists/shop/tasks.json"); !reflect.DeepEqual(got, []string{"c-may2"}) {
		t.Errorf("the open tasks: %v", got)
	}
	// What the writes didn't name is as it was.
	if got := f.ids(t, "main/_tasks/lists/shop/closed-2026-04.json"); !reflect.DeepEqual(got, []string{"c-apr"}) {
		t.Errorf("April's archive: %v", got)
	}
	if got := f.ids(t, "main/_tasks/lists/team/closed-2025-01.json"); !reflect.DeepEqual(got, []string{"c-old"}) {
		t.Errorf("another list's archive: %v", got)
	}
	if f.text(t, "main/_tasks/lists/team/closed-2024-01.json") != "not json" {
		t.Error("the unreadable archive was written")
	}
}

// Snapshot: the open tasks user sees and every closed one (this month's
// and the archives'), read together.
func (s *Store) Snapshot(user asker.Asker) (open, done []*Task) {
	s.view.RLock()
	defer s.view.RUnlock()
	return tasksRead(s.readOpen(user)), append(s.readClosed(user), s.readArchived(user, s.Owners(user))...)
}

// readClosed: the closed tasks user sees that are in closed.json: this
// month's (and, until the next write, an earlier month's); not one whose
// newer copy is in an open file of its owner's (twice).
func (s *Store) readClosed(user asker.Asker) []*Task {
	return eachOwner(s.Owners(user), func(o Owner) []*Task {
		tasks, _ := s.closedOf(user, o)
		if two := s.twice(user, o); two != nil {
			tasks = slices.DeleteFunc(tasks, func(t *Task) bool { open, ok := two[t.ID]; return ok && !open })
		}
		return tasks
	})
}

// A commit names the tasks its write changed (Commit's tasks, Touched): one
// made, changed, completed (from one file into another), moved to another
// list's or owner's files, deleted; not one whose file was written for
// another's sake, nor one that only went to its month's archive.
func TestACommitNamesTheTasksItChanged(t *testing.T) {
	f := newStore(t, "alice")
	f.write(t, "alice", []*Task{task("a", taskmodel.SharedOwner(), ""), task("b", taskmodel.SharedOwner(), ""), in("shop", task("c", taskmodel.SharedOwner(), ""))},
		[]*Task{task("d", taskmodel.SharedOwner(), "2026-06-01T09:00:00")}, "Write")
	if got := slices.Sorted(slices.Values(f.touched[0])); !reflect.DeepEqual(got, []string{"a", "b", "c", "d"}) {
		t.Errorf("made: %v", got)
	}
	last := func() []string { return f.touched[len(f.touched)-1] }
	f.one(t, "alice", "a", "Retitle", func(active, closed []*Task) ([]*Task, []*Task) {
		for _, x := range active {
			if x.ID == "a" {
				x.Title = "Another"
			}
		}
		return active, closed
	})
	if got := last(); !reflect.DeepEqual(got, []string{"a"}) {
		t.Errorf("one changed beside another in its file: %v", got)
	}
	f.one(t, "alice", "b", "Done and moved", func(active, closed []*Task) ([]*Task, []*Task) {
		var keep []*Task
		for _, x := range active {
			switch x.ID {
			case "b":
				x.ClosedAt = "2026-06-01T10:00:00"
				closed = append(closed, x)
				continue
			case "c":
				x.List, x.Owner = "", taskmodel.UserOwner("alice")
			}
			keep = append(keep, x)
		}
		return keep, closed
	})
	if got := slices.Sorted(slices.Values(last())); !reflect.DeepEqual(got, []string{"b", "c"}) {
		t.Errorf("completed, and moved to alice's files: %v", got)
	}
	f.rewrite(t, "alice", "Delete", func(active, closed []*Task) ([]*Task, []*Task) {
		return slices.DeleteFunc(active, func(x *Task) bool { return x.ID == "a" }), closed
	})
	if got := last(); !reflect.DeepEqual(got, []string{"a"}) {
		t.Errorf("deleted: %v", got)
	}
	// A month's end files d into its archive, changing nothing of it.
	n := len(f.touched)
	f.now = time.Date(2026, 7, 2, 12, 0, 0, 0, time.UTC)
	f.ArchiveOldClosed(f.EveryOwner(), archivedWords)
	if len(f.touched) != n+1 || len(last()) != 0 || !strings.Contains(f.text(t, "main/_tasks/closed-2026-06.json"), `"d"`) {
		t.Errorf("archived: %v, commits %q", f.touched[n:], f.commits)
	}
	// Nothing lingers for the next write after one that wasn't committed.
	f.Lock()
	active, _, err := f.ReadForWriteLocked(asker.User("alice"))
	if err == nil {
		active[0].Title = "Changed, not committed"
		_, err = f.writeLocked(asker.User("alice"), active, nil, false)
	}
	f.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if got := f.Touched(); len(got) != 0 {
		t.Errorf("left over: %v", got)
	}
}

// A task moved to another owner's files, nothing else of it changed (the
// owner isn't in the file, so Task.Same holds), is the write's: its
// commit names it (docs/spec/tasks.md, review 4g1 round 2 L5); the task
// beside it, its file written for its sake, isn't named.
func TestACommitNamesATaskMovedToAnotherOwnerAlone(t *testing.T) {
	f := newStore(t, "alice")
	f.write(t, "alice", []*Task{task("a", taskmodel.SharedOwner(), ""), task("b", taskmodel.SharedOwner(), "")}, nil, "Write")
	f.rewrite(t, "alice", "Move to alice", func(active, closed []*Task) ([]*Task, []*Task) {
		for _, x := range active {
			if x.ID == "a" {
				x.Owner = taskmodel.UserOwner("alice")
			}
		}
		return active, closed
	})
	if got := f.touched[len(f.touched)-1]; !reflect.DeepEqual(got, []string{"a"}) {
		t.Errorf("moved to alice's files alone: %v, want a", got)
	}
}

// CatchUp is asked before the first file of a write is written, with the
// files the write changes (not one it leaves as it is); a write that holds
// view already doesn't ask it.
func TestCatchUpComesBeforeTheWrite(t *testing.T) {
	f := newStore(t, "alice")
	f.lockRead("alice")
	err := f.WriteOpenLocked(asker.User("alice"), []*Task{task("s1", taskmodel.SharedOwner(), ""), task("a1", taskmodel.UserOwner("alice"), "")}, "Write")
	f.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	var log []string
	f.CatchUp = func(paths []string) error {
		for _, p := range paths {
			r, _ := filepath.Rel(f.root, p)
			log = append(log, "catch up "+filepath.ToSlash(r))
		}
		return nil
	}
	f.StopEach(func(path string) error {
		r, _ := filepath.Rel(f.root, path)
		log = append(log, "write "+filepath.ToSlash(r))
		return nil
	})
	changed := []*Task{task("s1", taskmodel.SharedOwner(), ""), {ID: "a1", Title: "Changed", Owner: taskmodel.UserOwner("alice")}}
	write := func(hold bool) error {
		f.lockRead("alice")
		defer f.Unlock()
		if hold {
			f.Hold()
		}
		return f.WriteOpenLocked(asker.User("alice"), changed, "Change")
	}
	if err := write(true); err != nil || slices.Contains(log, "catch up ~/alice/home/_tasks/tasks.json") || len(log) != 1 {
		t.Errorf("a held write: %v, %v", err, log)
	}
	changed[1] = &Task{ID: "a1", Title: "Changed again", Owner: taskmodel.UserOwner("alice")}
	log = nil
	if err := write(false); err != nil || !reflect.DeepEqual(log, []string{"catch up ~/alice/home/_tasks/tasks.json", "write ~/alice/home/_tasks/tasks.json"}) {
		t.Errorf("a write: %v, %v", err, log)
	}
}

// CatchUp is asked only of the files the write writes: not of one it plans
// that is left as it is, though the parsed files are forgotten (holds can't
// tell).
func TestCatchUpOnlyOfTheFilesWritten(t *testing.T) {
	f := newStore(t, "alice")
	f.lockRead("alice")
	err := f.WriteOpenLocked(asker.User("alice"), []*Task{task("s1", taskmodel.SharedOwner(), ""), task("a1", taskmodel.UserOwner("alice"), "")}, "Write")
	f.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	var asked []string
	f.CatchUp = func(paths []string) error {
		for _, p := range paths {
			r, _ := filepath.Rel(f.root, p)
			asked = append(asked, filepath.ToSlash(r))
		}
		return nil
	}
	f.ForgetParsed()
	f.lockRead("alice")
	err = f.WriteOpenLocked(asker.User("alice"), []*Task{task("s1", taskmodel.SharedOwner(), ""), {ID: "a1", Title: "Changed", Owner: taskmodel.UserOwner("alice")}}, "Change")
	f.Unlock()
	if err != nil || !reflect.DeepEqual(asked, []string{"~/alice/home/_tasks/tasks.json"}) {
		t.Errorf("caught up: %v, %v", err, asked)
	}
}

// A write that changes two files of one owner (closing a task takes it from
// the open file into the closed one) has both caught up, and no file it
// leaves as it is.
func TestCatchUpOfBothFilesOfOneOwner(t *testing.T) {
	f := newStore(t, "alice")
	f.lockRead("alice")
	err := f.WriteBothLocked(asker.User("alice"), []*Task{task("s1", taskmodel.SharedOwner(), ""), task("a1", taskmodel.UserOwner("alice"), "")}, nil, "Write")
	f.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	var asked []string
	f.CatchUp = func(paths []string) error {
		for _, p := range paths {
			r, _ := filepath.Rel(f.root, p)
			asked = append(asked, filepath.ToSlash(r))
		}
		return nil
	}
	f.ForgetParsed()
	closed := task("a1", taskmodel.UserOwner("alice"), time.Now().UTC().Format(time.RFC3339))
	f.lockRead("alice")
	err = f.WriteBothLocked(asker.User("alice"), []*Task{task("s1", taskmodel.SharedOwner(), "")}, []*Task{closed}, "Close")
	f.Unlock()
	slices.Sort(asked)
	want := []string{"~/alice/home/_tasks/closed.json", "~/alice/home/_tasks/tasks.json"}
	if err != nil || !reflect.DeepEqual(asked, want) {
		t.Errorf("caught up: %v, %v, want %v", err, asked, want)
	}
}
