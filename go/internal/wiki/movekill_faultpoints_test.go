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

// moveKillFiles: what each kind of move takes from dev to ops, by a mark
// in the text of each file (or its bytes) that no other file has.
var moveKillFiles = map[string][]string{
	"list":   {"Task on the list", "bytes of the task's file"},
	"page":   {"Text of the page"},
	"folder": {"Text of the first", "Text of the second"},
	// deleted, its tasks into a list of ops
	"delete list ops/plans": {"Task on the list", "bytes of the task's file"},
}

// A list (its task has a file), a page and a folder moved from dev to
// ops by Zonewiki's own doors, killed at each write, durable write and
// commit of the move in turn (the fault matrix's build, each run a
// process of its own), then started: everything it takes is in dev alone
// or in ops alone, never in both, each repository clean and no intent
// left. The same where that start is killed too, at each of its writes
// and commits in turn, and a second one follows.
func TestMoveKilledAtEachWriteIsBeforeOrAfterAtTheNextStart(t *testing.T) {
	if do := os.Getenv("MOVE_KILL_DO"); do != "" {
		moveKillRun(t, do)
		return
	}
	t.Parallel()
	seeded := moveKillSeeded(t)
	for _, kind := range []string{"list", "page", "folder"} {
		t.Run(kind, func(t *testing.T) {
			for _, step := range []string{"write", "durable", "commit"} {
				n := 1
				for ; moveKillAt(t, seeded, kind, step, n); n++ {
					if n > 60 {
						t.Fatal("a move with more than 60 writes: the loop doesn't end")
					}
				}
				if n == 1 {
					t.Errorf("no kill at a %s: the sweep tests nothing there", step)
				}
			}
		})
	}
}

// moveKillEdits: what each kind of move has edited at its old place while
// its first part is half placed: the text, on the page (none: a task's
// title), and a file of ops its first part writes, which a folder in its
// place keeps a start from judging.
var moveKillEdits = map[string]struct{ text, page, hinder string }{
	"list":   {"Task on the list", "", "ops/_tasks/lists.json"},
	"page":   {"Text of the page", "dev/plan", "ops/links.md"},
	"folder": {"Text of the second", "dev/f/two", "ops/links.md"},
}

// A move killed at each write and commit up to the first write at the old
// place, and what it takes edited there before a start can finish it: by
// hand while Zonewiki is stopped, or, before the move's first commit, in
// Zonewiki after a start that couldn't judge the first part and kept the
// record. With nothing in the new place yet, the start drops the record
// and all is as before the move, with the edit. Else the new space gets
// the whole of it as it was moved, in one commit, and the old copy stays
// whole with the edit, its removal left for an admin (the start's rules 6
// and 7 in docs/spec/spaces.md), a list's entry with it. Who reads one of the spaces alone sees that one's copy alone,
// and a second start changes nothing. The old copy taken away, the next
// start closes the record, and the move is as one never stopped.
func TestMoveKilledThenItsOldPlaceEditedStaysThere(t *testing.T) {
	t.Parallel()
	seeded := moveKillSeeded(t)
	for _, kind := range []string{"list", "page", "folder"} {
		t.Run(kind, func(t *testing.T) {
			before, moved := moveKillHeld(t, seeded), moveKillWhole(t, seeded, kind)
			none, half, whole, after := 0, 0, 0, 0
			for n := 0; ; n++ {
				at := "write:" + strconv.Itoa(n)
				if n == 0 { // the first part whole, not committed
					at = "commit:1"
				}
				killed := t.TempDir()
				moveKillCopy(t, seeded, killed)
				out, err := moveKillProcess(killed, kind, at+":kill")
				held := moveKillHeld(t, killed)
				if err == nil || !maps.Equal(held.dev, before.dev) { // at its end, or at the old place
					break
				}
				if !strings.Contains(out, "fault point ") {
					t.Fatalf("%s not reached: %v\n%s", at, err, out)
				}
				ways := []string{"by hand", "in Zonewiki"}
				switch placed := !maps.Equal(held.ops, before.ops); {
				case moveKillCommits(t, killed) != moveKillCommits(t, seeded):
					after++
					ways = ways[:1]
				case !placed:
					none++
				case !maps.Equal(held.ops, moved.ops):
					half++
				default:
					whole++
				}
				for _, way := range ways {
					t.Run(at+" "+way, func(t *testing.T) { moveKillEdited(t, killed, kind, way, before, moved) })
				}
			}
			if none == 0 || half == 0 || whole == 0 || after == 0 {
				t.Errorf("%d kills with nothing placed, %d with the first part half placed, %d with it whole, %d after its commit; want each", none, half, whole, after)
			}
		})
	}
}

// moveKillEdited: a copy of the wiki in killed with what kind moves edited
// at the old place (way), started twice, then settled as an admin does;
// before and moved: what the spaces hold before the move and after one not
// stopped.
func moveKillEdited(t *testing.T, killed, kind, way string, before, moved moveKillState) {
	dir := t.TempDir()
	moveKillCopy(t, killed, dir)
	placed := !maps.Equal(moveKillHeld(t, dir).ops, before.ops)
	if way == "by hand" {
		moveKillEditByHand(t, dir, moveKillEdits[kind].text)
	} else {
		moveKillInside(t, dir, kind, "edit")
	}
	want := moveKillHeld(t, dir)
	record, commits, lists := "none", 0, "board: Second on the list, Task on the list;"
	if kind == "list" {
		lists = "board: Second on the list, Task on the list, edited;"
	}
	if placed {
		record, commits, want.ops, want.opsLeft = "ops landed, dev left", 1, moved.ops, ""
	}
	if kind == "list" {
		want.devLeft = "" // a start commits a task file edited by hand, one of a part left for an admin too
	}
	started := moveKillStart(t, dir)
	started.is(t, "the start", want, record, lists)
	if n := moveKillCommits(t, dir) - moveKillCommits(t, before.at); n != commits {
		t.Errorf("%d commits in ops since before the move, want %d", n, commits)
	}
	moveKillStart(t, dir).same(t, started)
	if !placed {
		return
	}
	if way == "by hand" {
		moveKillCloses(t, dir, false)
	}
	if kind == "list" { // on the host: its folder, and its task's files, which the record names too
		for _, of := range []string{"lists/board", "files"} {
			if err := os.RemoveAll(filepath.Join(dir, "dev", "_tasks", filepath.FromSlash(of))); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, "dev", "_tasks", "lists.json"), []byte(moved.dev["/_tasks/lists.json"]), 0o644); err != nil {
			t.Fatal(err)
		}
		for line := range strings.Lines(moveKillLeft(t, dir, "dev")) {
			if strings.HasPrefix(line, " D _tasks/files/") { // no start commits an upload taken away by hand
				moved.devLeft += line
			}
		}
	} else if out, err := moveKillProcess(dir, "clear "+kind, ""); err != nil {
		t.Fatalf("the old copy deleted: %v\n%s", err, out)
	}
	settled := moveKillStart(t, dir)
	settled.is(t, "the start after the old copy was taken away", moved, "none", moveKillListsAfter(kind))
	moveKillStart(t, dir).same(t, settled)
	if way == "by hand" {
		moveKillCloses(t, dir, true)
	}
}

// moveKillState: what the wiki in at holds: the files of dev and ops
// (moveKillSpace), what git has uncommitted in each (git status's lines),
// their heads, and what moveKillRun's look said of it at the start before
// ("" where none was made).
type moveKillState struct {
	at               string
	dev, ops         map[string]string
	devLeft, opsLeft string
	heads, look      string
}

// moveKillHeld: the state of the wiki in dir as it lies there.
func moveKillHeld(t *testing.T, dir string) moveKillState {
	t.Helper()
	s := moveKillState{at: dir, dev: moveKillSpace(t, dir, "dev"), ops: moveKillSpace(t, dir, "ops")}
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
	}
	return s
}

// is: s, after what when says, holds want's files in each space, those
// alone uncommitted that want has so, its record is record (its parts' states; none), dev's lists are lists
// (moveKillLists), and who reads one space alone sees that one's pages and
// tasks alone.
func (s moveKillState) is(t *testing.T, when string, want moveKillState, record, lists string) {
	t.Helper()
	if !maps.Equal(s.dev, want.dev) {
		t.Errorf("%s: dev holds %v, want %v", when, s.dev, want.dev)
	}
	if !maps.Equal(s.ops, want.ops) {
		t.Errorf("%s: ops holds %v, want %v", when, s.ops, want.ops)
	}
	if s.devLeft != want.devLeft || s.opsLeft != want.opsLeft {
		t.Errorf("%s: uncommitted in dev %q, want %q; in ops %q, want %q", when, s.devLeft, want.devLeft, s.opsLeft, want.opsLeft)
	}
	look := "record: " + record + "\ndev holds: " + lists + "\n"
	for _, c := range []struct {
		user, space string
		files       map[string]string
	}{{"bob", "dev", want.dev}, {"carol", "ops", want.ops}} {
		pages, tasks := []string{"main/index"}, []string{}
		for name, text := range c.files {
			if page, ok := strings.CutSuffix(name, ".md"); ok {
				pages = append(pages, c.space+page)
			}
			for _, title := range []string{"Second on the list", "Task on the list, edited", "Task on the list"} {
				if strings.Contains(text, `"`+title+`"`) {
					tasks = append(tasks, "@"+c.space+" "+title)
				}
			}
		}
		slices.Sort(pages)
		slices.Sort(tasks)
		look += fmt.Sprintf("%s sees: %q %q\n", c.user, pages, tasks)
	}
	if s.look != look {
		t.Errorf("%s:\n%swant\n%s", when, s.look, look)
	}
}

// same: s, after one more start, is as was, no commit made either.
func (s moveKillState) same(t *testing.T, was moveKillState) {
	t.Helper()
	if !maps.Equal(s.dev, was.dev) || !maps.Equal(s.ops, was.ops) || s.devLeft != was.devLeft || s.opsLeft != was.opsLeft || s.heads != was.heads || s.look != was.look {
		t.Errorf("one more start changed\n%+v\nto\n%+v", was, s)
	}
}

// moveKillWhole: the state after the move kind, not stopped, of a copy of
// the wiki in seeded.
func moveKillWhole(t *testing.T, seeded, kind string) moveKillState {
	t.Helper()
	dir := t.TempDir()
	moveKillCopy(t, seeded, dir)
	if out, err := moveKillProcess(dir, kind, ""); err != nil {
		t.Fatalf("the move: %v\n%s", err, out)
	}
	return moveKillHeld(t, dir)
}

// moveKillListsAfter: dev's lists (moveKillLists) after the move kind.
func moveKillListsAfter(kind string) string {
	if kind == "list" {
		return ""
	}
	return "board: Second on the list, Task on the list;"
}

// moveKillCloses: whether each space of the wiki in dir can be closed, as
// want says: not while a record names it. Tried on copies.
func moveKillCloses(t *testing.T, dir string, want bool) {
	t.Helper()
	for _, space := range []string{"dev", "ops"} {
		copied := t.TempDir()
		moveKillCopy(t, dir, copied)
		out, err := moveKillProcess(copied, "close "+space, "")
		if refused := strings.Contains(out, space+" can't be closed, reopened or deleted now"); (err == nil) != want || refused == want {
			t.Errorf("closing %s: %v, want it to go: %v\n%s", space, err, want, out)
		}
	}
}

// moveKillUnrecord: the record of the wiki in dir taken away, as an admin
// does on the host.
func moveKillUnrecord(t *testing.T, dir string) {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(dir, ".zone", "sequences", "*"))
	if err != nil || len(found) != 1 {
		t.Fatalf("records %v, %v; want one", found, err)
	}
	if err := os.RemoveAll(found[0]); err != nil {
		t.Fatal(err)
	}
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

// A move of a page or a folder killed at each write before its first
// commit and at that commit, and its page, or one of the folder's, deleted
// at the old place before a start can finish it: by hand, or in Zonewiki
// after a start that kept the record. With some of the first part still to
// come, the start puts nothing more, so the deleted page doesn't come up
// in the new space, and leaves the move for an admin (the start's rule 5
// in docs/spec/spaces.md). With all of it in the new place already, the
// start finishes the move (rule 3).
func TestMoveKilledThenItsOldPageDeletedPutsNothing(t *testing.T) {
	t.Parallel()
	seeded := moveKillSeeded(t)
	for kind, page := range map[string]string{"page": "dev/plan.md", "folder": "dev/f/two.md"} {
		before, moved := moveKillHeld(t, seeded), moveKillWhole(t, seeded, kind)
		half, whole := 0, 0
		for n := 0; ; n++ {
			at := "write:" + strconv.Itoa(n)
			if n == 0 { // the first part whole, not committed
				at = "commit:1"
			}
			killed := t.TempDir()
			moveKillCopy(t, seeded, killed)
			if out, err := moveKillProcess(killed, kind, at+":kill"); !strings.Contains(out, "fault point ") {
				t.Fatalf("%s not reached: %v\n%s", at, err, out)
			}
			if moveKillCommits(t, killed) != moveKillCommits(t, seeded) {
				break
			}
			ops := moveKillHeld(t, killed).ops
			if maps.Equal(ops, before.ops) {
				continue // nothing placed yet
			}
			does := moveKillDeletedHalf
			if maps.Equal(ops, moved.ops) {
				does = moveKillDeletedWhole
				whole++
			} else {
				half++
			}
			for _, way := range []string{"by hand", "in Zonewiki"} {
				t.Run(kind+" "+at+" "+way, func(t *testing.T) {
					dir := t.TempDir()
					moveKillCopy(t, killed, dir)
					if way == "in Zonewiki" {
						moveKillInside(t, dir, kind, "delete")
					} else if err := os.Remove(filepath.Join(dir, filepath.FromSlash(page))); err != nil {
						t.Fatal(err)
					}
					does(t, dir, kind, before, moved)
				})
			}
		}
		if half == 0 || whole == 0 {
			t.Errorf("%s: %d kills with its first part half placed, %d with it whole; want both", kind, half, whole)
		}
	}
}

// moveKillDeletedHalf: the wiki in dir, a page of the move kind deleted at
// the old place with its first part half placed, started twice: no file and
// no commit more in either space, both parts left. An admin then takes the
// copies in the new space and the record away: a start changes nothing
// more, and the spaces can be closed again.
func moveKillDeletedHalf(t *testing.T, dir, kind string, before, _ moveKillState) {
	want := moveKillHeld(t, dir)
	started := moveKillStart(t, dir)
	started.is(t, "the start", want, "ops left, dev left", moveKillListsAfter(kind))
	if started.heads != want.heads {
		t.Error("the start committed")
	}
	moveKillStart(t, dir).same(t, started)
	moveKillCloses(t, dir, false)
	for name := range want.ops {
		if _, ok := before.ops[name]; !ok {
			if err := os.Remove(filepath.Join(dir, "ops", name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	moveKillUnrecord(t, dir)
	want.ops, want.opsLeft = before.ops, ""
	settled := moveKillStart(t, dir)
	settled.is(t, "the start after the new copy and the record were taken away", want, "none", moveKillListsAfter(kind))
	moveKillStart(t, dir).same(t, settled)
	moveKillCloses(t, dir, true)
}

// moveKillDeletedWhole: the same with the first part whole, not committed:
// the start commits it, takes what is left of the old copy away and closes
// the record, as after a move not stopped.
func moveKillDeletedWhole(t *testing.T, dir, kind string, before, moved moveKillState) {
	started := moveKillStart(t, dir)
	started.is(t, "the start", moved, "none", moveKillListsAfter(kind))
	if n := moveKillCommits(t, dir) - moveKillCommits(t, before.at); n != 1 {
		t.Errorf("%d commits in ops since before the move, want one", n)
	}
	moveKillLook(t, dir, kind, "the start")
	moveKillStart(t, dir).same(t, started)
	moveKillCloses(t, dir, true)
}

// A list moved, killed after its first commit, and its new space closed by
// hand before the start: both spaces keep it whole, and what the start had
// still to take away at the old place is left for an admin (the start's
// rule 6 in docs/spec/spaces.md), a second start changing nothing. While
// the record is there the new space can't be reopened; once an admin has
// taken it away, it can, and the old list be deleted: the copy in the new
// space keeps its task and the task's file.
func TestMoveKilledThenItsNewSpaceClosedCanBeSettled(t *testing.T) {
	t.Parallel()
	dir := moveKillSeeded(t)
	before, moved := moveKillHeld(t, dir), moveKillWhole(t, dir, "list")
	if out, err := moveKillProcess(dir, "list", "commit:2:kill"); !strings.Contains(out, "fault point ") {
		t.Fatalf("commit:2 not reached: %v\n%s", err, out)
	}
	for rel, text := range before.dev { // killed at dev's own commit, its files are taken away: as they were
		file := filepath.Join(dir, "dev", filepath.FromSlash(rel))
		if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o777), os.WriteFile(file, []byte(text), 0o666)); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, ".zone", "spaces", "ops")
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append(text, "\nended = yes\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
	const lists = "dev holds: board: Second on the list, Task on the list;\n"
	started := moveKillStart(t, dir)
	if !maps.Equal(started.dev, before.dev) || !maps.Equal(started.ops, moved.ops) {
		t.Errorf("the start: dev holds %v, ops %v; want the list whole in both", started.dev, started.ops)
	}
	const seen = lists + `bob sees: ["dev/f/one" "dev/f/two" "dev/plan" "main/index"] ["@dev Second on the list" "@dev Task on the list"]
carol sees: ["main/index"] []
`
	if want := "record: ops landed, dev left\n" + seen; started.look != want {
		t.Errorf("the start:\n%swant\n%s", started.look, want)
	}
	moveKillStart(t, dir).same(t, started)
	if out, err := moveKillProcess(dir, "settle", ""); err == nil || !strings.Contains(out, "ops can't be closed, reopened or deleted now") {
		t.Errorf("settling it with the record there: %v, want the reopening refused\n%s", err, out)
	}
	moveKillUnrecord(t, dir)
	if s := moveKillStart(t, dir); s.look != "record: none\n"+seen || !maps.Equal(s.dev, before.dev) || !maps.Equal(s.ops, moved.ops) {
		t.Errorf("the start after the record was taken away:\n%sdev holds %v, ops %v; want the list whole in both", s.look, s.dev, s.ops)
	}
	if out, err := moveKillProcess(dir, "settle", ""); err != nil {
		t.Fatalf("settling it: %v\n%s", err, out)
	}
	ops := moveKillSpace(t, dir, "ops")
	if got := ops["/_tasks/lists/board/tasks.json"]; !strings.Contains(got, "Task on the list") {
		t.Errorf("ops' copy of the list holds %q, want it whole after dev's was deleted", got)
	}
	for name, b := range moved.ops {
		if strings.HasPrefix(name, "/_tasks/files/") && ops[name] != b {
			t.Errorf("ops' %s holds %q, want %q after dev's list was deleted", name, ops[name], b)
		}
	}
}

// moveKillEditByHand: text, in a file of dev in the wiki in dir, with
// ", edited" after it.
func moveKillEditByHand(t *testing.T, dir, text string) {
	t.Helper()
	edited := 0
	for path, b := range moveKillTexts(t, filepath.Join(dir, "dev")) {
		if strings.Contains(b, text) {
			edited++
			if err := os.WriteFile(path, []byte(strings.Replace(b, text, text+", edited", 1)), 0o666); err != nil {
				t.Fatal(err)
			}
		}
	}
	if edited != 1 {
		t.Fatalf("%q edited in %d files, want one", text, edited)
	}
}

// moveKillInside: the wiki in dir started while a folder lies where the
// move kind's first part writes a file, what it moves edited or deleted in
// it (does, moveKillRun's word), then the folder taken away again. An open
// intent is still there after.
func moveKillInside(t *testing.T, dir, kind, does string) {
	t.Helper()
	intents := func() int {
		es, _ := os.ReadDir(filepath.Join(dir, ".zone", "sequences"))
		return len(es)
	}
	open := intents()
	file, away := filepath.Join(dir, filepath.FromSlash(moveKillEdits[kind].hinder)), filepath.Join(t.TempDir(), "away")
	had := os.Rename(file, away) == nil
	if err := os.MkdirAll(file, 0o777); err != nil {
		t.Fatal(err)
	}
	if out, err := moveKillProcess(dir, does+" "+kind, ""); err != nil {
		t.Fatalf("the change in Zonewiki: %v\n%s", err, out)
	}
	if n := intents(); n != open {
		t.Fatalf("%d intents after the start that couldn't judge, %d before", n, open)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if had {
		if err := os.Rename(away, file); err != nil {
			t.Fatal(err)
		}
	}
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

// A list deleted, its tasks into a list of another space, of its own or
// into its space's general, made for them, killed at each write, durable write and commit in turn: after the next
// start its two tasks are on one list there is, each once: on it, as it is
// still among the lists, or on the one they go to; into another space all
// of it is in one of the two alone, with no intent left (moveKillLook).
func TestMoveKilledDeletingAListLeavesNoTaskWithoutOne(t *testing.T) {
	seeded := moveKillSeeded(t)
	if out, err := moveKillProcess(seeded, "targets", ""); err != nil {
		t.Fatalf("the lists they go to: %v\n%s", err, out)
	}
	const tasks = " Second on the list, Task on the list;"
	for do, after := range map[string]string{"delete list ops/plans": "next: ;", "delete list dev/next": "next:" + tasks, "delete list ": "general:" + tasks + " next: ;"} {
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
				_, across := moveKillFiles[do]
				left := !across && held == "board: ; "+after
				if !before && !left && held != after || !reached && held != after {
					t.Errorf("%s (%v): dev holds %q", when, reached, held)
				}
				if across {
					moveKillLook(t, dir, do, when)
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

// A tag's rename in two stores killed at each write, durable write and
// commit in turn: after the next start the pages and the tabs of both
// stores have the one name or the other, all alike, and the list its owner.
func TestMoveKilledRenamingATagIsBeforeOrAfter(t *testing.T) {
	t.Parallel()
	seeded := moveKillSeeded(t)
	if out, err := moveKillProcess(seeded, "tag", ""); err != nil {
		t.Fatalf("tag: %v\n%s", err, out)
	}
	const do = "rename tag"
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
			if out, err = moveKillProcess(dir, "start", ""); err != nil {
				t.Fatalf("%s killed at %s %d, the start: %v\n%s", do, step, n, err, out)
			}
			made := 0
			for _, rel := range moveKillTagFiles {
				text := plaintest.FileText(t, filepath.Join(dir, filepath.FromSlash(rel)))
				if strings.Contains(text, "new") {
					made++
				}
				if strings.Contains(text, "old") == strings.Contains(text, "new") || strings.Contains(text, "board") && !strings.Contains(text, `"owners": ["alice"]`) {
					t.Errorf("%s killed at %s %d: %s:\n%s", do, step, n, rel, text)
				}
			}
			if made != len(moveKillTagFiles) && (made != 0 || !reached) {
				t.Errorf("%s killed at %s %d (%v): %d of %d files at #new", do, step, n, reached, made, len(moveKillTagFiles))
			}
			if !reached {
				if n == 1 {
					t.Errorf("%s: no kill at a %s: the sweep tests nothing there", do, step)
				}
				break
			}
		}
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

// moveKillSaid: the states of the parts of the open records, dev's lists
// (moveKillLists), and the pages and tasks bob and carol see, a line each.
func moveKillSaid(t *testing.T, wk *Wiki, alice access.Asker) string {
	open, err := wk.Store.OpenSequences()
	if err != nil {
		t.Error(err)
	}
	record := "none"
	for i, o := range open {
		if i > 0 {
			t.Errorf("%d records, want one at most", len(open))
		}
		var parts []string
		for _, p := range o.Parts {
			parts = append(parts, p.Store+" "+p.State)
		}
		record = strings.Join(parts, ", ")
	}
	said := "look: record: " + record + "\nlook: dev holds: " + moveKillLists(wk, alice) + "\n"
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

// moveKillAt: the move kind killed at its nth step, then the starts;
// false where it came to its end first.
func moveKillAt(t *testing.T, seeded, kind, step string, n int) bool {
	t.Helper()
	killed := t.TempDir()
	moveKillCopy(t, seeded, killed)
	at := step + ":" + strconv.Itoa(n)
	out, err := moveKillProcess(killed, kind, at+":kill")
	if !strings.Contains(out, "fault point "+step) {
		if err != nil {
			t.Fatalf("%s not reached, and the move failed: %v\n%s", at, err, out)
		}
		moveKillLook(t, killed, kind, "not killed")
		return false
	}
	for _, again := range []string{"write", "commit"} {
		for m := 1; ; m++ {
			dir := t.TempDir()
			moveKillCopy(t, killed, dir)
			second := again + ":" + strconv.Itoa(m)
			out, err := moveKillProcess(dir, "start", second+":kill")
			reached := strings.Contains(out, "fault point "+again)
			if !reached && err != nil {
				t.Fatalf("killed at %s, the start: %v\n%s", at, err, out)
			}
			if reached {
				if out, err := moveKillProcess(dir, "start", ""); err != nil {
					t.Fatalf("killed at %s and at %s of the start, the next: %v\n%s", at, second, err, out)
				}
				moveKillLook(t, dir, kind, "killed at "+at+", the start at "+second)
				continue
			}
			moveKillLook(t, dir, kind, "killed at "+at)
			break
		}
	}
	return true
}

// moveKillLook: the wiki in dir holds what kind moves in one space alone,
// is clean and has no intent (moveKillTexts); when says after what.
func moveKillLook(t *testing.T, dir, kind, when string) {
	t.Helper()
	in := map[string][]string{}
	for _, space := range []string{"dev", "ops"} {
		for _, b := range moveKillTexts(t, filepath.Join(dir, space)) {
			for _, mark := range moveKillFiles[kind] {
				if strings.Contains(b, mark) {
					in[space] = append(in[space], mark)
				}
			}
		}
		out, err := exec.Command("git", "-C", filepath.Join(dir, space), "status", "--porcelain").Output()
		if err != nil || len(out) > 0 {
			t.Errorf("%s: %s's repository: %q, %v; want it clean", when, space, out, err)
		}
		slices.Sort(in[space])
	}
	want := slices.Sorted(slices.Values(moveKillFiles[kind]))
	if dev, ops := in["dev"], in["ops"]; !(slices.Equal(dev, want) && len(ops) == 0) && !(slices.Equal(ops, want) && len(dev) == 0) {
		t.Errorf("%s: dev holds %q, ops %q; want %q in one of them alone", when, dev, ops, want)
	}
	if es, err := os.ReadDir(filepath.Join(dir, ".zone", "sequences")); len(es) > 0 || err != nil && !os.IsNotExist(err) {
		t.Errorf("%s: intents %v, %v; want none", when, es, err)
	}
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
	cmd := exec.Command(os.Args[0], "-test.run=^TestMoveKilledAtEachWriteIsBeforeOrAfterAtTheNextStart$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), "MOVE_KILL_DO="+do, "ZONE_DATA="+dir, "ZONE_FAULT="+fault)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// moveKillRun: Zonewiki started on the wiki in ZONE_DATA, then what do
// names: the seed, a move, an edit or deletion of what one moves, a list's
// rename or delete, a tag written, its rename (targets: the lists its tasks go to made), a line made a task, that undone, the old pages of a move deleted (clear), a space closed, the
// space ops reopened and dev's list deleted (settle), dev's lists said, or
// with them the record and who sees what (look), or nothing more (start).
// Its clock stands still: the states compared are of several runs, and a
// task's history says the minute each thing was done in.
func moveKillRun(t *testing.T, do string) {
	wk := NewWiki()
	plaintest.Set(t, &wk.Store.Clock, func() time.Time { return time.Date(2026, 1, 5, 9, 30, 0, 0, time.UTC) })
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
			_, _, _, err = wk.Pages.ChangePageOp(ph, alice, "dev/plan", "Cut", "", func(old string) (string, error) {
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
		case "edit list":
			for _, x := range wk.Tasks.TaskFiles.Open(alice) {
				if text := moveKillEdits["list"].text; x.Title == text {
					data := jsonobj.Obj{}
					data.Set("title", text+", edited")
					_, err = wk.Tasks.UpdateTask(alice, x.ID, data, "")
				}
			}
		case "edit page", "edit folder":
			at := moveKillEdits[strings.TrimPrefix(do, "edit ")]
			_, _, _, err = wk.Pages.ChangePageOp(ph, alice, at.page, "Edit", "", func(old string) (string, error) {
				return strings.Replace(old, at.text, at.text+", edited", 1), nil
			})
		case "delete page", "delete folder":
			_, err = wk.Pages.DeletePageOp(ph, alice, moveKillEdits[strings.TrimPrefix(do, "delete ")].page, "")
		case "settle":
			asked := wk.Spaces.RestoreSpaceOp(ph, alice, "ops", "")
			if err = wk.Spaces.RestoreSpaceOp(ph, alice, "ops", sharedtest.DigestOf(asked)); err == nil {
				_, err = wk.Tasks.DeleteListOp(ph, alice, "dev/board", "", false, "", "")
			}
		case "clear page", "clear folder":
			for _, page := range map[string][]string{"clear page": {"dev/plan"}, "clear folder": {"dev/f/one", "dev/f/two"}}[do] {
				if _, err := wk.Pages.DeletePageOp(ph, alice, page, ""); err != nil {
					t.Error(err)
				}
			}
		case "close dev", "close ops":
			space := strings.TrimPrefix(do, "close ")
			asked := wk.Spaces.EndSpaceOp(ph, alice, space, "")
			err = wk.Spaces.EndSpaceOp(ph, alice, space, sharedtest.DigestOf(asked))
		case "look":
			fmt.Print(moveKillSaid(t, wk, alice))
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

// moveKillSeed: the spaces dev and ops with what moveKillFiles names in
// dev, and pages in both that link to it.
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
