package taskfiles

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// changedAt: a copy of garden's x1, in list, last changed at at; closed at
// closedAt ("" open).
func changedAt(list, closedAt, at string) *Task {
	x := doubledTask("x1", list, closedAt)
	x.History = []taskmodel.HistoryEntry{{At: at, Event: "created"}}
	return x
}

// A task open and in two of the closed files the write reads is weighed
// against the copy read last (oneOfTwo), so the files are read again in the
// write's order: this month's, the archives, the newest first, those of one
// month as the lists' folders come. Else the write beside it is refused.
func TestClosedFilesAreReadAgainInTheWritesOrder(t *testing.T) {
	const older, open, newer = "2026-01-01T00:00:00", "2026-01-02T00:00:00", "2026-01-03T00:00:00"
	type file struct{ list, name, closedAt string }
	for name, files := range map[string][2]file{
		"this month's, then an archive":  {{"beds", "closed.json", "2026-06-01T08:00:00"}, {"beds", "closed-2026-03.json", "2026-03-01T08:00:00"}},
		"a newer archive, then an older": {{"beds", "closed-2026-03.json", "2026-03-01T08:00:00"}, {"beds", "closed-2026-02.json", "2026-02-01T08:00:00"}},
		"another list's of the month":    {{"beds", "closed-2026-03.json", "2026-03-01T08:00:00"}, {"herbs", "closed-2026-03.json", "2026-03-01T08:00:00"}},
		"a later list's this month's":    {{"herbs", "closed.json", "2026-06-01T08:00:00"}, {"beds", "closed-2026-03.json", "2026-03-01T08:00:00"}},
	} {
		// Of the three copies the last file's is the newest, then the first's.
		for _, at := range [][2]string{{older, newer}, {newer, older}} {
			c := partCase{name: name, ids: []string{"p1", "k0", "k1"}, reads: []Owner{garden}, hand: func(t *testing.T, f *fixture) {
				gardenHand("beds", "tasks.json", changedAt("beds", "", open))(t, f)
				for i, h := range files {
					// k0, k1: what the write reads each file for.
					gardenHand(h.list, h.name, doubledTask([]string{"k0", "k1"}[i], h.list, h.closedAt), changedAt(h.list, h.closedAt, at[i]))(t, f)
				}
			}, change: func(f *fixture, a, cl []*Task) ([]*Task, []*Task) {
				if len(f.Store.read.closed) != 2 {
					t.Errorf("%s: read %v, not both files", name, f.Store.read.closed)
				}
				retitle(a, cl, "p1")
				return a, cl
			}}
			r := c.run(t, false, 0, partKill)
			if r.err != nil || r.commits != 1 || r.after.only(t, "p1").task.Title != "Another" || !maps.Equal(gardenBytes(r.before), gardenBytes(r.after)) {
				t.Errorf("%s, changed at %v: err %v, %d commits", name, at, r.err, r.commits)
			}
		}
	}
}

// A reader's own closed task moved into the space, in the place of one there
// of its id and text in an archive the write doesn't read, is a change of the
// space, though each file is to hold what a write that changes nothing would
// put there (a closed task beside it filed under another month).
func TestATaskMovedOntoItsLikeInASpaceOnlyReadIsRefused(t *testing.T) {
	const feb = "2026-02-01T08:00:00"
	c := partCase{name: "a move onto its like", ids: []string{"z", "m"}, reads: []Owner{garden}, hand: func(t *testing.T, f *fixture) {
		f.putTasks(t, archiveIn(f.dirOf(mine, "own"), "2026-02"), []*Task{doubledTask("z", "own", feb)})
		gardenHand("beds", "closed-2026-02.json", doubledTask("z", "beds", feb))(t, f)
		gardenHand("beds", "closed-2026-01.json", doubledTask("m", "beds", feb))(t, f)
	}, change: func(f *fixture, a, cl []*Task) ([]*Task, []*Task) {
		if read := f.Store.read.closed; !f.Store.read.every && (len(read) != 2 || slices.Contains(read, closedFile{archiveIn(f.dirOf(garden, "beds"), "2026-02"), garden})) {
			t.Errorf("read %v", read)
		}
		moveTo(a, cl, "z", garden, "beds")
		return a, cl
	}}
	for _, all := range []bool{false, true} {
		refusedWhole(t, c, "a closed task in another month's archive", all)
	}
}

// unlistedFiles: a store that can't list the folder of the list named, in
// whichever space has one.
type unlistedFiles struct {
	storage.Files
	list string
}

func (u unlistedFiles) Entries(ctx context.Context, in storage.Scope, see func(storage.Entry) bool) error {
	var left error
	err := u.Files.Entries(ctx, in, func(e storage.Entry) bool {
		if strings.Contains(e.Rel, "/"+u.list+"/") {
			left = errors.New("can't list " + u.list)
			return true
		}
		return see(e)
	})
	return cmp.Or(err, left)
}

// A list's last task taken away by who only reads the space, where the
// list's folder can't be listed once the write is planned, is refused: neither
// its plan nor that of a write that changes nothing has the list's file.
func TestARemovalIsRefusedWhereItsListCantBeListed(t *testing.T) {
	c := partCase{name: "a removal", ids: []string{"p1"}, reads: []Owner{garden}, hand: func(t *testing.T, f *fixture) {
		gardenHand("herbs", "tasks.json", doubledTask("h1", "herbs", ""))(t, f)
		gardenHand("", "tasks.json", doubledTask("n1", "", ""), doubledTask("n1", "", ""))(t, f)
	}, change: func(f *fixture, a, cl []*Task) ([]*Task, []*Task) {
		files := f.Storage()
		f.Storage = func() storage.Files { return unlistedFiles{files, "herbs"} }
		return slices.DeleteFunc(a, func(x *Task) bool { return x.ID == "h1" }), cl
	}}
	for _, all := range []bool{false, true} {
		refusedWhole(t, c, "a list that can't be listed", all)
	}
}

// So is the removal of a closed file's only task where that file can't be read
// once the write is planned.
func TestARemovalIsRefusedWhereItsClosedFileCantBeRead(t *testing.T) {
	alice := asker.User("alice")
	c := partCase{name: "a removal", ids: []string{"gc"}, reads: []Owner{garden}, change: func(f *fixture, a, cl []*Task) ([]*Task, []*Task) {
		rel := f.relIn(closedIn(f.dirOf(garden, "beds")))
		was := f.text(t, rel)
		f.put(t, rel, "not a task list")
		without := slices.DeleteFunc(slices.Clone(cl), func(x *Task) bool { return x.ID == "gc" })
		if _, err := f.writeLocked(alice, a, without, true); err == nil {
			t.Error("the removal went through")
		}
		f.put(t, rel, was)
		return a, cl
	}}
	for _, all := range []bool{false, true} {
		c.run(t, all, 0, partKill)
	}
}

// onceUnlisted: a store whose k-th listing fails, that one alone.
type onceUnlisted struct {
	storage.Files
	k, n *int
}

func (u onceUnlisted) Entries(ctx context.Context, in storage.Scope, see func(storage.Entry) bool) error {
	if *u.n++; *u.n == *u.k {
		return errors.New("can't list")
	}
	return u.Files.Entries(ctx, in, see)
}

// And where one listing of the space's folders alone fails, whichever it is,
// from the write's read on: a closed file nobody listed isn't a file without
// the task.
func TestARemovalIsRefusedWhicheverListingFails(t *testing.T) {
	for _, all := range []bool{false, true} {
		k := 1
		for n := 1; n >= k-1; k++ { // until the write lists less often than k
			n = 0
			c := partCase{name: "a removal", ids: []string{"gc"}, reads: []Owner{garden}, hand: func(t *testing.T, f *fixture) {
				gardenHand("", "tasks.json", doubledTask("n1", "", ""), doubledTask("n1", "", ""))(t, f)
				files := f.Storage()
				f.Storage = func() storage.Files { return onceUnlisted{files, &k, &n} }
			}, change: func(f *fixture, a, cl []*Task) ([]*Task, []*Task) {
				return a, slices.DeleteFunc(cl, func(x *Task) bool { return x.ID == "gc" })
			}}
			refusedWhole(t, c, "a listing that fails once", all)
		}
		if k <= 4 { // main's, alice's own, garden's and yard's
			t.Errorf("every task read: %v: only %d listings failed", all, k-1)
		}
	}
}

// Who writes a space takes a list's last task away, open, closed or in an
// archive, where one listing of the write, whichever, leaves the lists'
// folders out: the write says done only when the task is gone, else it is
// refused with nothing changed.
func TestALastTaskRemovedIsGoneWhereItsListCantBeListed(t *testing.T) {
	for _, id := range []string{"y1", "gc", "a1"} {
		for _, all := range []bool{false, true} {
			n, k := 0, 0
			c := partCase{name: "a removal", ids: []string{id}, hand: func(_ *testing.T, f *fixture) {
				f.counted(countedFiles{n: &n, fails: func(n int) bool { return n == k }, skips: true})
			}, change: func(_ *fixture, a, cl []*Task) ([]*Task, []*Task) {
				is := func(x *Task) bool { return x.ID == id }
				return slices.DeleteFunc(a, is), slices.DeleteFunc(cl, is)
			}}
			for most := 0; k <= most; k++ { // the first with none failing: how many it makes, one refused fewer
				n = 0
				r := c.run(t, all, 0, partKill)
				most = max(most, n)
				gone := len(r.after.tasks[id]) == 0
				if k == 0 && r.err != nil || gone != (r.err == nil) || !gone && len(changedFiles(r)) > 0 {
					t.Errorf("%s (every task read: %v), listing %d fails: err %v, gone %v, changed %q", id, all, k, r.err, gone, changedFiles(r))
				}
			}
		}
	}
}

// Who only reads a space writes their other tasks where one of its folders
// is a link or couldn't be listed, though its files would be refiled (two of
// one id): they are as the write read them, by the listing it has. Their own
// files alone are written.
func TestAReadersWriteBesideALinkGoesThrough(t *testing.T) {
	for name, stands := range map[string]func(t *testing.T, f *fixture){
		"a link":              linkedAt("garden/_tasks/lists/away", "main/_tasks/lists/board"),
		"a link in archive's": linkedAt("garden/_tasks/lists/beds/closed-2026-02.json", "main/_tasks/tasks.json"),
		"a folder not listed": func(_ *testing.T, f *fixture) {
			files := f.Storage
			f.Storage = func() storage.Files { return unlistedFiles{files(), "beds"} }
		},
		"nothing in the way": func(*testing.T, *fixture) {},
	} {
		if strings.HasPrefix(name, "a link") && !TasksFilesOnDisk {
			continue
		}
		for _, id := range []string{"o1", "c1", "p1"} {
			f, _ := unlistedStore(t, func(t *testing.T, f *fixture) {
				gardenHand("", "tasks.json", doubledTask("n1", "", ""), doubledTask("n1", "", ""))(t, f)
			})
			before := f.look(t).bytes
			stands(t, f)
			f.MayWrite = func(_ asker.Asker, owners ...Owner) error {
				if slices.Contains(owners, garden) {
					return errors.New("only reads garden")
				}
				return nil
			}
			err := f.writeOf(id, func(a, c []*Task) { retitle(a, c, id) })
			if changed := f.changed(t, before); err != nil || len(changed) != 1 || inGarden(changed[0]) {
				t.Errorf("%s, %s: err %v, changed %q", name, id, err, changed)
			}
		}
	}
}
