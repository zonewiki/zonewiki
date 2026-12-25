package taskfiles

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// countedFiles: a store whose listings are counted in n; the n-th, where
// fails says so, is an error: it lists nothing, or with skips all but the
// lists' folders.
type countedFiles struct {
	storage.Files
	n     *int
	fails func(n int) bool
	skips bool
}

func (c countedFiles) Entries(ctx context.Context, in storage.Scope, see func(storage.Entry) bool) error {
	*c.n++
	if c.fails == nil || !c.fails(*c.n) {
		return c.Files.Entries(ctx, in, see)
	}
	if c.skips {
		if err := c.Files.Entries(ctx, in, func(e storage.Entry) bool { return strings.Contains(e.Rel, "/lists/") || see(e) }); err != nil {
			return err
		}
	}
	return errors.New("can't list")
}

// counted: f's listings go through c from here on.
func (f *fixture) counted(c countedFiles) {
	files := f.Storage
	f.Storage = func() storage.Files { c.Files = files(); return c }
}

// editCase: an edit of the task id.
func editCase(id string) partCase {
	return partCase{name: "an edit of " + id, ids: []string{id}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		retitle(a, c, id)
		return a, c
	}}
}

// lost: the tasks of the wiki's files before r that no file holds after it.
func (r partRun) lost() []string {
	var out []string
	for id := range r.before.tasks {
		if len(r.after.tasks[id]) == 0 {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// Whichever listing of a write fails, from its read on, that one alone or
// every one from there on: the write is refused with nothing changed, or
// leaves the files as it does where none fails; a start's filing leaves each
// owner's so, and a write by id after a month ended each file it writes (what
// waits to be filed waits on).
func TestAWriterLosesNothingWhicheverListingFails(t *testing.T) {
	n, k := 0, 0
	faults := map[string]countedFiles{
		"alone":                       {fails: func(n int) bool { return n == k }},
		"from there on":               {fails: func(n int) bool { return n >= k }},
		"alone, the lists' left out":  {fails: func(n int) bool { return n == k }, skips: true},
		"all on, the lists' left out": {fails: func(n int) bool { return n >= k }, skips: true},
	}
	for _, c := range append(slices.Clone(partCases), editCase("i1"), editCase("c1"), editCase("a1")) {
		for _, all := range []bool{false, true} {
			if c.start && all {
				continue
			}
			whole := c.run(t, all, 0, partKill)
			if whole.err != nil {
				t.Fatalf("%s: %v", c.name, whole.err)
			}
			for fault, files := range faults {
				files.n = &n
				broken := c
				broken.hand = func(t *testing.T, f *fixture) { f.counted(files) }
				broken.change = func(f *fixture, a, cl []*Task) ([]*Task, []*Task) {
					for _, id := range c.ids {
						if !slices.ContainsFunc(slices.Concat(a, cl), func(x *Task) bool { return x.ID == id }) {
							return a, cl // not found: written as read
						}
					}
					return c.change(f, a, cl)
				}
				for k, n = 1, 1; n >= k; k++ {
					n = 0
					r := broken.run(t, all, 0, partKill)
					unchanged := maps.Equal(r.after.bytes, r.before.bytes)
					ok := unchanged && r.err != nil || r.err == nil && maps.Equal(r.after.bytes, whole.after.bytes)
					if c.start || !c.now.IsZero() && !all && r.err == nil && len(changedFiles(r)) > 0 {
						ok = !slices.ContainsFunc(changedFiles(r), func(rel string) bool { return r.after.bytes[rel] != whole.after.bytes[rel] })
					}
					if !ok || len(r.lost()) > 0 {
						t.Errorf("%s (every task read: %v), listing %d fails %s: err %v, changed %q, lost %q", c.name, all, k, fault, r.err, changedFiles(r), r.lost())
					}
				}
			}
		}
	}
}

// Files made by hand between a write's read and its plan stay as they are:
// the write goes through beside them, or is refused where it puts a task there
// (or, by id, joins it to a closed file's).
func TestAFolderMadeAfterTheReadIsKept(t *testing.T) {
	shared := taskmodel.SharedOwner()
	for _, c := range []struct {
		file, id, list string // the file made; the task moved to its list ("": o1 edited)
		joins          bool   // by id the task is put beside the file's
	}{
		{file: "lists/new/tasks.json"},
		{file: "lists/new/closed.json"},
		{file: "lists/board/closed-2026-02.json"},
		{file: "lists/new/tasks.json", id: "o1", list: "new"},
		{file: "lists/new/closed.json", id: "c1", list: "new", joins: true},
		{file: "lists/new/closed-2026-03.json", id: "a1", list: "new", joins: true},
	} {
		for _, all := range []bool{false, true} {
			rel, made := "main/_tasks/"+c.file, ""
			change := editCase("o1")
			if c.id != "" {
				change = partCase{ids: []string{c.id}, change: func(f *fixture, a, cl []*Task) ([]*Task, []*Task) {
					moveTo(a, cl, c.id, shared, c.list)
					return a, cl
				}}
			}
			edit := change.change
			change.change = func(f *fixture, a, cl []*Task) ([]*Task, []*Task) {
				var closedAt string
				if strings.Contains(c.file, "closed") {
					closedAt = "2026-02-01T10:00:00"
				}
				text, err := taskmodel.Encode([]*Task{in("new", task("byhand", shared, closedAt))})
				if err != nil {
					t.Fatal(err)
				}
				made = text
				f.put(t, rel, text)
				return edit(f, a, cl)
			}
			r := change.run(t, all, 0, partKill)
			r.before.bytes[rel] = made
			refused := c.id != "" && (all || !c.joins)
			switch {
			case refused && (!errors.Is(r.err, ErrChanged) || !maps.Equal(r.before.bytes, r.after.bytes)):
				t.Errorf("%s, %s put there (every task read: %v): err %v, changed %q; want ErrChanged and nothing", c.file, c.id, all, r.err, changedFiles(r))
			case !refused && (r.err != nil || !r.after.in("byhand", shared) || len(r.lost()) > 0):
				t.Errorf("%s made, %q put there (every task read: %v): err %v, changed %q", c.file, c.id, all, r.err, changedFiles(r))
			case c.id == "" && r.after.bytes[rel] != made:
				t.Errorf("%s made (every task read: %v): changed", c.file, all)
			}
		}
	}
}

// The files of a space joined between a write's read and its plan stay as
// they are; a task put there refuses the write, to be made again.
func TestASpaceJoinedAfterTheReadIsKept(t *testing.T) {
	orchard := taskmodel.SpaceOwner("orchard")
	for _, moves := range []bool{false, true} {
		for _, all := range []bool{false, true} {
			c := editCase("o1")
			edit := c.change
			c.hand = func(t *testing.T, f *fixture) {
				f.putTasks(t, f.OpenPath(orchard), []*Task{task("tree", orchard, "")})
				f.putTasks(t, f.ClosedPath(orchard), []*Task{task("felled", orchard, "2026-06-01T10:00:00")})
			}
			c.change = func(f *fixture, a, cl []*Task) ([]*Task, []*Task) {
				f.Groups = func(asker.Asker) []string { return []string{"garden", "yard", "orchard"} }
				if moves {
					moveTo(a, cl, "o1", orchard, "")
				}
				return edit(f, a, cl)
			}
			r := c.run(t, all, 0, partKill)
			if moves && (!errors.Is(r.err, ErrChanged) || len(changedFiles(r)) > 0) {
				t.Errorf("a task put there (every task read: %v): err %v, changed %q; want ErrChanged and nothing", all, r.err, changedFiles(r))
			}
			if !moves && (r.err != nil || len(r.lost()) > 0 || len(changedFiles(r)) != 1) {
				t.Errorf("an edit elsewhere (every task read: %v): err %v, changed %q, lost %q", all, r.err, changedFiles(r), r.lost())
			}
		}
	}
}

// The right to write in a space given between a write's read and its plan:
// its files weren't looked at before they were read, so a hand edit since
// couldn't be told. The write is refused, to be made again.
func TestAWriteInASpaceWritableSinceTheReadIsRefused(t *testing.T) {
	for _, id := range []string{"g1", "gc"} {
		for _, all := range []bool{false, true} {
			c := editCase(id)
			edit := c.change
			c.reads = []Owner{garden}
			c.change = func(f *fixture, a, cl []*Task) ([]*Task, []*Task) {
				f.MayWrite = func(asker.Asker, ...Owner) error { return nil }
				return edit(f, a, cl)
			}
			r := c.run(t, all, 0, partKill)
			if !errors.Is(r.err, ErrChanged) || len(changedFiles(r)) > 0 {
				t.Errorf("%s (every task read: %v): err %v, changed %q; want ErrChanged and nothing", id, all, r.err, changedFiles(r))
			}
		}
	}
}

// A write lists each space's folders once, whatever it reads.
func TestAWriteListsEachSpaceOnce(t *testing.T) {
	n := 0
	open := editCase("o1")
	open.name, open.openOnly = "open tasks only", true
	open.change = func(f *fixture, _, _ []*Task) ([]*Task, []*Task) {
		n = 0
		a, err := f.ReadOpenStrict(asker.User("alice"))
		if err != nil {
			t.Fatal(err)
		}
		retitle(a, nil, "o1")
		return a, nil
	}
	ended := editCase("o1")
	ended.name, ended.now = "by id after a month ended", july
	refiled := editCase("o1")
	refiled.name, refiled.reads = "beside a space only read whose file is out of order", []Owner{garden}
	refiled.hand = gardenHand("", "tasks.json", doubledTask("n1", "", ""), doubledTask("n1", "", ""))
	for _, c := range []partCase{open, refiled, editCase("o1"), editCase("c1"), editCase("a1"), ended, {name: "a start's filing", start: true, now: july}} {
		hand := c.hand
		for _, all := range []bool{false, true} {
			if all && (c.start || c.openOnly) {
				continue
			}
			c.hand = func(t *testing.T, f *fixture) {
				if hand != nil {
					hand(t, f)
				}
				f.counted(countedFiles{n: &n})
			}
			n = 0
			r := c.run(t, all, 0, partKill)
			if r.err != nil || r.commits != 1 || n != 4 { // main's, alice's own, garden's, yard's
				t.Errorf("%s (every task read: %v): err %v, %d commits, %d listings, want 4", c.name, all, r.err, r.commits, n)
			}
		}
	}
}

// A write rests on one read: a second one under the same lock from what the
// first read is refused, whether the first landed or not, until it reads
// again.
func TestASecondWriteFromOneReadIsRefused(t *testing.T) {
	alice := asker.User("alice")
	for _, lands := range []bool{true, false} {
		f := newStore(t, "alice")
		open, closed := partSeed()
		f.write(t, "alice", open[:3], closed[:2], "Make")
		if !lands {
			land := f.Land
			f.Land = func(user string, message commitwords.Subject, in PartWords, tasks Touches, l storage.Landing) (storage.Landed, error) {
				f.Land = land
				return storage.Landed{}, storage.ErrChanged
			}
		}
		f.Lock()
		read := func() (a, c []*Task) {
			a, c, err := f.ReadForWriteLocked(alice)
			if err != nil {
				t.Fatal(err)
			}
			return a, c
		}
		a, c := read()
		retitle(a, c, "o1")
		if err := f.WriteBothLocked(alice, a, c, "First"); (err == nil) != lands {
			t.Errorf("the first (lands %v): %v", lands, err)
		}
		a[0].Title = "A third"
		if err := f.WriteBothLocked(alice, a, c, "Second"); !errors.Is(err, ErrChanged) {
			t.Errorf("the second (the first lands: %v): %v, want ErrChanged", lands, err)
		}
		a, c = read()
		retitle(a, c, "o2")
		if err := f.WriteBothLocked(alice, a, c, "Read again"); err != nil {
			t.Errorf("read again: %v", err)
		}
		f.Unlock()
	}
}

// A write whose tasks weren't read for it is refused, by each door, nothing
// changed: the tasks it leaves out may be ones its caller never saw. A read
// under an earlier lock, or before the lock was taken, is none: the files may
// have changed since.
func TestAWriteWithoutAReadIsRefused(t *testing.T) {
	alice := asker.User("alice")
	one := []*Task{in("board", task("o1", taskmodel.SharedOwner(), ""))}
	for door, write := range map[string]func(f *fixture) error{
		"open tasks": func(f *fixture) error { return f.WriteOpenLocked(alice, one, "Write") },
		"every task": func(f *fixture) error { return f.WriteBothLocked(alice, one, nil, "Write") },
		"planned":    func(f *fixture) error { _, err := f.PlanBothLocked(alice, one, nil); return err },
	} {
		for read, first := range map[string]func(f *fixture){
			"none":                  func(*fixture) {},
			"under an earlier lock": func(f *fixture) { f.lockRead("alice"); f.Unlock() },
			"before the lock":       func(f *fixture) { _, _, _ = f.ReadForWriteLocked(alice) },
		} {
			f, before := unlistedStore(t, func(*testing.T, *fixture) {})
			first(f)
			f.Lock()
			err := write(f)
			f.Unlock()
			if changed := f.changed(t, before); !errors.Is(err, errUnread) || len(changed) > 0 {
				t.Errorf("%s (read: %s): err %v, changed %q; want errUnread and nothing", door, read, err, changed)
			}
		}
	}
}

// After a read that failed a write has nothing to rest on, though a read
// before it under the same lock went well.
func TestAWriteAfterAReadThatFailedIsRefused(t *testing.T) {
	alice := asker.User("alice")
	for name, read := range map[string]func(f *fixture) error{
		"every task": func(f *fixture) error { _, _, err := f.ReadForWriteLocked(alice); return err },
		"by id":      func(f *fixture) error { _, _, err := f.ReadTaskForWriteLocked(alice, "o1"); return err },
		"open tasks": func(f *fixture) error { _, err := f.ReadOpenStrict(alice); return err },
	} {
		for _, before := range []bool{false, true} {
			c := editCase("o1")
			edit := c.change
			c.change = func(f *fixture, a, cl []*Task) ([]*Task, []*Task) {
				rel := f.relIn(openIn(f.dirOf(yard, "plots")))
				was := f.text(t, rel)
				if !before { // as if the failed one were the first
					f.Unlock()
					f.Lock()
				}
				f.put(t, rel, "not a task list")
				if err := read(f); !errors.Is(err, ErrCorrupt) {
					t.Errorf("%s: read, %v", name, err)
				}
				f.put(t, rel, was)
				return edit(f, a, cl)
			}
			if r := c.run(t, true, 0, partKill); !errors.Is(r.err, ErrChanged) || len(changedFiles(r)) > 0 {
				t.Errorf("%s (a read before it: %v): err %v, changed %q; want ErrChanged and nothing", name, before, r.err, changedFiles(r))
			}
		}
	}
}

// Closed tasks written after a read of the open ones alone are put beside
// those their files hold, which it didn't read.
func TestClosedTasksWrittenAfterAnOpenReadKeepTheOthers(t *testing.T) {
	closes := partCases[slices.IndexFunc(partCases, func(c partCase) bool { return c.name == "closed" })]
	c := closes
	c.change = func(f *fixture, _, _ []*Task) ([]*Task, []*Task) {
		f.Unlock()
		f.Lock()
		a, err := f.ReadOpenStrict(asker.User("alice"))
		if err != nil {
			t.Fatal(err)
		}
		return closes.change(f, a, nil)
	}
	r := c.run(t, false, 0, partKill)
	if want := closes.run(t, false, 0, partKill); r.err != nil || len(r.lost()) > 0 || !maps.Equal(r.after.bytes, want.after.bytes) {
		t.Errorf("err %v, changed %q, lost %q", r.err, changedFiles(r), r.lost())
	}
}
