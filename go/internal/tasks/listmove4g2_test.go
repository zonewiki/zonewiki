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

// listMove4g2Intents: the records in .zone/sequences.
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
// record left, both repositories clean.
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
		t.Errorf("a record left: %v", es)
	}
}

// A list's move from main to dev on two roots lands as a sequence: dev
// gains the registry's entry and the task first, then main loses them,
// each commit said in its store's words ("Move list #board to another
// space", "... in from another space") and naming none of the other's
// paths or its place; one Zone-Move id, a pairing, no record left.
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
// part, before main's) shows its task in both places, to who sees both; bob,
// not in dev, sees main's until main's part takes it away.
func TestListMoveAcrossStoresReadBetweenPartsSeesBothCopies(t *testing.T) {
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
	if both := taskmodel.SharedOwner().String() + " " + taskmodel.SpaceOwner("dev").String(); len(between) == 0 || slices.ContainsFunc(between, func(o string) bool { return o != both }) {
		t.Errorf("read between the parts, the task is %q's; want %q", between, both)
	}
	if after := listMove4g2BetweenSeen(tk, "bob", task.ID); bobs != 1 || after != 0 {
		t.Errorf("bob sees the task %d times between the parts and %d after, want once, then not at all", bobs, after)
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

// listMove4g2Stopped: board's move to dev killed once dev's part landed, not
// said saved; its task. Bob, in no group, reads main alone.
func listMove4g2Stopped(t *testing.T, ph shared.PagesHeld, tk *Tasks) *access.Task {
	t.Helper()
	accesstest.Groups(t, tk.Access, nil, "alice:dev", "bob")
	task := listMove4g2Board(t, ph, tk)
	tk.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			return errors.New("killed")
		}
		return nil
	}
	if err := listMove4g2Move(t, tk, ph); err == nil || pagefiles.WrittenAnyway(err) {
		t.Fatalf("the stopped move answers %v, want it not saved", err)
	}
	tk.Steps = nil
	return task
}

// A list's move killed between its parts leaves board and its task in both
// places, and whatever then becomes of either copy, a start changes nothing of
// main's: board in its lists.json with its task, which bob reads and adds a
// task beside.
func TestListMoveKilledKeepsTheListInMain(t *testing.T) {
	gone := func(t *testing.T, tk *Tasks) {
		if err := os.Remove(filepath.Join(tk.Cfg.Data, "dev", "_tasks", "lists.json")); err != nil {
			t.Fatal(err)
		}
	}
	for name, hand := range map[string]func(t *testing.T, tk *Tasks){
		"nothing more":  func(*testing.T, *Tasks) {},
		"put back":      func(t *testing.T, tk *Tasks) { listMove4g2Git(t, tk, "dev", "reset", "-q", "--hard", "HEAD~1") },
		"registry gone": gone,
		"closed": func(t *testing.T, tk *Tasks) {
			accesstest.WriteSpace(t, tk.Access, "dev", "members = @dev:writes\nended = yes\n")
		},
		"deleted": func(t *testing.T, tk *Tasks) { accesstest.WriteSpace(t, tk.Access, "dev", "ended = erased\n") },
		"the old task edited": func(t *testing.T, tk *Tasks) {
			path := filepath.Join(tk.Cfg.Data, "main", "_tasks", "lists", "board", "tasks.json")
			edited := strings.Replace(plaintest.FileText(t, path), `"Own"`, `"Own, edited"`, 1)
			if err := os.WriteFile(path, []byte(edited), 0o644); err != nil || !strings.Contains(edited, "Own, edited") {
				t.Fatalf("the edit %q: %v", edited, err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			tk := listMove4g2Tasks(t)
			ph := sharedtest.HoldPages(t, tk)
			task := listMove4g2Stopped(t, ph, tk)
			if lists, owner := listMove4g2Where(tk, task.ID); strings.Join(lists, " ") != "main dev" || !listMove4g2Both(owner) {
				t.Errorf("killed: board in %q, its task %q; want both", lists, owner)
			}
			hand(t, tk)
			files := func() (text string) {
				for _, rel := range []string{"lists.json", "lists/board/tasks.json"} {
					text += plaintest.FileText(t, filepath.Join(tk.Cfg.Data, "main", "_tasks", filepath.FromSlash(rel)))
				}
				return text
			}
			whole := func(when string) {
				t.Helper()
				if lists, owner := listMove4g2Where(tk, task.ID); !slices.Contains(lists, "main") || !strings.Contains(owner, taskmodel.SharedOwner().String()) {
					t.Errorf("%s: board in %q, its task %q; want both in main", when, lists, owner)
				}
				if n := listMove4g2BetweenSeen(tk, "bob", task.ID); n != 1 {
					t.Errorf("%s: bob reads the task %d times, want once", when, n)
				}
			}
			was := files()
			partStart(t, tk)
			if now := files(); now != was {
				t.Errorf("after the start main's files hold %s, want %s", now, was)
			}
			whole("after the start")
			newTestTask(t, ph, tk, "bob", "Bob's", false, "list", "board")
			partStart(t, tk)
			whole("a task added, the next start")
		})
	}
}

// A list's move whose part in main fails after dev's landed (main's
// task folder unwritable) is never said saved:
// the lists changed (a refusal, not a change made with a note); dev has
// board, main still too, also after a start, main writable again.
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
		t.Fatalf("made in part, answered %v; want made in part, not saved", err)
	}
	tk.Steps = nil
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, when := range []string{"made in part", "after the start"} {
		if lists, _ := listMove4g2Where(tk, task.ID); strings.Join(lists, " ") != "main dev" {
			t.Errorf("%s: board in %q, want both", when, lists)
		}
		if old := plaintest.FileText(t, filepath.Join(dir, "lists", "board", "tasks.json")); !strings.Contains(old, task.ID) {
			t.Errorf("%s: main's task file holds %s", when, old)
		}
		partStart(t, tk)
	}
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
