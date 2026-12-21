package content

import (
	"os/exec"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// An undo that would put a task back into another space is refused: a
// move between spaces is asked first, which an undo can't (on a wiki
// kept in a repository per space the move is one between stores, refused
// as a move: move it back instead).
func TestAnUndoMovesNoTaskBetweenSpaces(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "devboard", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	mustList(t, ph, cn, "alice", "board", false)
	task := newTestTask(t, ph, cn, "alice", "Sow", false, "list", "board")
	yes := confirmOf(t, moveTask(cn, "alice", task.ID, "dev/devboard", ""), "dev/devboard")
	if err := moveTask(cn, "alice", task.ID, "dev/devboard", yes); err != nil {
		t.Fatal(err)
	}
	refused := "moved a task"
	if store.OpenerInUse() != nil { // one version holds both sides: refused by what its task files say
		refused = "was in another space: move it back instead"
	}
	offered := func(sha string) bool {
		entries := must(cn.WikiChanges(access.AsUser("alice"), history.ChangesOf{}, 50))
		return string(cn.UndoOffers(access.AsUser("alice"), entries, cn.TasksOfChanges(access.AsUser("alice"), entries, false))[versionAtMain(t, cn, sha)[0]].Undo.ID) != ""
	}
	if offered(storeHead(t, cn)) {
		t.Error("Changes offers to undo the move, which is refused")
	}
	if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtMain(t, cn, storeHead(t, cn)), "", nil); err == nil || !strings.Contains(err.Error(), refused) {
		t.Errorf("the move undone: %v", err)
	}
	if got := openByID(cn, "alice")[task.ID]; got.List != "devboard" {
		t.Errorf("after the undo: %+v", got)
	}
	// Edited in dev and moved back: an undo of the move back, alone or
	// with the edit, would take the task out of the main space again.
	data := jsonobj.Obj{}
	data.Set("title", "Sow in dev")
	if _, err := cn.UpdateTask(access.AsUser("alice"), task.ID, data, ""); err != nil {
		t.Fatal(err)
	}
	edit := versionAtOf(t, cn, layouttest.Space("dev", "x.md"), versionAtHead(t, cn, layouttest.Space("dev", "x.md")))
	if err := moveTask(cn, "alice", task.ID, "board", confirmOf(t, moveTask(cn, "alice", task.ID, "board", ""), "board")); err != nil {
		t.Fatal(err)
	}
	if offered(storeHead(t, cn)) {
		t.Error("Changes offers to undo the move back, which is refused")
	}
	back := versionAtMain(t, cn, storeHead(t, cn))
	for _, vs := range [][]storage.VersionAt{back, append(edit, back...)} {
		if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), vs, "", nil); err == nil || !strings.Contains(err.Error(), refused) {
			t.Errorf("%d undone: %v", len(vs), err)
		}
		if got := openByID(cn, "alice")[task.ID]; got.List != "board" || got.Title != "Sow in dev" {
			t.Errorf("after the undo of %d: %+v", len(vs), got)
		}
	}
}

// A write that moves a task to another space says so in the task's
// history, whatever else it changes (here it completes the task too), and
// in its commit's words, the move first, where one history holds both
// spaces (the SQLite store); with a repository per space each one's part
// says no more than that tasks changed (commitTasks); no space named in
// any, as both spaces read it. Within one space a write says nothing of it.
func TestAMoveBetweenSpacesIsSaidWhateverElseTheWriteDoes(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := taskMoveWiki(t)
	storetest.GitOn(t, cn.Store)
	subject := func(key string) string {
		if store.OpenerInUse() != nil {
			return movesNewest(t, cn, "alice").Msg
		}
		return strings.TrimSpace(storetest.GitIn(t, cn.Store, key, "log", "-1", "--format=%s").Stdout)
	}
	moved := func(task *access.Task) int {
		n := 0
		for _, e := range task.History {
			if e.Event == "moved" {
				n++
			}
		}
		return n
	}
	ph := sharedtest.HoldPages(t, cn)
	task := newTestTask(t, ph, cn, "alice", "Sow", false, "list", "board")
	data := jsonobj.Obj{}
	data.Set("list", "garden/beds")
	data.Set("completed", true)
	data.Set("confirm", confirmOf(t, moveTask(cn, "alice", task.ID, "garden/beds", ""), "garden/beds"))
	done, err := cn.UpdateTask(access.AsUser("alice"), task.ID, data, "")
	if err != nil {
		t.Fatal(err)
	}
	want := "Change tasks"
	if store.OpenerInUse() != nil {
		want = "Move task to another space and complete task"
	}
	for _, key := range []string{"main", "garden"} {
		if got := subject(key); got != want {
			t.Errorf("the commit in %s says %q, not %q", key, got, want)
		}
	}
	if moved(done) != 1 {
		t.Errorf("its history has %d moves", moved(done))
	}
	other := newTestTask(t, ph, cn, "alice", "Rake", false, "list", "board")
	if err := moveTask(cn, "alice", other.ID, "later", ""); err != nil {
		t.Fatal(err)
	}
	if got := subject("main"); got != "Update task" || moved(openByID(cn, "alice")[other.ID]) != 0 {
		t.Errorf("within one space: %q", got)
	}
}

// moveRefusedWith: err is a refusal of this kind (wiki's refusedWith,
// helpers_test.go).
func moveRefusedWith(err error, kind refusal.Refusal) bool {
	rf, ok := refusal.RefusalOf(err)
	return ok && rf.Kind == kind
}
