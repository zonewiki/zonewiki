package taskfiles

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

const (
	crossReadShared = "main/_tasks/tasks.json"
	crossReadAlice  = "~/alice/home/_tasks/tasks.json"
)

// crossReadLander: a Land on the fixture's store that lands a landing
// as a sequence across stores does (store.LandSequence): one part per
// owner of its files, in the order of their first write (the gains
// first), each placed under a Placing of its own (the view held for
// that part alone, never across two), between(part) called after each
// part (k-th: 1-based) is placed or taken back. The part refuse is refused before
// its Placing; the part takeBack is placed under its Placing and
// restored before placed is called. Either ends the landing: in part
// (madeInPartErr) where an earlier part is in place, else refused whole.
type crossReadLander struct {
	f                *fixture
	between          func(part []storage.Write)
	refuse, takeBack int
}

func (c *crossReadLander) Land(_ string, message commitwords.Subject, _ PartWords, _ Touches, l storage.Landing) (storage.Landed, error) {
	var written []string
	stop := func() (storage.Landed, error) {
		if len(written) == 0 {
			return storage.Landed{}, storage.ErrChanged
		}
		return storage.Landed{Written: written}, madeInPartErr{storage.ErrChanged}
	}
	for k, part := range c.parts(l.Writes) {
		k++
		if k == c.refuse {
			return stop()
		}
		placed := func() {}
		if l.Placing != nil {
			if p := l.Placing(); p != nil {
				placed = p
			}
		}
		before := map[string]*string{}
		for _, w := range part {
			if text, err := c.f.read(w.Rel); err == nil {
				before[w.Rel] = &text
			} else {
				before[w.Rel] = nil
			}
		}
		d, err := c.f.lander.Land(context.Background(), storage.Landing{User: "alice", Message: string(message), Writes: part})
		if k == c.takeBack {
			for rel, text := range before {
				_ = TasksFilesByHand(c.f.lander, c.f.root, rel, text)
			}
		}
		placed()
		if err != nil {
			return storage.Landed{Written: written}, err
		}
		if c.between != nil {
			c.between(part)
		}
		if k == c.takeBack {
			return stop()
		}
		written = append(written, d.Written...)
	}
	return storage.Landed{Written: written}, nil
}

// parts: writes cut into rounds at their barriers (Durable), each
// round by the owner of the files, in the order of each owner's first
// write in it.
func (c *crossReadLander) parts(writes []storage.Write) [][]storage.Write {
	var out [][]storage.Write
	var keys []string
	by := map[string][]storage.Write{}
	end := func() {
		for _, k := range keys {
			out = append(out, by[k])
		}
		keys, by = nil, map[string][]storage.Write{}
	}
	for _, w := range writes {
		key := "-"
		if o, ok := c.f.FileOwner(w.Rel); ok {
			key = o.String()
		}
		if _, ok := by[key]; !ok {
			keys = append(keys, key)
		}
		by[key] = append(by[key], w)
		if w.Durable {
			end()
		}
	}
	end()
	return out
}

// crossReadStore: alice's store whose shared file holds a and x, its
// landings through c.
func crossReadStore(t *testing.T) (*fixture, *crossReadLander) {
	f := newStore(t, "alice")
	f.put(t, crossReadShared, `[{"id":"a","title":"A"},{"id":"x","title":"X"}]`)
	c := &crossReadLander{f: f}
	f.Land = c.Land
	return f, c
}

// crossReadSeen: what the reads of f show, each copy as "id@rel" and
// sorted: Open's and All's (by whose the task is), and each file's
// lenient read.
func crossReadSeen(f *fixture) string {
	var out []string
	for name, tasks := range map[string][]*Task{"open": f.Open(asker.User("alice")), "all": tasksRead(f.All(asker.User("alice")))} {
		for _, t := range tasks {
			out = append(out, name+":"+t.ID+"@"+t.Owner.String())
		}
	}
	for _, rel := range []string{crossReadShared, crossReadAlice} {
		for _, t := range tasksRead(f.ReadLenient(filepath.Join(f.root, filepath.FromSlash(rel)))) {
			out = append(out, "file:"+t.ID+"@"+rel)
		}
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// crossReadWant: crossReadSeen's words where a is shared and x is of each
// of where (Owner and file).
func crossReadWant(where ...Owner) string {
	out := []string{"file:a@" + crossReadShared}
	for _, n := range []string{"open", "all"} {
		out = append(out, fmt.Sprintf("%s:a@%s", n, taskmodel.SharedOwner()))
	}
	for _, o := range where {
		rel := map[bool]string{true: crossReadShared, false: crossReadAlice}[o.Shared()]
		out = append(out, "file:x@"+rel, fmt.Sprintf("open:x@%s", o), fmt.Sprintf("all:x@%s", o))
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// crossReadMove: x moved from the shared file to alice's (made private).
func crossReadMove(f *fixture) error {
	return durableMovesWrite(f, []*Task{task("a", taskmodel.SharedOwner(), ""), task("x", taskmodel.UserOwner("alice"), "")}, nil)
}

// crossReadUndo: an undo of a task move (content's ApplyUndo:
// PlanBothLocked, landed by its caller, then Settle), x from the shared file
// to alice's.
func crossReadUndo(f *fixture) error {
	f.lockRead("alice")
	defer f.Unlock()
	tl, err := f.PlanBothLocked(asker.User("alice"), []*Task{task("a", taskmodel.SharedOwner(), ""), task("x", taskmodel.UserOwner("alice"), "")}, nil)
	if err != nil {
		return err
	}
	d, err := f.Land("alice", "Undo", nil, tl.Touched, storage.Landing{Writes: tl.Writes, Expect: tl.Expect, Placing: tl.Placing})
	tl.Settle(d, err)
	return err
}

// A task moved across stores, read after each part of its landing by Open,
// All and each file's read, is where the files have it: in its old place (the
// first part only writes that file anew), in both places once
// its new file is placed, in the new one alone once its old one is, never in
// neither; in its old one alone where the gain was taken back; and in both for
// good where the landing ends in part (the loss refused): no copy is hidden.
func TestCrossReadAMovingTaskIsReadWhereItLies(t *testing.T) {
	main, alice := taskmodel.SharedOwner(), taskmodel.UserOwner("alice")
	old, both, moved := crossReadWant(main), crossReadWant(main, alice), crossReadWant(alice)
	for how, move := range map[string]func(*fixture) error{"a move": crossReadMove, "an undo": crossReadUndo} {
		for _, c := range []struct {
			name             string
			refuse, takeBack int
			between          []string
			after            string
		}{
			{"landed whole", 0, 0, []string{old, both, moved}, moved},
			{"the gain taken back", 0, 2, []string{old}, old},
			{"ended in part", 3, 0, []string{old, both}, both},
		} {
			t.Run(how+", "+c.name, func(t *testing.T) {
				f, l := crossReadStore(t)
				l.refuse, l.takeBack = c.refuse, c.takeBack
				var between []string
				l.between = func([]storage.Write) { between = append(between, crossReadSeen(f)) }
				if err := move(f); (err == nil) != (c.after == moved) {
					t.Errorf("the landing: %v", err)
				}
				if between = slices.Compact(between); !slices.Equal(between, c.between) {
					t.Errorf("after each part:\n%s\nwant\n%s", strings.Join(between, "\n"), strings.Join(c.between, "\n"))
				}
				if after := crossReadSeen(f); after != c.after {
					t.Errorf("after the landing: %s\nwant %s", after, c.after)
				}
			})
		}
	}
}

// A file that a move takes away whole (alice's month file, its one closed task
// x going to the shared month file) shows x, by All and each file's read, until
// it goes, and x is never in neither.
func TestCrossReadAFileRemovedWhole(t *testing.T) {
	const aliceMonth, sharedMonth = "~/alice/home/_tasks/closed-2026-03.json", "main/_tasks/closed-2026-03.json"
	f, l := crossReadStore(t)
	f.put(t, crossReadShared, `[{"id":"a","title":"A"}]`)
	f.put(t, aliceMonth, `[{"id":"x","title":"X","closed_at":"2026-03-02T10:00:00"}]`)
	seen := func() string {
		var out []string
		for _, x := range tasksRead(f.All(asker.User("alice"))) {
			out = append(out, x.ID+"@"+x.Owner.String())
		}
		for _, rel := range []string{aliceMonth, sharedMonth} {
			for _, x := range tasksRead(f.ReadLenient(filepath.Join(f.root, filepath.FromSlash(rel)))) {
				out = append(out, x.ID+"@"+rel)
			}
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	want := func(at ...string) string {
		slices.Sort(at)
		return strings.Join(at, " ")
	}
	main, alice := taskmodel.SharedOwner().String(), taskmodel.UserOwner("alice").String()
	moved := want("a@"+main, "x@"+main, "x@"+sharedMonth)
	var reads []string
	l.between = func([]storage.Write) { reads = append(reads, seen()) }
	if err := durableMovesWrite(f, []*Task{task("a", taskmodel.SharedOwner(), "")}, []*Task{task("x", taskmodel.SharedOwner(), "2026-03-02T10:00:00")}); err != nil {
		t.Fatal(err)
	}
	if got := []string{want("a@"+main, "x@"+main, "x@"+sharedMonth, "x@"+alice, "x@"+aliceMonth), moved}; !slices.Equal(slices.Compact(reads), got) {
		t.Errorf("after each part: %q\nwant %q", reads, got)
	}
	if _, err := f.read(aliceMonth); err == nil {
		t.Error("alice's month file is still there")
	}
}
