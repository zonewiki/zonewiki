//go:build faultpoints

package wiki

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// A list (its task has a file), a page and a folder moved from dev to ops,
// and a list deleted whose tasks go into one of ops, by Zonewiki's own
// doors, killed at each write, durable write and commit in turn (the fault
// matrix's build, each run a process of its own), then started twice: all
// it takes is whole in dev, in ops or in both, and no start changes a file
// (moveKillStarts). The same after a boot, where a start checks the
// histories; where the first start is killed too, at each of its writes and
// commits in turn; and where the new space is set back to before the move
// once its part was committed: there the old one still has all of it.
func TestMoveKilledAtAnyStepLosesNothing(t *testing.T) {
	if do := os.Getenv("MOVE_KILL_DO"); do != "" {
		moveKillRun(t, do)
		return
	}
	t.Parallel()
	for _, kind := range []string{"list", "page", "folder", "delete list ops/plans"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			m := moveKillOf(t, kind)
			for _, step := range []string{"write", "durable", "commit"} {
				n := 1
				for ; m.killedAt(t, step, n); n++ {
					if n > 60 {
						t.Fatal("a move with more than 60 writes: the loop doesn't end")
					}
				}
				if n == 1 {
					t.Errorf("no kill at a %s: the sweep tests nothing there", step)
				}
			}
			if m.old == 0 || m.both == 0 || m.new == 0 || m.reset == 0 {
				t.Errorf("%d kills left it in dev alone, %d in both, %d in ops alone, %d set back; want each", m.old, m.both, m.new, m.reset)
			}
		})
	}
}

// moveKillMove: a move of kind (moveKillRun's word) on the wiki in seeded:
// what the spaces hold before it and after one not stopped, and how many
// kills left what it takes whole in dev alone, in both, in ops alone, and how
// many had ops set back after them.
type moveKillMove struct {
	kind, seeded          string
	before, after         moveKillState
	old, both, new, reset int
}

// moveKillOf: the move kind on a wiki of its own.
func moveKillOf(t *testing.T, kind string) *moveKillMove {
	t.Helper()
	m := &moveKillMove{kind: kind, seeded: moveKillSeeded(t)}
	if strings.HasPrefix(kind, "delete list ") {
		if out, err := moveKillProcess(m.seeded, "targets", ""); err != nil {
			t.Fatalf("the lists its tasks go to: %v\n%s", err, out)
		}
	}
	m.before = moveKillHeld(t, m.seeded)
	dir := t.TempDir()
	moveKillCopy(t, m.seeded, dir)
	if out, err := moveKillProcess(dir, kind, ""); err != nil {
		t.Fatalf("the move: %v\n%s", err, out)
	}
	m.after = moveKillHeld(t, dir)
	if inDev, inOps := m.whole(m.after); inDev || !inOps || m.after.devLeft+m.after.opsLeft != "" {
		t.Fatalf("not killed, it is whole in dev %v, in ops %v, uncommitted %q %q; want it in ops alone, committed", inDev, inOps, m.after.devLeft, m.after.opsLeft)
	}
	return m
}

// killed: the folder of a copy of the wiki, the move killed at its step at
// ("write:3"); false where it came to its end first.
func (m *moveKillMove) killed(t *testing.T, at string) (string, bool) {
	t.Helper()
	dir := t.TempDir()
	moveKillCopy(t, m.seeded, dir)
	out, err := moveKillProcess(dir, m.kind, at+":kill")
	step, _, _ := strings.Cut(at, ":")
	if reached := strings.Contains(out, "fault point "+step); reached || err == nil {
		return dir, reached
	}
	t.Fatalf("%s not reached, and the move failed: %v\n%s", at, err, out)
	return "", false
}

// whole: whether s holds all the move takes in dev, as it was there, and in
// ops, as a move not stopped puts it: each file it takes away or changes in
// the one, puts or changes in the other, byte for byte.
func (m *moveKillMove) whole(s moveKillState) (inDev, inOps bool) {
	holds := func(held, want, other map[string]string) bool {
		for name, text := range want {
			if was, ok := other[name]; ok && was == text {
				continue
			}
			if got, ok := held[name]; !ok || got != text {
				return false
			}
		}
		return true
	}
	return holds(s.dev, m.before.dev, m.after.dev), holds(s.ops, m.after.ops, m.before.ops)
}

// killedAt: the move killed at its nth step, then the starts; false where
// it came to its end first.
func (m *moveKillMove) killedAt(t *testing.T, step string, n int) bool {
	t.Helper()
	at := step + ":" + strconv.Itoa(n)
	killed, reached := m.killed(t, at)
	if !reached {
		return false
	}
	held := moveKillHeld(t, killed)
	switch inDev, inOps := m.whole(held); {
	case inDev && inOps:
		m.both++
	case inDev:
		m.old++
	case inOps:
		m.new++
	}
	copied := func() string {
		dir := t.TempDir()
		moveKillCopy(t, killed, dir)
		return dir
	}
	m.starts(t, "killed at "+at, copied())
	booted := copied()
	if err := os.Remove(filepath.Join(booted, ".zone", "booted")); err != nil {
		t.Fatal(err)
	}
	m.starts(t, "killed at "+at+", booted", booted)
	if moveKillCommits(t, killed) == moveKillCommits(t, m.seeded)+1 && maps.Equal(held.dev, m.before.dev) {
		m.reset++
		dir := copied()
		if out, err := exec.Command("git", "-C", filepath.Join(dir, "ops"), "reset", "-q", "--hard", "HEAD~1").CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		m.starts(t, "killed at "+at+", ops set back", dir)
	}
	for _, again := range []string{"write", "commit"} {
		for k := 1; ; k++ {
			dir, second := copied(), again+":"+strconv.Itoa(k)
			out, err := moveKillProcess(dir, "start", second+":kill")
			if !strings.Contains(out, "fault point "+again) {
				if err != nil {
					t.Fatalf("killed at %s, the start: %v\n%s", at, err, out)
				}
				break
			}
			m.starts(t, "killed at "+at+", the start at "+second, dir)
		}
	}
	return true
}

// starts: the wiki in dir started twice, after what when says: what the move
// takes is whole in one space at least, no start changes a file of either,
// each space's readers see what lies in it, no record is kept, and the second
// start changes nothing at all, no commit made either.
func (m *moveKillMove) starts(t *testing.T, when, dir string) moveKillState {
	t.Helper()
	held := moveKillHeld(t, dir)
	first := moveKillStart(t, dir)
	if inDev, inOps := m.whole(first); !inDev && !inOps {
		t.Errorf("%s: whole in neither space: dev holds %v, ops %v", when, first.dev, first.ops)
	}
	if !maps.Equal(first.dev, held.dev) || !maps.Equal(first.ops, held.ops) {
		t.Errorf("%s: the start changed dev's %v and ops's %v to %v and %v", when, held.dev, held.ops, first.dev, first.ops)
	}
	if want := first.seen(); first.look != want {
		t.Errorf("%s:\n%swant\n%s", when, first.look, want)
	}
	m.cutSaid(t, when, first)
	if es, err := os.ReadDir(filepath.Join(dir, ".zone", "sequences")); len(es) > 0 || err != nil && !os.IsNotExist(err) {
		t.Errorf("%s: records %v, %v; want none", when, es, err)
	}
	second := moveKillStart(t, dir)
	if !maps.Equal(second.dev, first.dev) || !maps.Equal(second.ops, first.ops) || second.devLeft != first.devLeft || second.opsLeft != first.opsLeft || second.heads != first.heads || second.look != first.look || second.cut != first.cut {
		t.Errorf("%s: the second start changed\n%+v\nto\n%+v", when, first, second)
	}
	return second
}

// cutSaid: the start that gave s names the move in one line of its log while
// all it takes is in both spaces, and not once it is in one of them alone, no
// file of the other as the move puts or leaves it; by its spaces, no page,
// list or task by name.
func (m *moveKillMove) cutSaid(t *testing.T, when string, s moveKillState) {
	t.Helper()
	inDev, inOps := m.whole(s)
	lines := strings.Count(s.cut, "\n")
	alone := maps.Equal(s.ops, m.before.ops) || maps.Equal(s.dev, m.after.dev)
	if lines > 1 || inDev && inOps && lines != 1 || alone && lines != 0 {
		t.Errorf("%s: in dev %v, in ops %v, and the start says %q", when, inDev, inOps, s.cut)
	}
	if lines == 1 && (!strings.Contains(s.cut, " by alice, kind ") || !strings.Contains(s.cut, " in both dev and ops are ")) ||
		slices.ContainsFunc([]string{"dev/", "ops/", "plan", "board"}, func(name string) bool { return strings.Contains(s.cut, name) }) {
		t.Errorf("%s: the start says %q", when, s.cut)
	}
}

// moveKillState: what the wiki holds: the files of dev and ops
// (moveKillSpace), what git has uncommitted in each (git status's lines),
// their heads, and what moveKillRun's look said of it at the start before
// ("" where none was made), and that start's log of moves cut off.
type moveKillState struct {
	dev, ops         map[string]string
	devLeft, opsLeft string
	heads, look, cut string
}

// moveKillHeld: the state of the wiki in dir as it lies there.
func moveKillHeld(t *testing.T, dir string) moveKillState {
	t.Helper()
	s := moveKillState{dev: moveKillSpace(t, dir, "dev"), ops: moveKillSpace(t, dir, "ops")}
	for _, space := range []string{"dev", "ops"} {
		out, err := exec.Command("git", "-C", filepath.Join(dir, space), "rev-parse", "HEAD").Output()
		if err != nil {
			t.Fatal(err)
		}
		s.heads += string(out)
	}
	s.devLeft, s.opsLeft = moveKillLeft(t, dir, "dev"), moveKillLeft(t, dir, "ops")
	return s
}

// moveKillStart: the wiki in dir started, and its state after.
func moveKillStart(t *testing.T, dir string) moveKillState {
	t.Helper()
	out, err := moveKillProcess(dir, "look", "")
	if err != nil {
		t.Fatalf("the start: %v\n%s", err, out)
	}
	s := moveKillHeld(t, dir)
	for _, line := range strings.SplitAfter(out, "\n") {
		if said, ok := strings.CutPrefix(line, "look: "); ok {
			s.look += said
		}
		if strings.Contains(line, "between spaces was cut off") {
			s.cut += line
		}
	}
	return s
}

// seen: what look says where who reads one of the spaces alone sees that
// one's pages and tasks, all of them, and nothing of the other.
func (s moveKillState) seen() (look string) {
	for _, c := range []struct {
		user, space string
		files       map[string]string
	}{{"bob", "dev", s.dev}, {"carol", "ops", s.ops}} {
		pages, tasks := []string{"main/index"}, []string{}
		for name, text := range c.files {
			if page, ok := strings.CutSuffix(name, ".md"); ok {
				pages = append(pages, c.space+page)
			}
			for _, title := range []string{"Second on the list", "Task on the list"} {
				if strings.Contains(text, `"`+title+`"`) {
					tasks = append(tasks, "@"+c.space+" "+title)
				}
			}
		}
		slices.Sort(pages)
		slices.Sort(tasks)
		look += fmt.Sprintf("%s sees: %q %q\n", c.user, pages, tasks)
	}
	return look
}

// A list moved, killed once its new copy was committed, and its new space
// closed by hand before the start: both spaces keep it whole. Nothing holds
// the closed space: it is reopened, and the old list deleted, and the copy in
// the new space keeps its task and the task's file.
func TestMoveKilledThenItsNewSpaceClosedCanBeSettled(t *testing.T) {
	t.Parallel()
	m := moveKillOf(t, "list")
	var dir string
	for n := 1; ; n++ { // the first write after ops's commit
		killed, reached := m.killed(t, "write:"+strconv.Itoa(n))
		if !reached {
			t.Fatal("no kill between the two commits")
		}
		if moveKillCommits(t, killed) > moveKillCommits(t, m.seeded) {
			dir = killed
			break
		}
	}
	file := filepath.Join(dir, ".zone", "spaces", "ops")
	text := plaintest.FileText(t, file)
	if err := os.WriteFile(file, []byte(text+"\nended = yes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	started := moveKillStart(t, dir)
	if inDev, inOps := m.whole(started); !inDev || !inOps {
		t.Errorf("the start: whole in dev %v, in ops %v; want both", inDev, inOps)
	}
	closed := started
	closed.ops = nil // no one sees a closed space's
	if want := closed.seen(); started.look != want {
		t.Errorf("the start:\n%swant\n%s", started.look, want)
	}
	if out, err := moveKillProcess(dir, "settle", ""); err != nil {
		t.Fatalf("settling it: %v\n%s", err, out)
	}
	if settled := moveKillHeld(t, dir); !maps.Equal(settled.ops, m.after.ops) || strings.Contains(settled.dev["/_tasks/lists.json"], `"board"`) {
		t.Errorf("dev's list deleted: dev holds %v, ops %v; want the list in ops alone, whole", settled.dev, settled.ops)
	}
}

// A move out of a private space, also of one whose file can't be read, is a line
// of the start's log without that space's name; so is a note that can't be read,
// and that the notes can't be listed. A cut-off note's temp file is gone, and the
// start goes on.
func TestAStartSaysItCantReadTheNotesOfMoves(t *testing.T) {
	t.Parallel()
	dir := moveKillSeeded(t)
	notes := filepath.Join(dir, ".zone", "moves", "open")
	const private = `{"id": "00000000000000aa", "user": "alice", "kind": "move", "pairs": [["~/alice/home/plan.md", "dev/plan.md"]]}`
	const broken = `{"id": "00000000000000bb", "user": "alice", "kind": "move", "pairs": [["~/alice/journal/plan.md", "dev/plan.md"]]}`
	temp := filepath.Join(notes, ".00000000000000cc.json.tmp-12")
	if err := errors.Join(os.MkdirAll(notes, 0o700), os.WriteFile(filepath.Join(notes, "0123456789abcdef.json"), []byte("{"), 0o600),
		os.WriteFile(filepath.Join(notes, "00000000000000aa.json"), []byte(private), 0o600),
		os.WriteFile(filepath.Join(notes, "00000000000000bb.json"), []byte(broken), 0o600), os.WriteFile(temp, []byte(private), 0o600),
		os.MkdirAll(filepath.Join(dir, "~", "alice", "home"), 0o755), os.WriteFile(filepath.Join(dir, "~", "alice", "home", "plan.md"), []byte("# Plan\n"), 0o644),
		os.MkdirAll(filepath.Join(dir, "~", "alice", "journal"), 0o755), os.WriteFile(filepath.Join(dir, "~", "alice", "journal", "plan.md"), []byte("# Plan\n"), 0o644),
		os.MkdirAll(filepath.Join(dir, ".zone", people.SpaceFilesDir, "~alice"), 0o700),
		os.WriteFile(filepath.Join(dir, ".zone", people.SpaceFilesDir, "~alice/journal"), []byte("title = \"broken\n[\n"), 0o600)); err != nil {
		t.Fatal(err)
	}
	s := moveKillStart(t, dir)
	const said = "by alice, kind move): in both dev and a private space are "
	if !strings.Contains(s.cut, said+"1 page and 0 tasks, and of 0 pages") || !strings.Contains(s.cut, said+"0 pages and 0 tasks, and of 1 page or") || strings.Contains(s.cut, "~") {
		t.Errorf("out of a private space: the start says %q", s.cut)
	}
	if _, err := os.Stat(temp); !os.IsNotExist(err) {
		t.Errorf("a note's temp file: %v, want it taken away", err)
	}
	if !strings.Contains(s.cut, `its note "0123456789abcdef.json" in .zone/moves/open can't be read`) {
		t.Errorf("a broken note: the start says %q", s.cut)
	}
	if err := errors.Join(os.Rename(notes, notes+".aside"), os.WriteFile(notes, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	if s := moveKillStart(t, dir); !strings.Contains(s.cut, "whether a move between spaces was cut off can't be told") {
		t.Errorf("not listable: the start says %q", s.cut)
	}
}

// A start over the record Zonewiki 0.10 left of a list's move, its new copy
// in place and not committed: the record is set aside first, whole, so the
// new copy's task files are committed and nothing is held back; both copies
// stay, as they were, and are seen. The next start changes nothing.
func TestAStartOver010sRecordKeepsBothCopies(t *testing.T) {
	t.Parallel()
	m := moveKillOf(t, "list")
	dir, reached := m.killed(t, "commit:1")
	if !reached {
		t.Fatal("no kill at the first commit")
	}
	held := moveKillHeld(t, dir)
	if inDev, inOps := m.whole(held); !inDev || !inOps || held.opsLeft == "" {
		t.Fatalf("whole in dev %v, in ops %v, uncommitted in ops %q; want both and some", inDev, inOps, held.opsLeft)
	}
	const id = "00000000000000dd"
	record := map[string]string{
		"intent.json": `{"format": 1, "id": "` + id + `", "kind": "move", "user": "alice", "at": "2026-01-05T09:30:00.000Z", "pairs": [],
			"parts": [{"store": "ops", "before": "", "state": "written", "version": ""}, {"store": "dev", "before": "", "state": "pending", "version": ""}]}`,
		"part-1.json": `{"store": "ops", "user": "alice", "email": "", "message": "m", "quiet": false, "writes": [], "expect": [], "also": null}`,
		"part-2.json": `{"store": "dev", "user": "alice", "email": "", "message": "m", "quiet": false, "writes": [{"rel": "dev/_tasks/lists/board/tasks.json", "text": null, "durable": true, "mayFail": false}], "expect": [], "also": null}`,
	}
	for name, text := range record {
		file := filepath.Join(dir, ".zone", "sequences", id, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o700), os.WriteFile(file, []byte(text), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	started := m.starts(t, "a record of 0.10", dir)
	if strings.Contains(started.opsLeft, ".json") {
		t.Errorf("uncommitted in ops: %q, want its task files committed", started.opsLeft)
	}
	aside := filepath.Join(dir, ".zone", "sequences-dropped", id)
	got := map[string]string{}
	for path, text := range moveKillTexts(t, aside) {
		got[filepath.Base(path)] = text
	}
	if !maps.Equal(got, record) {
		t.Errorf("set aside as %v, want %v", got, record)
	}
}

// moveKillLeft: what git has uncommitted in space of the wiki in dir, a
// line a file.
func moveKillLeft(t *testing.T, dir, space string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", filepath.Join(dir, space), "status", "--porcelain", "-uall").Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// moveKillCommits: how many commits ops has in the wiki in dir.
func moveKillCommits(t *testing.T, dir string) int {
	t.Helper()
	out, err := exec.Command("git", "-C", filepath.Join(dir, "ops"), "rev-list", "--count", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// moveKillSpace: moveKillTexts of space in the wiki in dir, by their names
// in it.
func moveKillSpace(t *testing.T, dir, space string) map[string]string {
	t.Helper()
	texts := map[string]string{}
	for path, b := range moveKillTexts(t, filepath.Join(dir, space)) {
		texts[strings.TrimPrefix(path, filepath.Join(dir, space))] = b
	}
	return texts
}

// moveKillTexts: the files under dir, .git and the temp files of a write
// cut off aside (no reader is shown them), by their paths.
func moveKillTexts(t *testing.T, dir string) map[string]string {
	t.Helper()
	texts := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case e.IsDir() && e.Name() == ".git":
			return filepath.SkipDir
		case e.IsDir() || atomicfile.IsTemp(e.Name()):
			return nil
		}
		b, err := os.ReadFile(path)
		texts[path] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return texts
}

// A list renamed inside its space, killed at each write and commit in
// turn: after the next start its two tasks are on it, each once, under the
// name lists.json has, whichever of the two names comes first in the
// folder (the kill may leave the tasks in the files of both).
func TestMoveKilledRenamingAListKeepsItWhole(t *testing.T) {
	t.Parallel()
	seeded := moveKillSeeded(t)
	for _, c := range [][2]string{{"write", "renamed"}, {"write", "ahead"}, {"commit", "renamed"}} {
		step, name := c[0], c[1]
		for n := 1; ; n++ {
			dir := t.TempDir()
			moveKillCopy(t, seeded, dir)
			out, err := moveKillProcess(dir, "rename "+name, step+":"+strconv.Itoa(n)+":kill")
			reached := strings.Contains(out, "fault point "+step)
			if !reached && err != nil {
				t.Fatalf("%s %d not reached, and the rename failed: %v\n%s", step, n, err, out)
			}
			out, err = moveKillProcess(dir, "lists", "")
			if err != nil {
				t.Fatalf("killed at %s %d, the start: %v\n%s", step, n, err, out)
			}
			_, held, _ := strings.Cut(out, "dev holds: ")
			held, _, _ = strings.Cut(held, "\n")
			const tasks = " Second on the list, Task on the list;"
			if held != "board:"+tasks && held != name+":"+tasks || !reached && held != name+":"+tasks {
				t.Errorf("%s, killed at %s %d (%v): dev holds %q, want both tasks on one list", name, step, n, reached, held)
			}
			if left, err := exec.Command("git", "-C", filepath.Join(dir, "dev"), "status", "--porcelain").Output(); err != nil || len(left) > 0 {
				t.Errorf("%s, killed at %s %d: dev's repository: %q, %v; want it clean", name, step, n, left, err)
			}
			if !reached {
				if n == 1 {
					t.Errorf("no kill at a %s: the sweep tests nothing there", step)
				}
				break
			}
		}
	}
}

// A list deleted, its tasks into another of its space or into its space's
// general, made for them, killed at each write, durable write and commit in
// turn: after the next start its two tasks are on one list there is, each
// once: on it, as it is still among the lists, or on the one they go to.
func TestMoveKilledDeletingAListLeavesNoTaskWithoutOne(t *testing.T) {
	seeded := moveKillSeeded(t)
	if out, err := moveKillProcess(seeded, "targets", ""); err != nil {
		t.Fatalf("the lists they go to: %v\n%s", err, out)
	}
	const tasks = " Second on the list, Task on the list;"
	for do, after := range map[string]string{"delete list dev/next": "next:" + tasks, "delete list ": "general:" + tasks + " next: ;"} {
		for _, step := range []string{"write", "durable", "commit"} {
			for n := 1; ; n++ {
				if n > 60 {
					t.Fatal("a delete with more than 60 writes: the loop doesn't end")
				}
				when := fmt.Sprintf("%s killed at %s %d", do, step, n)
				dir := t.TempDir()
				moveKillCopy(t, seeded, dir)
				out, err := moveKillProcess(dir, do, step+":"+strconv.Itoa(n)+":kill")
				reached := strings.Contains(out, "fault point "+step)
				if !reached && err != nil {
					t.Fatalf("%s: not reached, and it failed: %v\n%s", when, err, out)
				}
				if out, err = moveKillProcess(dir, "lists", ""); err != nil {
					t.Fatalf("%s, the start: %v\n%s", when, err, out)
				}
				_, held, _ := strings.Cut(out, "dev holds: ")
				held, _, _ = strings.Cut(held, "\n")
				before := held == "board:"+tasks+" next: ;" || do == "delete list " && held == "board:"+tasks+" general: ; next: ;"
				// Stopped with the tasks in both lists' files: their copy on the new
				// list is the newer, its history says it came there ("listed"), and
				// the list to delete is left, empty.
				left := held == "board: ; "+after
				if !before && !left && held != after || !reached && held != after {
					t.Errorf("%s (%v): dev holds %q", when, reached, held)
				}
				if !reached {
					if n == 1 && step != "durable" {
						t.Errorf("no kill at a %s: the sweep tests nothing there", step)
					}
					break
				}
			}
		}
	}
}

// moveKillTagFiles: the files of dev and of alice's own that
// moveKillTagged has name the tag old.
var moveKillTagFiles = []string{"dev/tag.md", "dev/_tasks/lists.json", "~/alice/home/tag.md", "~/alice/home/_tasks/lists.json"}

// moveKillTagged: moveKillTagFiles written, a page's embed and a tab of
// each store naming the tag old.
func moveKillTagged(t *testing.T, wk *Wiki, alice access.Asker) {
	tab := `[{"name": "T", "filter": "#old"}]`
	board := `{"lists": [{"name": "board", "owners": ["alice"], "tabs": ` + tab + `}]}`
	for i, text := range []string{"[[tasks: tag=old]]\n", board, "[[tasks: tag=old]]\n", `{"lists": [], "mine_tabs": ` + tab + `}`} {
		if _, err := wk.Store.LandWrites(t.Context(), store.Landing{User: alice.Name, Message: "Tag", Writes: []storage.Write{{Rel: moveKillTagFiles[i], Text: &text}}}); err != nil {
			t.Fatal(err)
		}
	}
}

// moveKillTags: moveKillTagFiles of the wiki in dir by their names, and
// their repositories' heads; an error, after what when says, where one names
// both tags or neither, or the list has lost its owner.
func moveKillTags(t *testing.T, when, dir string) (files map[string]string, heads string) {
	t.Helper()
	files = map[string]string{}
	for _, rel := range moveKillTagFiles {
		file := filepath.Join(dir, filepath.FromSlash(rel))
		text := plaintest.FileText(t, file)
		if strings.Contains(text, "old") == strings.Contains(text, "new") || strings.Contains(text, "board") && !strings.Contains(text, `"owners": ["alice"]`) {
			t.Errorf("%s: %s:\n%s", when, rel, text)
		}
		head, err := exec.Command("git", "-C", filepath.Dir(file), "rev-parse", "HEAD").Output()
		if err != nil {
			t.Fatal(err)
		}
		files[rel], heads = text, heads+string(head)
	}
	return files, heads
}

// moveKillTagMade: how many of files name the tag new.
func moveKillTagMade(files map[string]string) (n int) {
	for _, text := range files {
		if strings.Contains(text, "new") {
			n++
		}
	}
	return n
}

// A tag's rename in two stores killed at each write, durable write and
// commit in turn, then started twice: each page and each list's tabs have the
// one name or the other, whole, the list its owner, and no start changes a
// file. The rename made again takes what is left.
func TestMoveKilledRenamingATagLosesNothing(t *testing.T) {
	t.Parallel()
	seeded := moveKillSeeded(t)
	if out, err := moveKillProcess(seeded, "tag", ""); err != nil {
		t.Fatalf("tag: %v\n%s", err, out)
	}
	const do = "rename tag"
	all, halves := len(moveKillTagFiles), 0
	for _, step := range []string{"write", "durable", "commit"} {
		for n := 1; ; n++ {
			if n > 60 {
				t.Fatalf("%s with more than 60 writes: the loop doesn't end", do)
			}
			dir := t.TempDir()
			moveKillCopy(t, seeded, dir)
			out, err := moveKillProcess(dir, do, step+":"+strconv.Itoa(n)+":kill")
			reached := strings.Contains(out, "fault point "+step)
			if !reached && err != nil {
				t.Fatalf("%s %d not reached, and %s failed: %v\n%s", step, n, do, err, out)
			}
			when := fmt.Sprintf("%s killed at %s %d", do, step, n)
			killed, _ := moveKillTags(t, when, dir)
			moveKillStart(t, dir)
			_, heads := moveKillTags(t, when, dir)
			moveKillStart(t, dir)
			if now, last := moveKillTags(t, when, dir); !maps.Equal(now, killed) || last != heads {
				t.Errorf("%s: two starts changed %v to %v, or the second committed", when, killed, now)
			}
			made := moveKillTagMade(killed)
			if made > 0 && made < all {
				halves++
			}
			if made < all {
				if out, err := moveKillProcess(dir, do, ""); err != nil {
					t.Errorf("%s, made again: %v\n%s", when, err, out)
				}
			}
			if again, _ := moveKillTags(t, when, dir); moveKillTagMade(again) != all || !reached && made != all {
				t.Errorf("%s (%v): %d files at #new, made again %d, want %d", when, reached, made, moveKillTagMade(again), all)
			}
			if !reached {
				if n == 1 {
					t.Errorf("%s: no kill at a %s: the sweep tests nothing there", do, step)
				}
				break
			}
		}
	}
	if halves == 0 {
		t.Error("no kill left the rename made in part")
	}
}

// A line cut from a page and made a task, both changes undone at once in
// their one space, killed at each write, durable write and commit in turn:
// after the next start the line is on the page or an open task, or both,
// never in neither. The mirror, a task's words moved to a page, isn't kept
// so: there the page is what loses them, and one order of the writes can't
// serve both.
func TestMoveKilledUndoingALineMadeATaskKeepsTheLine(t *testing.T) {
	t.Parallel()
	seeded := moveKillSeeded(t)
	if out, err := moveKillProcess(seeded, "line to task", ""); err != nil {
		t.Fatalf("line to task: %v\n%s", err, out)
	}
	for _, step := range []string{"write", "durable", "commit"} {
		for n := 1; ; n++ {
			if n > 60 {
				t.Fatal("an undo with more than 60 writes: the loop doesn't end")
			}
			dir := t.TempDir()
			moveKillCopy(t, seeded, dir)
			out, err := moveKillProcess(dir, "undo line", step+":"+strconv.Itoa(n)+":kill")
			reached := strings.Contains(out, "fault point "+step)
			if !reached && err != nil {
				t.Fatalf("%s %d not reached, and the undo failed: %v\n%s", step, n, err, out)
			}
			if out, err = moveKillProcess(dir, "lists", ""); err != nil {
				t.Fatalf("killed at %s %d, the start: %v\n%s", step, n, err, out)
			}
			_, held, _ := strings.Cut(out, "dev holds: ")
			held, _, _ = strings.Cut(held, "\n")
			onPage := strings.Contains(plaintest.FileText(t, filepath.Join(dir, "dev", "plan.md")), moveKillLine)
			aTask := strings.Contains(held, moveKillLine)
			if !onPage && !aTask {
				t.Errorf("killed at %s %d: the line is in neither place; dev holds %q", step, n, held)
			}
			if !reached {
				if !onPage || aTask {
					t.Errorf("undone, not killed: on the page %v, a task %v; want it on the page alone", onPage, aTask)
				}
				if n == 1 {
					t.Errorf("no kill at a %s: the sweep tests nothing there", step)
				}
				break
			}
		}
	}
}

// moveKillLine: the line of dev/plan that "line to task" makes a task.
const moveKillLine = "Text of the page"

// moveKillLists: dev's lists, each with the titles of its open tasks as
// its files hold them, a task on a list dev doesn't have under "?" and
// that list's name.
func moveKillLists(wk *Wiki, alice access.Asker) string {
	dev := taskmodel.SpaceOwner("dev")
	on := map[string][]string{}
	for _, l := range wk.Tasks.TaskFiles.ReadLists(dev).Lists {
		on[l.Name] = nil
	}
	for _, x := range wk.Tasks.TaskFiles.Open(alice) {
		if x.Owner != dev {
			continue
		}
		name := x.List
		if _, ok := on[name]; !ok {
			name = "?" + name
		}
		on[name] = append(on[name], x.Title)
	}
	var out []string
	for _, name := range slices.Sorted(maps.Keys(on)) {
		slices.Sort(on[name])
		out = append(out, name+": "+strings.Join(on[name], ", ")+";")
	}
	return strings.Join(out, " ")
}

// moveKillSaid: the pages and tasks bob and carol see, a line each.
func moveKillSaid(t *testing.T, wk *Wiki) (said string) {
	for _, name := range []string{"bob", "carol"} {
		who := access.AsUser(name)
		found, err := wk.Access.SeenPagesStrict(who, "")
		if err != nil {
			t.Error(err)
		}
		pages, tasks := []string{}, []string{}
		for _, p := range found {
			pages = append(pages, p.Slug)
		}
		for _, x := range wk.Tasks.TaskFiles.Open(who) {
			tasks = append(tasks, fmt.Sprintf("%v %s", x.Owner, x.Title))
		}
		slices.Sort(pages)
		slices.Sort(tasks)
		said += fmt.Sprintf("look: %s sees: %q %q\n", name, pages, tasks)
	}
	return said
}

// moveKillCopy: the wiki in from copied whole into the folder to.
func moveKillCopy(t *testing.T, from, to string) {
	t.Helper()
	if out, err := exec.Command("cp", "-a", from+"/.", to).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

// moveKillProcess: this test run again to do do with the wiki in dir,
// with ZONE_FAULT=fault ("": none); its output and error.
func moveKillProcess(dir, do, fault string) (string, error) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestMoveKilledAtAnyStepLosesNothing$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), "MOVE_KILL_DO="+do, "ZONE_DATA="+dir, "ZONE_FAULT="+fault)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// moveKillRun: Zonewiki started on the wiki in ZONE_DATA, then what do
// names: the seed, a move, a list's rename or delete (targets: the lists its
// tasks go to made), a tag written, its rename, a line made a task, that
// undone, the space ops reopened and dev's list deleted (settle), dev's lists
// said, or who sees what (look), or nothing more (start).
// Its clock stands still: the states compared are of several runs, and a
// task's history says the minute each thing was done in. For a list's delete
// it was set back an hour: a copy's times don't tell which is the later.
func moveKillRun(t *testing.T, do string) {
	wk := NewWiki()
	at := time.Date(2026, 1, 5, 9, 30, 0, 0, time.UTC)
	if strings.HasPrefix(do, "delete list ") {
		at = at.Add(-time.Hour)
	}
	plaintest.Set(t, &wk.Store.Clock, func() time.Time { return at })
	wk.MakeReady(wk.StartFromSettings(wk.OpenFolder(false)))
	defer wk.Settle()
	alice := access.AsUser("alice")
	if do == "seed" {
		moveKillSeed(t, wk, alice)
		return
	}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		var err error
		switch do {
		case "list":
			_, asked := wk.Tasks.SetListPlaceOp(ph, alice, "dev/board", "ops", "", "")
			_, err = wk.Tasks.SetListPlaceOp(ph, alice, "dev/board", "ops", sharedtest.DigestOf(asked), "")
		case "rename renamed", "rename ahead":
			_, err = wk.Tasks.RenameListOp(ph, alice, "dev/board", strings.TrimPrefix(do, "rename "), "")
		case "tag":
			moveKillTagged(t, wk, alice)
		case "rename tag":
			_, err = wk.Content.RenameTagOp(ph, alice, "old", "new", false, "")
		case "line to task":
			data := jsonobj.Obj{}
			data.Set("title", moveKillLine)
			data.Set("list", "dev/board")
			if _, err := wk.Tasks.CreateTask(alice, data, "Add a task"); err != nil {
				t.Fatal(err)
			}
			_, _, _, err = wk.Pages.ChangePageOp(ph, alice, "dev/plan", "Cut", "", false, func(old string) (string, error) {
				return strings.Replace(old, moveKillLine, "Another text", 1), nil
			})
		case "undo line":
			last, gitErr := exec.Command("git", "-C", filepath.Join(wk.Store.Cfg.Data, "dev"), "log", "-2", "--format=%H@dev").Output()
			changes, formErr := wk.Pages.UndoVersions(strings.Fields(string(last)))
			if err = errors.Join(gitErr, formErr); err == nil {
				_, err = wk.Content.UndoChangesOp(ph, alice, changes, "", nil)
			}
		case "targets":
			for name, space := range map[string]string{"plans": "ops", "next": "dev"} {
				if _, err := wk.Tasks.CreateListOp(ph, alice, name, false, false, space, ""); err != nil {
					t.Error(err)
				}
			}
		case "delete list ops/plans", "delete list dev/next", "delete list ":
			to := strings.TrimPrefix(do, "delete list ")
			_, err = wk.Tasks.DeleteListOp(ph, alice, "dev/board", to, false, "", "")
			if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
				_, err = wk.Tasks.DeleteListOp(ph, alice, "dev/board", to, false, ask.Digest(), "")
			}
		case "settle":
			asked := wk.Spaces.RestoreSpaceOp(ph, alice, "ops", "")
			if err = wk.Spaces.RestoreSpaceOp(ph, alice, "ops", sharedtest.DigestOf(asked)); err == nil {
				_, err = wk.Tasks.DeleteListOp(ph, alice, "dev/board", "", false, "", "")
			}
		case "look":
			fmt.Print(moveKillSaid(t, wk))
		case "lists":
			fmt.Printf("dev holds: %s\n", moveKillLists(wk, alice))
		case "page":
			_, _, err = wk.Pages.RenamePageOp(ph, alice, "dev/plan", "ops/plan", "", yesTo(wk, alice, "dev/plan", "ops/plan"))
		case "folder":
			_, _, _, err = wk.Pages.MoveFolderOp(ph, alice, "dev/f", "ops/f", "", folderYes(wk, alice, "dev/f", "ops/f"))
		}
		if err != nil {
			t.Error(err)
		}
	})
}

// moveKillSeeded: the folder of a wiki with moveKillSeed's spaces, alice
// (an admin, an owner of both), bob, who reads dev alone of the two, and
// carol, who reads ops alone. It was started once since: what a first start
// writes is no write of the moves counted after.
func moveKillSeeded(t *testing.T) string {
	t.Helper()
	wk := namingWiki(t, true)
	wk.Settle()
	users := plaintest.FileText(t, wk.Store.ConfigPath())
	for _, name := range []string{"bob", "carol"} {
		users += "\n[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n"
	}
	if err := os.WriteFile(wk.Store.ConfigPath(), []byte(users), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, do := range []string{"seed", "start"} {
		if out, err := moveKillProcess(wk.Store.Cfg.Data, do, ""); err != nil {
			t.Fatalf("the %s: %v\n%s", do, err, out)
		}
	}
	return wk.Store.Cfg.Data
}

// moveKillSeed: the spaces dev and ops, in dev a page, a folder and a list
// with a task that has a file, and pages in both that link to them.
func moveKillSeed(t *testing.T, wk *Wiki, alice access.Asker) {
	for name, reader := range map[string]string{"dev": "bob", "ops": "carol"} {
		if _, err := wk.Spaces.MakeSpaceOp(alice, name, "", []people.SpaceEntry{{Who: reader, Role: people.SpaceWrites}}); err != nil {
			t.Fatal(err)
		}
	}
	land := func(rel, text string) {
		if _, err := wk.Store.LandWrites(t.Context(), store.Landing{User: "alice", Message: commitwords.Subject("Seed " + filepath.Base(rel)), Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
			t.Fatal(err)
		}
	}
	land("dev/plan.md", "# Plan\n\nText of the page\n")
	land("dev/f/one.md", "# One\n\nText of the first\n")
	land("dev/f/two.md", "# Two\n\nText of the second, [[one]]\n")
	land("ops/links.md", "# Links\n\n[[/dev/plan]] [[/dev/f/one]]\n")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Tasks.CreateListOp(ph, alice, "board", false, false, "dev", ""); err != nil {
			t.Fatal(err)
		}
	})
	for _, title := range []string{"Second on the list", "Task on the list"} {
		data := jsonobj.Obj{}
		data.Set("title", title)
		data.Set("list", "dev/board")
		task, err := wk.Tasks.CreateTask(alice, data, "Add a task")
		if err != nil {
			t.Fatal(err)
		}
		if title == "Task on the list" {
			land(fmt.Sprintf("dev/_tasks/files/%s/_assets/a.pdf", task.ID), "bytes of the task's file")
		}
	}
}
