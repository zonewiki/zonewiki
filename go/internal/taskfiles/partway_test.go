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

// The spaces of the cases below: the main space's, alice's own, garden's
// and yard's tasks.
var (
	garden = taskmodel.SpaceOwner("garden")
	yard   = taskmodel.SpaceOwner("yard")
	mine   = taskmodel.UserOwner("alice")
)

// partSeed: the tasks every case starts from, each with a comment and a
// file of its own (in its owner's _tasks/files/<id>/): in the main space's
// list board two open ones, one closed this month and one closed in March
// (in its archive), one open in its Inbox; in garden's list beds two open
// and a closed one; in yard's plots an open one; in alice's own list one.
func partSeed() (open, closed []*Task) {
	mk := func(id string, owner Owner, list, closedAt string) *Task {
		x := in(list, task(id, owner, closedAt))
		x.Comments = []taskmodel.Comment{{ID: "k-" + id, At: "2026-05-01T10:00:00", By: "alice", Text: "About " + id}}
		return x
	}
	open = []*Task{mk("o1", taskmodel.SharedOwner(), "board", ""), mk("o2", taskmodel.SharedOwner(), "board", ""), mk("i1", taskmodel.SharedOwner(), "", ""),
		mk("g1", garden, "beds", ""), mk("g2", garden, "beds", ""), mk("y1", yard, "plots", ""), mk("p1", mine, "own", "")}
	closed = []*Task{mk("c1", taskmodel.SharedOwner(), "board", "2026-06-01T09:00:00"), mk("a1", taskmodel.SharedOwner(), "board", "2026-03-04T09:00:00"),
		mk("gc", garden, "beds", "2026-06-01T08:00:00")}
	return open, closed
}

// partCase: a write over partSeed's tasks. ids: the tasks it reads for
// (ReadTasksForWriteLocked; the case runs with every task read too);
// change: what it does to them, under the lock; openOnly: written as WriteOpenLocked writes; start: not a write
// but a start's filing (ArchiveOldClosed), one landing as a write is; reads: the
// spaces alice only reads in, whose files MayWrite refuses her; made: when
// tasks of partSeed's were made (created_at), by id; hand: edits the files
// by hand before the write.
type partCase struct {
	name     string
	ids      []string
	now      time.Time
	change   func(f *fixture, active, closed []*Task) ([]*Task, []*Task)
	openOnly bool
	start    bool
	reads    []Owner
	made     map[string]string
	hand     func(t *testing.T, f *fixture)
}

// pick: the task id among active and closed.
func pick(active, closed []*Task, id string) *Task {
	for _, x := range slices.Concat(active, closed) {
		if x.ID == id {
			return x
		}
	}
	panic("no task " + id)
}

// moveTo: the task id goes to owner's list.
func moveTo(active, closed []*Task, id string, owner Owner, list string) {
	x := pick(active, closed, id)
	x.Owner, x.List = owner, list
}

// moveList: every task of the main space's board to owner's list, the list
// with them.
func moveList(active, closed []*Task, owner Owner, list string) {
	for _, x := range slices.Concat(active, closed) {
		if x.List == "board" && x.Owner.Shared() {
			moveTo(active, closed, x.ID, owner, list)
		}
	}
}

func retitle(active, closed []*Task, id string) {
	pick(active, closed, id).Title = "Another"
}

var july = time.Date(2026, 7, 2, 12, 0, 0, 0, time.UTC)

var partCases = []partCase{
	{name: "main to a made space", ids: []string{"o1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveTo(a, c, "o1", garden, "beds")
		return a, c
	}},
	{name: "a made space to main", ids: []string{"g1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveTo(a, c, "g1", taskmodel.SharedOwner(), "board")
		return a, c
	}},
	{name: "space to space", ids: []string{"g1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveTo(a, c, "g1", yard, "plots")
		return a, c
	}},
	{name: "personal to a made space", ids: []string{"p1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveTo(a, c, "p1", garden, "beds")
		return a, c
	}},
	{name: "closed", ids: []string{"o1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		x := pick(a, c, "o1")
		x.ClosedAt = "2026-06-01T10:00:00"
		return slices.DeleteFunc(a, func(t *Task) bool { return t == x }), append(c, x)
	}},
	{name: "reopened", ids: []string{"c1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		x := pick(a, c, "c1")
		x.ClosedAt = ""
		return append(a, x), slices.DeleteFunc(c, func(t *Task) bool { return t == x })
	}},
	{name: "closed this month, moved to a space", ids: []string{"c1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveTo(a, c, "c1", garden, "beds")
		return a, c
	}},
	{name: "closed in an earlier month, moved to a space", ids: []string{"a1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveTo(a, c, "a1", garden, "beds")
		return a, c
	}},
	{name: "a month archived by a write", ids: []string{"o1"}, now: july, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		retitle(a, c, "o1")
		return a, c
	}},
	{name: "a month archived at start", now: july, start: true},
	{name: "a list moved whole", ids: []string{"o1", "o2", "c1", "a1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveList(a, c, garden, "board")
		return a, c
	}},
	{name: "a list deleted into another space", ids: []string{"o1", "o2", "c1", "a1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveList(a, c, garden, "beds")
		return a, c
	}},
	{name: "two tasks swap spaces", ids: []string{"o1", "g1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveTo(a, c, "o1", garden, "beds")
		moveTo(a, c, "g1", taskmodel.SharedOwner(), "board")
		return a, c
	}},
	{name: "one edited, another moved", ids: []string{"o1", "o2"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		retitle(a, c, "o2")
		moveTo(a, c, "o1", yard, "plots")
		return a, c
	}},
	{name: "an open task moved, the open ones written", ids: []string{"o1"}, openOnly: true, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveTo(a, c, "o1", garden, "beds")
		return a, c
	}},
	{name: "one closed, another edited in its list", ids: []string{"o1", "o2"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		retitle(a, c, "o2")
		x := pick(a, c, "o1")
		x.ClosedAt = "2026-06-01T10:00:00"
		return slices.DeleteFunc(a, func(t *Task) bool { return t == x }), append(c, x)
	}},
	{name: "a recurring task closed, its next made", ids: []string{"o1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		x := pick(a, c, "o1")
		x.ClosedAt = "2026-06-01T10:00:00"
		next := in("board", task("n1", taskmodel.SharedOwner(), ""))
		return append(slices.DeleteFunc(a, func(t *Task) bool { return t == x }), next), append(c, x)
	}},
	{name: "one reopened, another closed (an undo)", ids: []string{"o1", "c1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		x, y := pick(a, c, "o1"), pick(a, c, "c1")
		x.ClosedAt, y.ClosedAt = "2026-06-01T10:00:00", ""
		a = append(slices.DeleteFunc(a, func(t *Task) bool { return t == x }), y)
		return a, append(slices.DeleteFunc(c, func(t *Task) bool { return t == y }), x)
	}},
	{name: "two tasks swap lists in the main space", ids: []string{"o1", "i1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveTo(a, c, "o1", taskmodel.SharedOwner(), "")
		moveTo(a, c, "i1", taskmodel.SharedOwner(), "board")
		return a, c
	}},
	{name: "an ordinary edit", ids: []string{"o1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		retitle(a, c, "o1")
		return a, c
	}},
}

// held: a copy of a task in a task file, and whose file it is.
type held struct {
	owner Owner
	task  *Task
}

// onDisk: what the wiki's folder holds: every file's bytes; the copies of
// each task in the task files; whose _tasks/files/<id>/ holds a file of
// each.
type onDisk struct {
	bytes map[string]string
	tasks map[string][]held
	files map[string][]Owner
}

func (d onDisk) in(id string, owner Owner) bool {
	return slices.ContainsFunc(d.tasks[id], func(h held) bool { return h.owner == owner })
}

// only: the one copy of id (before a write, after one that went through).
func (d onDisk) only(t *testing.T, id string) held {
	t.Helper()
	if len(d.tasks[id]) != 1 {
		t.Fatalf("%s is in %d files", id, len(d.tasks[id]))
	}
	return d.tasks[id][0]
}

func (f *fixture) filesOf(owner Owner, id string) string {
	return filepath.Join(f.Dir(owner), "files", id)
}

func (f *fixture) look(t *testing.T) onDisk {
	t.Helper()
	d := onDisk{bytes: map[string]string{}, tasks: map[string][]held{}, files: map[string][]Owner{}}
	err := f.lander.Files().Entries(context.Background(), storage.Whole(), func(e storage.Entry) bool {
		text, err := f.read(e.Rel)
		if err != nil {
			t.Fatal(err)
		}
		d.bytes[e.Rel] = text
		if owner, ok := f.FileOwner(e.Rel); ok {
			tasks, ok := taskmodel.Parse([]byte(text))
			if !ok {
				t.Fatalf("%s: unreadable", e.Rel)
			}
			for _, x := range tasks {
				d.tasks[x.ID] = append(d.tasks[x.ID], held{owner, x})
			}
		}
		for _, o := range f.EveryOwner() {
			below, ok := strings.CutPrefix(e.Rel, f.relIn(filepath.Join(f.Dir(o), "files"))+"/")
			if id, _, in := strings.Cut(below, "/"); ok && in && !slices.Contains(d.files[id], o) {
				d.files[id] = append(d.files[id], o)
			}
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// partRun: what a case did, its k-th task file stopped (0:
// none): the wiki's folder before and after, how many such files it came
// to, its error, its commit's paths (nil: no commit) and the paths Carry
// gave.
type partRun struct {
	before, after onDisk
	writes        int
	err           error
	committed     []string
	commits       int
	carried       []string
	touched       []string
}

var errStopped = errors.New("stopped")

func (c partCase) run(t *testing.T, all bool, k int, stop partStop) partRun {
	t.Helper()
	f := newStore(t, "alice")
	f.Groups = func(asker.Asker) []string { return []string{"garden", "yard"} }
	open, closed := partSeed()
	for id, at := range c.made {
		pick(open, closed, id).CreatedAt = at
	}
	f.write(t, "alice", open, closed, "Make")
	for _, x := range slices.Concat(open, closed) {
		f.put(t, f.relIn(filepath.Join(f.filesOf(x.Owner, x.ID), "note.txt")), "a note of "+x.ID)
	}
	var r partRun
	if c.start {
		f.stops = func(string) error {
			r.writes++
			if r.writes == k {
				return errStopped
			}
			return nil
		}
	}
	f.Carry = func(moved []Moved) ([]storage.Write, []storage.Expect, error) {
		var writes []storage.Write
		for _, m := range moved {
			src, dest := f.relIn(filepath.Join(f.filesOf(m.From, m.ID), "note.txt")), f.relIn(filepath.Join(f.filesOf(m.To, m.ID), "note.txt"))
			if _, err := f.read(src); m.New || err != nil {
				continue
			}
			writes = append(writes, storage.Write{Rel: dest, From: src})
			r.carried = append(r.carried, src, dest)
		}
		return writes, nil, nil
	}
	lander := partLander{f: f, k: k, stop: stop, writes: &r.writes}
	f.Land = func(user string, message commitwords.Subject, in PartWords, tasks Touches, l storage.Landing) (storage.Landed, error) {
		if len(l.Writes) == 0 { // a start's commit of its files
			r.commits++
			r.touched = tasks.IDs()
			r.committed = append(r.committed, l.Also...)
			return storage.Landed{}, nil
		}
		d, err := lander.Land(l)
		if err == nil {
			r.commits++
			r.touched = tasks.IDs()
			r.committed = append(r.committed, landedRels(l)...)
		}
		return d, err
	}
	if !c.now.IsZero() {
		f.now = c.now
	}
	if c.reads != nil {
		f.MayWrite = func(_ asker.Asker, owners ...Owner) error {
			for _, o := range owners {
				if slices.Contains(c.reads, o) {
					return errors.New("only reads in " + o.String())
				}
			}
			return nil
		}
	}
	if c.hand != nil {
		c.hand(t, f)
	}
	r.before = f.look(t)
	if c.start {
		r.err = f.ArchiveOldClosed(f.EveryOwner(), rewrittenWords, archivedWords)
	} else {
		r.err = c.write(f, all)
	}
	r.after = f.look(t)
	return r
}

func (c partCase) write(f *fixture, all bool) error {
	f.Lock()
	defer f.Unlock()
	alice := asker.User("alice")
	var active, closed []*Task
	var err error
	if all {
		active, closed, err = f.ReadForWriteLocked(alice)
	} else {
		ids := map[string]bool{}
		for _, id := range c.ids {
			ids[id] = true
		}
		active, closed, err = f.ReadTasksForWriteLocked(alice, ids)
	}
	if err != nil {
		return err
	}
	active, closed = c.change(f, active, closed)
	if c.openOnly {
		return f.WriteOpenLocked(alice, active, "Write")
	}
	return f.WriteBothLocked(alice, active, closed, "Write")
}

// A write stopped at any of its files (each task file it lands, the k-th
// for every k) is all or none where the store takes the landing back
// (partFail): every file as it was, no commit. Killed there (partKill),
// or the host crashed there (partCrash: what its barriers made durable,
// and the last file placed), it leaves every task in at least one file,
// as it was or as the write has it, with its comments; never in a space
// it neither was in nor was going to; its files (_tasks/files/<id>/)
// only in a space whose files hold it; and commits nothing. A start's
// filing (on the disk until it lands: B6.3b2b) stopped at a file commits
// every file it changed and nothing else. Over moves between spaces of
// every kind, open and closed (this month's, an earlier month's), a
// close, a reopen, a month archived, a list moved whole or deleted into
// another space, two tasks swapping spaces, an edit beside a move, a
// close beside an edit in the same open file, a recurring task's close,
// a reopen beside a close (an undo), two tasks swapping lists
// in one space (a file that gains and loses: the barrier), an ordinary
// edit; each with the tasks read for the write alone and with
// every task read.
func TestAWriteStoppedAtAnyFileLosesNoTask(t *testing.T) {
	for _, c := range partCases {
		for _, all := range []bool{false, true} {
			if c.start && all {
				continue
			}
			name := c.name
			if all {
				name += ", every task read"
			}
			t.Run(name, func(t *testing.T) {
				done := c.run(t, all, 0, partKill)
				if done.err != nil {
					t.Fatalf("the write: %v", done.err)
				}
				if done.writes == 0 {
					t.Fatal("the write wrote no file")
				}
				checkCommitted(t, "written whole", done)
				t.Logf("whole: %d files, commit %q, tasks %q", done.writes, done.committed, done.touched)
				for id := range done.after.tasks {
					done.after.only(t, id)
				}
				checkStopped(t, 0, partKill, c, done, done)
				for k := 1; k <= done.writes; k++ {
					for _, stop := range []partStop{partFail, partKill, partCrash} {
						r := c.run(t, all, k, stop)
						t.Logf("%s at %d: commit %q, tasks %q", stop, k, r.committed, r.touched)
						checkStopped(t, k, stop, c, r, done)
					}
				}
			})
		}
	}
}

// checkStopped: what TestAWriteStoppedAtAnyFileLosesNoTask asks of the run
// r stopped (as stop says) at its k-th file (0: done itself, gone
// through), against done, the same write gone through.
func checkStopped(t *testing.T, k int, stop partStop, c partCase, r, done partRun) {
	t.Helper()
	at := stop.String() + " at " + strconv.Itoa(k)
	if k == 0 {
		at = "written whole"
	}
	if r.writes < k {
		t.Fatalf("%s: came to %d files only", at, r.writes)
	}
	if k > 0 && !errors.Is(r.err, errStopped) {
		t.Errorf("%s: the write answers %v", at, r.err)
	}
	if k > 0 && stop == partFail {
		if changed := changedFiles(r); len(changed) > 0 || r.commits > 0 || !reflect.DeepEqual(r.after.files, r.before.files) {
			t.Errorf("%s: changed %q, files %v, %d commits: not all or none", at, changed, r.after.files, r.commits)
		}
		return
	}
	for id, was := range r.before.tasks {
		before, after := was[0], done.after.only(t, id)
		copies := r.after.tasks[id]
		if len(copies) == 0 {
			t.Errorf("%s: %s is in no file", at, id)
		}
		for _, h := range copies {
			if h.owner != before.owner && h.owner != after.owner {
				t.Errorf("%s: %s is in %q's files, neither where it was nor where it went", at, id, h.owner)
			}
			if !h.task.Same(before.task) && !h.task.Same(after.task) {
				t.Errorf("%s: %s is %+v, neither as it was nor as written", at, id, h.task)
			}
			if !slices.Equal(h.task.Comments, before.task.Comments) {
				t.Errorf("%s: %s has the comments %v", at, id, h.task.Comments)
			}
		}
		for _, o := range r.after.files[id] {
			// Stopped, they are in either: the store finishes the landing.
			if o != before.owner && o != after.owner || k == 0 && !r.after.in(id, o) {
				t.Errorf("%s: the files of %s are in %q's folder", at, id, o)
			}
		}
		if len(r.after.files[id]) == 0 {
			t.Errorf("%s: the files of %s are gone", at, id)
		}
	}
	if k > 0 {
		if r.commits > 0 {
			t.Errorf("%s: %d commits", at, r.commits)
		}
		return
	}
	checkCommitted(t, at, r)
}

// changedFiles: the files r changed, made or removed (not a task's files).
func changedFiles(r partRun) []string {
	var out []string
	for p, b := range r.after.bytes {
		if a, ok := r.before.bytes[p]; (!ok || a != b) && !strings.Contains(p, "/files/") {
			out = append(out, p)
		}
	}
	for p := range r.before.bytes {
		if _, ok := r.after.bytes[p]; !ok && !strings.Contains(p, "/files/") {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}

// checkCommitted: r made one commit of every file it changed and of
// nothing else, with its tasks' files where they were carried; none where
// it changed nothing.
func checkCommitted(t *testing.T, when string, r partRun) {
	t.Helper()
	changed := changedFiles(r)
	want := slices.Sorted(slices.Values(slices.Concat(changed, r.carried)))
	got := slices.Sorted(slices.Values(r.committed))
	switch {
	case len(changed) == 0 && r.commits != 0:
		t.Errorf("%s: nothing changed, yet committed %q", when, got)
	case len(changed) > 0 && (r.commits != 1 || !slices.Equal(got, want)):
		t.Errorf("%s: %d commits of %q, want one of %q", when, r.commits, got, want)
	}
}

// A file a write leaves without a task because its tasks were deleted
// goes after the files that gain one, in each owner's open and closed
// files, as a file its tasks left for another does: a write killed at its
// first file (here the closed file that takes a task just closed) deletes
// nothing and commits nothing, though the March archive whose one task it
// deletes comes first A–Z.
func TestAFileEmptiedByADeleteGoesLast(t *testing.T) {
	c := partCase{name: "a delete beside a close", ids: []string{"a1", "o1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		x := pick(a, c, "o1")
		x.ClosedAt = "2026-06-01T10:00:00"
		a = slices.DeleteFunc(a, func(t *Task) bool { return t == x })
		c = slices.DeleteFunc(c, func(t *Task) bool { return t.ID == "a1" })
		return a, append(c, x)
	}}
	for _, all := range []bool{false, true} {
		r := c.run(t, all, 1, partKill)
		if !errors.Is(r.err, errStopped) {
			t.Fatalf("every task read %v: the write answers %v", all, r.err)
		}
		if changed := changedFiles(r); len(changed) > 0 || r.commits > 0 {
			t.Errorf("every task read %v: stopped at its first file, the write changed %q, %d commits", all, changed, r.commits)
		}
	}
}
