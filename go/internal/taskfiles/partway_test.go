package taskfiles

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/asker"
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
// (in its archive), one open in its Inbox; in garden's list beds an open
// and a closed one; in yard's plots an open one; in alice's own list one.
func partSeed() (open, closed []*Task) {
	mk := func(id string, owner Owner, list, closedAt string) *Task {
		x := in(list, task(id, owner, closedAt))
		x.Comments = []taskmodel.Comment{{ID: "k-" + id, At: "2026-05-01T10:00:00", By: "alice", Text: "About " + id}}
		return x
	}
	open = []*Task{mk("o1", "", "board", ""), mk("o2", "", "board", ""), mk("i1", "", "", ""),
		mk("g1", garden, "beds", ""), mk("y1", yard, "plots", ""), mk("p1", mine, "own", "")}
	closed = []*Task{mk("c1", "", "board", "2026-06-01T09:00:00"), mk("a1", "", "board", "2026-03-04T09:00:00"),
		mk("gc", garden, "beds", "2026-06-01T08:00:00")}
	return open, closed
}

// partCase: a write over partSeed's tasks. ids: the tasks it reads for
// (ReadTasksForWriteLocked; the case runs with every task read too);
// change: what it does to them, under the lock, Leaves said as the doors
// say it; openOnly: written as WriteOpenLocked writes; start: not a write
// but a start's filing (ArchiveOldClosed), which fails no one; reads: the
// spaces alice only reads in, whose files MayWrite refuses her.
type partCase struct {
	name     string
	ids      []string
	now      time.Time
	change   func(f *fixture, active, closed []*Task) ([]*Task, []*Task)
	openOnly bool
	start    bool
	reads    []Owner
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

// moveTo: the task id goes to owner's list, said to the store (Leaves)
// when it leaves its space, as a door says it; whole: the list it moves
// with.
func moveTo(f *fixture, active, closed []*Task, id string, owner Owner, list string, whole *List) {
	x := pick(active, closed, id)
	if x.Owner != owner {
		f.Leaves(x.ID, x.Owner, x.List, whole)
	}
	x.Owner, x.List = owner, list
}

// moveList: every task of the main space's board to owner's list, the list
// with them.
func moveList(f *fixture, active, closed []*Task, owner Owner, list string) {
	whole := &List{Name: "board"}
	for _, x := range slices.Concat(active, closed) {
		if x.List == "board" && x.Owner.Shared() {
			moveTo(f, active, closed, x.ID, owner, list, whole)
		}
	}
}

func retitle(active, closed []*Task, id string) {
	pick(active, closed, id).Title = "Another"
}

var july = time.Date(2026, 7, 2, 12, 0, 0, 0, time.UTC)

var partCases = []partCase{
	{name: "main to a made space", ids: []string{"o1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveTo(f, a, c, "o1", garden, "beds", nil)
		return a, c
	}},
	{name: "a made space to main", ids: []string{"g1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveTo(f, a, c, "g1", "", "board", nil)
		return a, c
	}},
	{name: "space to space", ids: []string{"g1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveTo(f, a, c, "g1", yard, "plots", nil)
		return a, c
	}},
	{name: "personal to a made space", ids: []string{"p1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveTo(f, a, c, "p1", garden, "beds", nil)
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
		moveTo(f, a, c, "c1", garden, "beds", nil)
		return a, c
	}},
	{name: "closed in an earlier month, moved to a space", ids: []string{"a1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveTo(f, a, c, "a1", garden, "beds", nil)
		return a, c
	}},
	{name: "a month archived by a write", ids: []string{"o1"}, now: july, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		retitle(a, c, "o1")
		return a, c
	}},
	{name: "a month archived at start", now: july, start: true},
	{name: "a list moved whole", ids: []string{"o1", "o2", "c1", "a1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveList(f, a, c, garden, "board")
		return a, c
	}},
	{name: "a list deleted into another space", ids: []string{"o1", "o2", "c1", "a1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveList(f, a, c, garden, "beds")
		return a, c
	}},
	{name: "two tasks swap spaces", ids: []string{"o1", "g1"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveTo(f, a, c, "o1", garden, "beds", nil)
		moveTo(f, a, c, "g1", "", "board", nil)
		return a, c
	}},
	{name: "one edited, another moved", ids: []string{"o1", "o2"}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		retitle(a, c, "o2")
		moveTo(f, a, c, "o1", yard, "plots", nil)
		return a, c
	}},
	{name: "an open task moved, the open ones written", ids: []string{"o1"}, openOnly: true, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveTo(f, a, c, "o1", garden, "beds", nil)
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
// each; what each space's Moved out keeps (the fake Leave's).
type onDisk struct {
	bytes map[string]string
	tasks map[string][]held
	files map[string][]Owner
	moved map[Owner][]*Task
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

// movedPath: where the fake Leave keeps owner's Moved out.
func (f *fixture) movedPath(owner Owner) string {
	return filepath.Join(f.root, "moved", hex.EncodeToString([]byte(owner))+".json")
}

func (f *fixture) filesOf(owner Owner, id string) string {
	return filepath.Join(f.Dir(owner), "files", id)
}

func (f *fixture) look(t *testing.T) onDisk {
	t.Helper()
	d := onDisk{bytes: map[string]string{}, tasks: map[string][]held{}, files: map[string][]Owner{}, moved: map[Owner][]*Task{}}
	_ = filepath.WalkDir(f.root, func(p string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		rel := f.relOf(p)
		d.bytes[rel] = string(raw)
		if hexed, ok := strings.CutPrefix(rel, "moved/"); ok {
			o, _ := hex.DecodeString(strings.TrimSuffix(hexed, ".json"))
			tasks, ok := taskmodel.Parse(raw)
			if !ok {
				t.Fatalf("%s: unreadable", rel)
			}
			d.moved[Owner(o)] = tasks
		} else if owner, ok := f.FileOwner(rel); ok {
			tasks, ok := taskmodel.Parse(raw)
			if !ok {
				t.Fatalf("%s: unreadable", rel)
			}
			for _, x := range tasks {
				d.tasks[x.ID] = append(d.tasks[x.ID], held{owner, x})
			}
		}
		return nil
	})
	for _, o := range f.EveryOwner() {
		entries, _ := os.ReadDir(filepath.Join(f.Dir(o), "files"))
		for _, e := range entries {
			d.files[e.Name()] = append(d.files[e.Name()], o)
		}
	}
	return d
}

// partRun: what a case did, its k-th task file (or Moved out) stopped (0:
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

func (c partCase) run(t *testing.T, all bool, k int) partRun {
	t.Helper()
	f := newStore(t, "alice")
	f.Groups = func(asker.Asker) []string { return []string{"garden", "yard"} }
	open, closed := partSeed()
	f.write(t, "alice", open, closed, "Make")
	for _, x := range slices.Concat(open, closed) {
		f.put(t, f.relOf(filepath.Join(f.filesOf(x.Owner, x.ID), "note.txt")), "a note of "+x.ID)
	}
	var r partRun
	stop := func(string) error {
		r.writes++
		if r.writes == k {
			return errStopped
		}
		return nil
	}
	f.stops = stop
	f.Leave = func(_ asker.Asker, left []Left) ([]string, func(), error) {
		var order []Owner
		add := map[Owner][]*Task{}
		for _, l := range left {
			if add[l.From] == nil {
				order = append(order, l.From)
			}
			add[l.From] = append(add[l.From], l.Was)
		}
		var paths []string
		was := map[string][]byte{}
		back := func() {
			for _, p := range paths {
				if raw, ok := was[p]; ok {
					_ = os.WriteFile(p, raw, 0o644)
				} else {
					_ = os.Remove(p)
				}
			}
		}
		for _, o := range order {
			p := f.movedPath(o)
			var kept []*Task
			if raw, err := os.ReadFile(p); err == nil {
				was[p] = raw
				kept, _ = taskmodel.Parse(raw)
			}
			if err := stop(p); err != nil {
				back()
				return nil, nil, err
			}
			text, err := taskmodel.Encode(append(kept, add[o]...))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
			paths = append(paths, p)
		}
		return paths, back, nil
	}
	f.Carry = func(moved []Moved) []string {
		for _, m := range moved {
			src, dest := f.filesOf(m.From, m.ID), f.filesOf(m.To, m.ID)
			if m.New || !exists(src) {
				continue
			}
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(src, dest); err != nil {
				t.Fatal(err)
			}
			r.carried = append(r.carried, f.relOf(src), f.relOf(dest))
		}
		return nil
	}
	f.Commit = func(user, message string, tasks []string, paths ...string) (string, error) {
		r.commits++
		r.touched = tasks
		for _, p := range paths {
			r.committed = append(r.committed, f.relOf(p))
		}
		return "", nil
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
	r.before = f.look(t)
	if c.start {
		f.ArchiveOldClosed(rewrittenWords, archivedWords)
	} else {
		r.err = c.write(f, all)
	}
	r.after = f.look(t)
	// The carried paths are committed as Carry gives them: the fake gives
	// none back, so that they are seen apart here.
	r.committed = append(r.committed, r.carried...)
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

// A write that stops at any of its files (each task file it writes, each
// space's Moved out, the k-th for every k) leaves every task in at least
// one file, as it was or as the write has it, with its comments; never in
// a space it neither was in nor was going to; its files (_tasks/files/<id>/)
// only in a space whose files hold it; the space it left (or was on its
// way out of) keeping it under Moved out as it was before the write, and
// nothing kept where no task file changed; and it commits every file it
// changed and nothing else. Over moves between spaces of every kind, open
// and closed (this month's, an earlier month's), a close, a reopen, a
// month archived, a list moved whole or deleted into another space, two
// tasks swapping spaces, an edit beside a move, an ordinary edit; each
// with the tasks read for the write alone and with every task read.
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
				done := c.run(t, all, 0)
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
				checkStopped(t, 0, c, done, done)
				for k := 1; k <= done.writes; k++ {
					r := c.run(t, all, k)
					t.Logf("stopped at %d: commit %q, tasks %q", k, r.committed, r.touched)
					checkStopped(t, k, c, r, done)
				}
			})
		}
	}
}

// checkStopped: what TestAWriteStoppedAtAnyFileLosesNoTask asks of the run
// r stopped at its k-th file (0: done itself, gone through), against
// done, the same write gone through.
func checkStopped(t *testing.T, k int, c partCase, r, done partRun) {
	t.Helper()
	at := "stopped at " + strconv.Itoa(k)
	if k == 0 {
		at = "written whole"
	}
	if r.writes < k {
		t.Fatalf("%s: came to %d files only", at, r.writes)
	}
	if k > 0 && !c.start && !errors.Is(r.err, errStopped) {
		t.Errorf("%s: the write answers %v", at, r.err)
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
			if !r.after.in(id, o) {
				t.Errorf("%s: the files of %s are in %q's folder, which doesn't hold it", at, id, o)
			}
		}
		if len(r.after.files[id]) == 0 {
			t.Errorf("%s: the files of %s are gone", at, id)
		}
		if before.owner != after.owner && (!r.after.in(id, before.owner) || r.after.in(id, after.owner)) &&
			!slices.ContainsFunc(r.after.moved[before.owner], before.task.Same) {
			t.Errorf("%s: %s left %q (or is on its way), whose Moved out doesn't keep it as it was", at, id, before.owner)
		}
	}
	changed := changedFiles(r)
	if len(changed) > 0 && !slices.ContainsFunc(changed, func(p string) bool { return !strings.HasPrefix(p, "moved/") }) {
		t.Errorf("%s: no task file changed, yet Moved out did: %q", at, changed)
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
// files, as a file its tasks left for another does: a write stopped at its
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
		r := c.run(t, all, 1)
		if !errors.Is(r.err, errStopped) {
			t.Fatalf("every task read %v: the write answers %v", all, r.err)
		}
		if changed := changedFiles(r); len(changed) > 0 || r.commits > 0 {
			t.Errorf("every task read %v: stopped at its first file, the write changed %q, %d commits", all, changed, r.commits)
		}
	}
}
