package tasks

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// listMove4g2Tasks: a wiki on two roots, the stores main and dev, alice
// in the group dev.
func listMove4g2Tasks(t *testing.T) *Tasks {
	t.Helper()
	tk := r5MarkSplit(t)
	accesstest.Groups(t, tk.Access, nil, "alice:dev")
	return tk
}

// listMove4g2Board: the shared list board made, in main, with alice's
// task "Own" on it.
func listMove4g2Board(t *testing.T, ph shared.PagesHeld, tk *Tasks) *access.Task {
	t.Helper()
	mustList(t, ph, tk, "alice", "board", false)
	return newTestTask(t, ph, tk, "alice", "Own", false, "list", "board")
}

// listMove4g2Move: board moved to dev by alice, asked and answered yes.
func listMove4g2Move(t *testing.T, tk *Tasks, ph shared.PagesHeld) error {
	t.Helper()
	_, asked := tk.SetListPlaceOp(ph, access.AsUser("alice"), "board", "dev", "", "")
	_, err := tk.SetListPlaceOp(ph, access.AsUser("alice"), "board", "dev", sharedtest.AskDigest(t, asked), "")
	return err
}

// listMove4g2Git: git's output in the store key's repository.
func listMove4g2Git(t *testing.T, tk *Tasks, key string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", filepath.Join(tk.Cfg.Data, key)}, args...)...).Output()
	if err != nil {
		t.Fatalf("git %v in %s: %v", args, key, err)
	}
	return strings.TrimSpace(string(out))
}

// listMove4g2Where: which places' registries hold board ("main", "dev"),
// and whose the task id is in alice's open tasks, each as read from disk.
func listMove4g2Where(tk *Tasks, id string) (lists []string, owner string) {
	if tk.TaskFiles.ReadLists(taskmodel.SharedOwner()).Find("board") != nil {
		lists = append(lists, "main")
	}
	if tk.TaskFiles.ReadLists(taskmodel.SpaceOwner("dev")).Find("board") != nil {
		lists = append(lists, "dev")
	}
	var owners []string
	for _, x := range tk.TaskFiles.Open(access.AsUser("alice")) {
		if x.ID == id {
			owners = append(owners, x.Owner.String())
		}
	}
	return lists, strings.Join(owners, " ")
}

// listMove4g2Both: owners (listMove4g2Where's) are main's and dev's.
func listMove4g2Both(owners string) bool {
	m, d := taskmodel.SharedOwner().String(), taskmodel.SpaceOwner("dev").String()
	return owners == m+" "+d || owners == d+" "+m
}

// listMove4g2Intents: the open sequences' intents.
func listMove4g2Intents(t *testing.T, tk *Tasks) []os.DirEntry {
	t.Helper()
	es, err := os.ReadDir(tk.StatePath("sequences"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return es
}

// listMove4g2Landed: each store's commit of the move is said in its own
// words, both marked with one Zone-Move id and naming the task, neither
// naming the other store, its place or a path; the pairing written, no
// intent left, both repositories clean.
func listMove4g2Landed(t *testing.T, tk *Tasks, task string) {
	t.Helper()
	want := map[string]string{"main": "Move list #board out to another space\n", "dev": "Move list #board to the space dev\n"}
	var ids []string
	for _, key := range []string{"main", "dev"} {
		msg := listMove4g2Git(t, tk, key, "log", "-1", "--format=%B")
		m := history.CommitMarkOfMessage(msg)
		if !strings.HasPrefix(msg, want[key]) || m.Move == "" || !strings.Contains(msg, "\nTask: "+task) {
			t.Errorf("%s's commit %q: want %q, a Zone-Move mark and the task", key, msg, want[key])
		}
		for _, other := range map[string][]string{"main": {"dev", "_tasks"}, "dev": {"main", "everyone", "shared", "_tasks"}}[key] {
			if strings.Contains(strings.ToLower(msg), other) {
				t.Errorf("%s's commit names %q: %q", key, other, msg)
			}
		}
		if out := listMove4g2Git(t, tk, key, "status", "--porcelain"); out != "" {
			t.Errorf("%s not committed: %q", key, out)
		}
		ids = append(ids, m.Move)
	}
	if ids[0] != ids[1] {
		t.Errorf("the parts' marks %q differ", ids)
	}
	if _, err := os.Stat(tk.StatePath("moves", ids[0]+".json")); err != nil {
		t.Errorf("no pairing: %v", err)
	}
	if es := listMove4g2Intents(t, tk); len(es) > 0 {
		t.Errorf("an intent left: %v", es)
	}
}

// A list's move from main to dev on two roots lands as a sequence: dev
// gains the registry's entry and the task first, then main loses them,
// each commit said in its store's words ("Move list #board to another
// space", "... in from another space") and naming none of the other's
// paths or its place; one Zone-Move id, a pairing, no intent left.
func TestListMoveAcrossStores(t *testing.T) {
	tk := listMove4g2Tasks(t)
	ph := sharedtest.HoldPages(t, tk)
	task := listMove4g2Board(t, ph, tk)
	var landed []string
	tk.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepPart {
			landed = append(landed, strings.SplitN(l.Writes[0].Rel, "/", 2)[0])
		}
		return nil
	}
	if err := listMove4g2Move(t, tk, ph); err != nil {
		t.Fatalf("the move: %v", err)
	}
	if len(landed) < 2 || landed[0] != "dev" || strings.Trim(strings.Join(landed[1:], ""), "main") != "" {
		t.Errorf("parts landed in %q, want dev's first, then main's", landed)
	}
	if lists, owner := listMove4g2Where(tk, task.ID); strings.Join(lists, " ") != "dev" || owner != taskmodel.SpaceOwner("dev").String() {
		t.Errorf("board in %q, its task %q; want dev's alone", lists, owner)
	}
	listMove4g2Landed(t, tk, task.ID)
	if log := listMove4g2Git(t, tk, "dev", "log", "-p", "-1"); strings.Contains(log, "main/") {
		t.Errorf("dev's commit names main's paths:\n%s", log)
	}
}

// A list's move across stores read between its parts (after dev's
// part, before main's) shows its task once, dev's: the copy in the
// gaining file wins while the sequence is live, though no open move
// names it yet (taskfiles' live, P1 of 6e-crossread). bob, not in dev,
// sees it once before the move and not at all between the parts.
func TestListMoveAcrossStoresReadBetweenPartsSeesTheTaskOnce(t *testing.T) {
	tk := listMove4g2Tasks(t)
	accesstest.Groups(t, tk.Access, nil, "alice:dev", "bob")
	ph := sharedtest.HoldPages(t, tk)
	task := listMove4g2Board(t, ph, tk)
	if n := listMove4g2BetweenSeen(tk, "bob", task.ID); n != 1 {
		t.Errorf("before the move bob sees the task %d times, want once", n)
	}
	var between []string
	bobs := -1
	tk.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepPart && strings.HasPrefix(l.Writes[0].Rel, "dev/") {
			_, owner := listMove4g2Where(tk, task.ID)
			between = append(between, owner)
			bobs = listMove4g2BetweenSeen(tk, "bob", task.ID)
		}
		return nil
	}
	if err := listMove4g2Move(t, tk, ph); err != nil {
		t.Fatalf("the move: %v", err)
	}
	if dev := taskmodel.SpaceOwner("dev").String(); len(between) == 0 || slices.ContainsFunc(between, func(o string) bool { return o != dev }) {
		t.Errorf("read between the parts, the task is %q's; want dev's alone", between)
	}
	if bobs != 0 {
		t.Errorf("read between the parts, bob sees the task %d times, want not at all", bobs)
	}
}

// listMove4g2BetweenSeen: how often the task id is in user's open tasks.
func listMove4g2BetweenSeen(tk *Tasks, user, id string) int {
	n := 0
	for _, x := range tk.TaskFiles.Open(access.AsUser(user)) {
		if x.ID == id {
			n++
		}
	}
	return n
}

// A list's move stopped after dev's part landed (a kill between them)
// leaves board and its task in both places, never in none, and is not
// said saved; the start finishes it forward: main's part landed, board
// and the task in dev alone, the pairing written.
func TestListMoveStopBetweenPartsThenStart(t *testing.T) {
	tk := listMove4g2Tasks(t)
	ph := sharedtest.HoldPages(t, tk)
	task := listMove4g2Board(t, ph, tk)
	killed := errors.New("killed")
	tk.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			return killed
		}
		return nil
	}
	err := listMove4g2Move(t, tk, ph)
	if err == nil || pagefiles.WrittenAnyway(err) {
		t.Fatalf("the stopped move answers %v, want it not saved", err)
	}
	if lists, owner := listMove4g2Where(tk, task.ID); strings.Join(lists, " ") != "main dev" || !listMove4g2Both(owner) {
		t.Errorf("stopped: board in %q, its task %q; want both", lists, owner)
	}
	tk.Steps = nil
	if es := listMove4g2Intents(t, tk); len(es) != 1 {
		t.Fatalf("intents %v before the start, want the stopped one", es)
	}
	if err := tk.FinishSequences(t.Context()); err != nil {
		t.Fatal(err)
	}
	if lists, owner := listMove4g2Where(tk, task.ID); strings.Join(lists, " ") != "dev" || owner != taskmodel.SpaceOwner("dev").String() {
		t.Errorf("after the start: board in %q, its task %q; want dev's alone", lists, owner)
	}
	listMove4g2Landed(t, tk, task.ID)
}

// listMove4g2Stopped: board's move to dev killed once dev's part is noted
// landed; its task.
func listMove4g2Stopped(t *testing.T) (*Tasks, *access.Task) {
	t.Helper()
	tk := listMove4g2Tasks(t)
	ph := sharedtest.HoldPages(t, tk)
	task := listMove4g2Board(t, ph, tk)
	tk.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			return errors.New("killed")
		}
		return nil
	}
	if err := listMove4g2Move(t, tk, ph); err == nil {
		t.Fatal("the stopped move answers no error")
	}
	tk.Steps = nil
	return tk, task
}

// A list's move stopped so, and then dev put back to before the move, or
// its lists.json gone, or the space closed: the start leaves main as it
// is, the list in its lists.json with its task, and keeps the record.
func TestListMoveStoppedKeepsTheListWhereDevCantHaveIt(t *testing.T) {
	for name, hand := range map[string]func(t *testing.T, tk *Tasks){
		"put back": func(t *testing.T, tk *Tasks) { listMove4g2Git(t, tk, "dev", "reset", "-q", "--hard", "HEAD~1") },
		"registry gone": func(t *testing.T, tk *Tasks) {
			if err := os.Remove(filepath.Join(tk.Cfg.Data, "dev", "_tasks", "lists.json")); err != nil {
				t.Fatal(err)
			}
		},
		"closed": func(t *testing.T, tk *Tasks) {
			accesstest.WriteSpace(t, tk.Access, "dev", "members = @dev:writes\nended = private\n")
		},
		"deleted": func(t *testing.T, tk *Tasks) { accesstest.WriteSpace(t, tk.Access, "dev", "ended = erased\n") },
	} {
		t.Run(name, func(t *testing.T) {
			tk, task := listMove4g2Stopped(t)
			before := listMove4g2Git(t, tk, "main", "rev-parse", "HEAD")
			hand(t, tk)
			if err := tk.FinishSequences(t.Context()); err != nil {
				t.Fatal(err)
			}
			if lists, owner := listMove4g2Where(tk, task.ID); !slices.Contains(lists, "main") || !strings.Contains(owner, taskmodel.SharedOwner().String()) {
				t.Errorf("board in %q, its task %q; want both in main", lists, owner)
			}
			if now := listMove4g2Git(t, tk, "main", "rev-parse", "HEAD"); now != before || listMove4g2Git(t, tk, "main", "status", "--porcelain") != "" {
				t.Errorf("main's head %s, was %s; want nothing changed there", now, before)
			}
			if es := listMove4g2Intents(t, tk); len(es) != 1 {
				t.Errorf("intents %v, want the move's", es)
			}
		})
	}
}

// A list's move stopped so, dev's lists.json gone or dev put back to before
// the move, a start, then a list made in dev, another one or one of the same
// name: no start after it takes that for the moved one. Main keeps board with
// its task, which alice and bob read, also once a task is added to it.
func TestListMoveStoppedNeverTakesAnotherListForIt(t *testing.T) {
	for name, c := range map[string]struct {
		list string
		hand func(t *testing.T, tk *Tasks)
	}{
		"registry gone, another list": {"other", func(t *testing.T, tk *Tasks) {
			if err := os.Remove(filepath.Join(tk.Cfg.Data, "dev", "_tasks", "lists.json")); err != nil {
				t.Fatal(err)
			}
		}},
		"put back, the same name": {"board", func(t *testing.T, tk *Tasks) { listMove4g2Git(t, tk, "dev", "reset", "-q", "--hard", "HEAD~1") }},
	} {
		t.Run(name, func(t *testing.T) {
			tk := listMove4g2Tasks(t)
			accesstest.Groups(t, tk.Access, nil, "alice:dev", "bob")
			ph := sharedtest.HoldPages(t, tk)
			task := listMove4g2Board(t, ph, tk)
			tk.Steps = func(step store.Step, _ store.Landing) error {
				if step == store.StepPart {
					return errors.New("killed")
				}
				return nil
			}
			if err := listMove4g2Move(t, tk, ph); err == nil {
				t.Fatal("the stopped move answers no error")
			}
			tk.Steps = nil
			start := func() {
				t.Helper()
				if err := tk.FinishSequences(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			whole := func(when string) {
				t.Helper()
				if lists, owner := listMove4g2Where(tk, task.ID); !slices.Contains(lists, "main") || !strings.Contains(owner, taskmodel.SharedOwner().String()) {
					t.Errorf("%s: board in %q, its task %q; want both in main", when, lists, owner)
				}
				if n := listMove4g2BetweenSeen(tk, "bob", task.ID); n != 1 {
					t.Errorf("%s: bob reads the task %d times, want once", when, n)
				}
				if es := listMove4g2Intents(t, tk); len(es) != 1 {
					t.Errorf("%s: intents %v, want the move's", when, es)
				}
			}
			c.hand(t, tk)
			start()
			if _, err := tk.CreateListOp(ph, access.AsUser("alice"), c.list, false, false, "dev", ""); err != nil {
				t.Fatal(err)
			}
			newTestTask(t, ph, tk, "alice", "Fresh", false, "list", "dev/"+c.list)
			start()
			whole("the second start")
			newTestTask(t, ph, tk, "bob", "Bob's", false, "list", "board")
			start()
			whole("a task added, the third start")
		})
	}
}

// A list's move stopped between its parts, its task then edited by hand in
// main: the start takes board out of main's lists.json, main's task file
// stays with the edit, dev has the list whole, and the record, kept, says
// main's removal is left.
func TestListMoveStoppedKeepsAnEditedTaskFile(t *testing.T) {
	tk, task := listMove4g2Stopped(t)
	const rel = "main/_tasks/lists/board/tasks.json"
	path := filepath.Join(tk.Cfg.Data, filepath.FromSlash(rel))
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(b), "Own", "Own, edited", 1)
	if err := os.WriteFile(path, []byte(edited), 0o644); err != nil || edited == string(b) {
		t.Fatalf("the edit %q: %v", edited, err)
	}
	if err := tk.FinishSequences(t.Context()); err != nil {
		t.Fatal(err)
	}
	if now, err := os.ReadFile(path); err != nil || string(now) != edited {
		t.Errorf("main's task file %q, %v; want the edit kept", now, err)
	}
	if lists, owner := listMove4g2Where(tk, task.ID); strings.Join(lists, " ") != "dev" || !strings.Contains(owner, taskmodel.SpaceOwner("dev").String()) {
		t.Errorf("board in %q, its task %q; want the list dev's alone, the task there", lists, owner)
	}
	open, err := tk.OpenSequences()
	if err != nil || len(open) != 1 {
		t.Fatalf("open sequences %+v, %v; want the move's", open, err)
	}
	var left []string
	for _, p := range open[0].Parts {
		if !p.Placed() {
			left = append(left, p.State+" "+strings.Join(p.Rels, " "))
		}
	}
	if len(left) != 1 || !strings.HasPrefix(left[0], "left ") || !strings.Contains(left[0], rel) {
		t.Errorf("parts not in place %q, want main's removal of %s left", left, rel)
	}
}

// A list's move whose part in main fails after dev's landed (main's
// task folder unwritable: pending, for the start) is never said saved:
// the lists changed (a refusal, not a change made with a note); dev has
// board, main still too, and the start, main writable again, takes it
// from main.
func TestListMoveMadeInPartNotSaved(t *testing.T) {
	tk := listMove4g2Tasks(t)
	ph := sharedtest.HoldPages(t, tk)
	task := listMove4g2Board(t, ph, tk)
	dir := filepath.Join(tk.Cfg.Data, "main", "_tasks")
	tk.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepPart && strings.HasPrefix(l.Writes[0].Rel, "dev/") {
			return os.Chmod(dir, 0o555)
		}
		return nil
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	var err error
	if log := plaintest.StderrOf(t, func() { err = listMove4g2Move(t, tk, ph) }); strings.Contains(log, "registry dev/_tasks/lists.json written, not landed") { // dev's registry, written, counted landed
		t.Errorf("dev's registry written, dropped as not landed:\n%s", log)
	}
	if _, ok := refusal.RefusalOf(err); !ok || err.Error() != refusal.RefuseAs(refusal.RefusedConflict, msgListMoveInPart).Error() || pagefiles.WrittenAnyway(err) {
		t.Fatalf("made in part, answered %v; want made in part, finished at the start, not saved", err)
	}
	tk.Steps = nil
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if lists, _ := listMove4g2Where(tk, task.ID); strings.Join(lists, " ") != "main dev" {
		t.Errorf("made in part: board in %q, want both", lists)
	}
	if err := tk.FinishSequences(t.Context()); err != nil {
		t.Fatal(err)
	}
	if lists, owner := listMove4g2Where(tk, task.ID); strings.Join(lists, " ") != "dev" || owner != taskmodel.SpaceOwner("dev").String() {
		t.Errorf("after the start: board in %q, its task %q; want dev's alone", lists, owner)
	}
	listMove4g2Landed(t, tk, task.ID)
}

// A private list shared with the group dev across stores says so in
// dev's store ("Share list #gifts with the group dev"), the group's own,
// and in alice's home store only that it went to another space, naming
// neither dev nor the group.
func TestListShareAcrossStoresSaysShareWordsInTheGroupsStore(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil || storetest.KeptWhole() {
		t.Skip("no git, or the wiki kept in another store")
	}
	home := "~/alice/home"
	tk := testTasks(t, map[string]string{"main/a": "# A\n", "dev/b": "# B\n", home + "/c": "# C\n"})
	accesstest.Groups(t, tk.Access, nil, "alice:dev")
	storetest.GitOn(t, tk.Store)
	tk.HistoryKeys()
	ph := sharedtest.HoldPages(t, tk)
	mustList(t, ph, tk, "alice", "gifts", true)
	newTestTask(t, ph, tk, "alice", "Mine", false, "list", "private/gifts")
	_, asked := tk.ShareListOp(ph, access.AsUser("alice"), "private/gifts", "dev", "", "")
	if _, err := tk.ShareListOp(ph, access.AsUser("alice"), "private/gifts", "dev", sharedtest.AskDigest(t, asked), ""); err != nil {
		t.Fatalf("the share: %v", err)
	}
	if msg := listMove4g2Git(t, tk, "dev", "log", "-1", "--format=%s"); msg != "Share list #gifts with the group dev" {
		t.Errorf("dev's commit says %q", msg)
	}
	if msg := listMove4g2Git(t, tk, home, "log", "-1", "--format=%B"); !strings.HasPrefix(msg, "Move list #gifts out to another space") || strings.Contains(msg, "dev") {
		t.Errorf("alice's home's commit says %q", msg)
	}
}
