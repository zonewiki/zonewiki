package taskfiles

import (
	"context"
	"errors"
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
// (madeInPartErr, ended called first, as the sequence becomes an open
// one) where an earlier part is in place, else refused whole.
type crossReadLander struct {
	f                *fixture
	between          func(part []storage.Write)
	refuse, takeBack int
	ended            func()
}

func (c *crossReadLander) Land(_ string, message commitwords.Subject, _ PartWords, _ Touches, l storage.Landing) (storage.Landed, error) {
	var written []string
	stop := func() (storage.Landed, error) {
		if len(written) == 0 {
			return storage.Landed{}, storage.ErrChanged
		}
		if c.ended != nil {
			c.ended()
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
// open moves *moves (none: the landing in progress is no open one), its
// landings through c.
func crossReadStore(t *testing.T) (*fixture, *crossReadLander, *[]OpenMove) {
	f := newStore(t, "alice")
	f.put(t, crossReadShared, `[{"id":"a","title":"A"},{"id":"x","title":"X"}]`)
	moves := new([]OpenMove)
	f.OpenMoves = func() ([]OpenMove, error) { return slices.Clone(*moves), nil }
	c := &crossReadLander{f: f}
	f.Land = c.Land
	return f, c, moves
}

// crossReadSeen: what the reads of f show, each copy as "id@rel" and
// sorted: Open's and All's (by whose the task is), and each file's
// lenient read; and how many files Open looked at.
func crossReadSeen(f *fixture) (string, int64) {
	var out []string
	before := f.Looked()
	open := f.Open(asker.User("alice"))
	looked := f.Looked() - before
	for name, tasks := range map[string][]*Task{"open": open, "all": f.All(asker.User("alice"))} {
		for _, t := range tasks {
			out = append(out, name+":"+t.ID+"@"+t.Owner.String())
		}
	}
	for _, rel := range []string{crossReadShared, crossReadAlice} {
		for _, t := range f.ReadLenient(filepath.Join(f.root, filepath.FromSlash(rel))) {
			out = append(out, "file:"+t.ID+"@"+rel)
		}
	}
	slices.Sort(out)
	return strings.Join(out, " "), looked
}

// crossReadWant: crossReadSeen's words where a is shared and x is
// where's (Owner and file), each once.
func crossReadWant(where Owner) string {
	rel := map[bool]string{true: crossReadShared, false: crossReadAlice}[where == taskmodel.SharedOwner()]
	out := []string{"file:a@" + crossReadShared, "file:x@" + rel}
	for _, n := range []string{"open", "all"} {
		out = append(out, fmt.Sprintf("%s:a@%s", n, taskmodel.SharedOwner()), fmt.Sprintf("%s:x@%s", n, where))
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// crossReadPlaces: whether the part puts a text at rel.
func crossReadPlaces(part []storage.Write, rel string) bool {
	return slices.ContainsFunc(part, func(w storage.Write) bool { return w.Rel == rel && w.Text != nil })
}

// crossReadOnce: seen (crossReadSeen) shows a and x once each, in one
// place or the other, by every read.
func crossReadOnce(t *testing.T, seen string) {
	t.Helper()
	if seen != crossReadWant(taskmodel.SharedOwner()) && seen != crossReadWant(taskmodel.UserOwner("alice")) {
		t.Errorf("a read while the landing is in progress: %s", seen)
	}
}

// crossReadMove: x moved from the shared file to alice's (made private).
func crossReadMove(f *fixture) error {
	return durableMovesWrite(f, []*Task{task("a", taskmodel.SharedOwner(), ""), task("x", taskmodel.UserOwner("alice"), "")}, nil)
}

// A task moved across stores, read between the parts of its landing
// (its new file placed, its old one not yet), is read once, in its new
// file, by Open, All and each file's read, looking at no file more often
// than after the landing; where the gain is taken back, once, in its
// old file; where the landing ends in part (the loss refused) and the
// sequence is an open one, once, in its new file, between the parts and
// after.
func TestCrossReadAMovingTaskIsReadOnce(t *testing.T) {
	alice := taskmodel.UserOwner("alice")
	for _, c := range []struct {
		name             string
		refuse, takeBack int
		between, after   Owner
	}{
		{"landed whole", 0, 0, alice, alice},
		{"the gain taken back", 0, 2, taskmodel.SharedOwner(), taskmodel.SharedOwner()},
		{"ended in part", 3, 0, alice, alice},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, l, moves := crossReadStore(t)
			l.refuse, l.takeBack = c.refuse, c.takeBack
			l.ended = func() { // the gain in place: the sequence's open move hides the old copy
				if c.refuse == 0 {
					return
				}
				*moves = []OpenMove{{ID: "s1", Placed: []string{crossReadAlice}, Open: []string{crossReadShared}, Pending: []string{crossReadShared}, Moved: []string{"x"}}}
			}
			var between string
			var lookedBetween int64
			l.between = func(part []storage.Write) {
				seen, looked := crossReadSeen(f)
				crossReadOnce(t, seen)
				if crossReadPlaces(part, crossReadAlice) {
					between, lookedBetween = seen, looked
				}
			}
			err := crossReadMove(f)
			if c.refuse == 0 && c.takeBack == 0 && err != nil {
				t.Fatal(err)
			}
			if want := crossReadWant(c.between); between != want {
				t.Errorf("between the parts: %s\nwant %s", between, want)
			}
			after, lookedAfter := crossReadSeen(f)
			if want := crossReadWant(c.after); after != want {
				t.Errorf("after the landing (%v): %s\nwant %s", err, after, want)
			}
			if lookedBetween != lookedAfter {
				t.Errorf("Open looked at %d files between the parts, %d after", lookedBetween, lookedAfter)
			}
		})
	}
}

// A file that a move takes away whole (alice's month file, its one
// closed task x going to the shared month file), read between the
// parts, shows x once, in the shared file, by All and each file's read;
// once landed it is gone. A move between the files of one owner (x
// closed: the shared open file to its closed one) is no landing across
// stores, and leaves no task hidden by it (live).
func TestCrossReadAFileRemovedWholeAndOneOwnerUnchanged(t *testing.T) {
	const aliceMonth, sharedMonth = "~/alice/home/_tasks/closed-2026-03.json", "main/_tasks/closed-2026-03.json"
	f := newStore(t, "alice")
	f.put(t, crossReadShared, `[{"id":"a","title":"A"}]`)
	f.put(t, aliceMonth, `[{"id":"x","title":"X","closed_at":"2026-03-02T10:00:00"}]`)
	f.OpenMoves = func() ([]OpenMove, error) { return nil, nil }
	l := &crossReadLander{f: f}
	f.Land = l.Land
	seen := func() string {
		var out []string
		for _, x := range f.All(asker.User("alice")) {
			out = append(out, "all:"+x.ID+"@"+x.Owner.String())
		}
		for _, rel := range []string{aliceMonth, sharedMonth} {
			for _, x := range f.ReadLenient(filepath.Join(f.root, filepath.FromSlash(rel))) {
				out = append(out, "file:"+x.ID+"@"+rel)
			}
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	var reads []string
	l.between = func([]storage.Write) { reads = append(reads, seen()) }
	closedX := task("x", taskmodel.SharedOwner(), "2026-03-02T10:00:00")
	if err := durableMovesWrite(f, []*Task{task("a", taskmodel.SharedOwner(), "")}, []*Task{closedX}); err != nil {
		t.Fatal(err)
	}
	old := fmt.Sprintf("all:a@%s all:x@%s file:x@%s", taskmodel.SharedOwner(), taskmodel.UserOwner("alice"), aliceMonth)
	moved := fmt.Sprintf("all:a@%s all:x@%s file:x@%s", taskmodel.SharedOwner(), taskmodel.SharedOwner(), sharedMonth)
	if len(reads) < 2 || reads[len(reads)-2] != moved {
		t.Errorf("between the parts: %q\nwant the last but one %s", reads, moved)
	}
	for _, r := range reads {
		if r != old && r != moved {
			t.Errorf("a read while the landing is in progress: %s", r)
		}
	}
	if _, err := f.read(aliceMonth); err == nil {
		t.Error("alice's month file is still there")
	}
	var live []map[string]map[string]bool
	l.between = func([]storage.Write) {
		f.moves.mu.Lock()
		live = append(live, f.moves.live)
		f.moves.mu.Unlock()
	}
	if err := durableMovesWrite(f, []*Task{task("a", taskmodel.SharedOwner(), ""), task("y", taskmodel.SharedOwner(), "")}, nil); err != nil {
		t.Fatal(err)
	}
	if err := durableMovesWrite(f, []*Task{task("a", taskmodel.SharedOwner(), "")}, []*Task{closedX, task("y", taskmodel.SharedOwner(), "2026-05-01T10:00:00")}); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(live, func(l map[string]map[string]bool) bool { return l != nil }) {
		t.Errorf("a move within one owner's files left %v live", live)
	}
}

// An undo of a task move (content's ApplyUndo: PlanBothLocked, landed
// by its caller, then Settle), x back from alice's file to the shared
// one, read between its parts sees x once, in the shared file; and so
// does a reader once the landing has ended in part and Settle has run,
// before the write's Unlock, though the open moves it was told between
// the parts (the sequence live, no open one) lacked the sequence: they
// are asked again with live forgotten, never one without the other.
func TestCrossReadAnUndoWhileItLandsAndAfterItEndedInPart(t *testing.T) {
	for _, refuse := range []int{0, 2} {
		t.Run(fmt.Sprint("refuse part ", refuse), func(t *testing.T) {
			f := newStore(t, "alice")
			f.put(t, crossReadShared, `[{"id":"a","title":"A"}]`)
			f.put(t, crossReadAlice, `[{"id":"x","title":"X"}]`)
			var moves []OpenMove
			f.OpenMoves = func() ([]OpenMove, error) { return slices.Clone(moves), nil }
			l := &crossReadLander{f: f, refuse: refuse}
			l.ended = func() {
				moves = []OpenMove{{ID: "s1", Placed: []string{crossReadShared}, Open: []string{crossReadAlice}, Pending: []string{crossReadAlice}, Moved: []string{"x"}}}
			}
			var between string
			l.between = func(part []storage.Write) {
				seen, _ := crossReadSeen(f)
				crossReadOnce(t, seen)
				if crossReadPlaces(part, crossReadShared) && between == "" {
					between = seen
				}
			}
			want := crossReadWant(taskmodel.SharedOwner())
			f.lockRead("alice")
			tl, err := f.PlanBothLocked(asker.User("alice"), []*Task{task("a", taskmodel.SharedOwner(), ""), task("x", taskmodel.SharedOwner(), "")}, nil)
			if err != nil {
				f.Unlock()
				t.Fatal(err)
			}
			d, err := l.Land("alice", "Undo", nil, tl.Touched, storage.Landing{Writes: tl.Writes, Expect: tl.Expect, Placing: tl.Placing})
			if refuse == 0 && err != nil || refuse != 0 && !errors.Is(err, storage.ErrChanged) {
				t.Errorf("the landing: %v", err)
			}
			tl.Settle(d, err)
			settled, _ := crossReadSeen(f)
			f.Unlock()
			if between != want {
				t.Errorf("between the parts: %s\nwant %s", between, want)
			}
			if settled != want {
				t.Errorf("settled, before Unlock: %s\nwant %s", settled, want)
			}
			if after, _ := crossReadSeen(f); after != want {
				t.Errorf("after Unlock: %s\nwant %s", after, want)
			}
		})
	}
}

// A task a landing writes into two files (a malformed write) has no one
// file it goes into: live hides neither copy.
func TestCrossReadATaskWrittenIntoTwoFilesHidesNeither(t *testing.T) {
	x := task("x", taskmodel.SharedOwner(), "")
	tl := &taskLanding{last: map[string][]*Task{crossReadShared: {x}, crossReadAlice: {x}, "main/_tasks/closed.json": nil}}
	if rel, ok := tl.into("x"); ok {
		t.Errorf("x goes into %s", rel)
	}
	tl.last[crossReadAlice] = nil
	if rel, ok := tl.into("x"); !ok || rel != crossReadShared {
		t.Errorf("x goes into %q, %v; want %s", rel, ok, crossReadShared)
	}
}
