package tasks

// Two owners' tasks of one id (task files copied by hand, a pull, a backup
// put back): each reader has their own, and one who sees both the first.

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/taskfiles"
)

// sameIDTask: title made as user's (private: in their own list), its file
// then written by hand with the task under id.
func sameIDTask(t *testing.T, ph shared.PagesHeld, cn *Tasks, user, title string, private bool, id string) {
	t.Helper()
	made := newTestTask(t, ph, cn, user, title, private)
	r := taskRecordsByID(cn)[made.ID]
	task := r.WholeTask()
	task.ID = id
	storeTasksByHand(t, cn, r.Path(), task)
}

// A task is found by its own user, in search's records and by a reference,
// though another user's private task, made before it, has its id; nobody is
// given the other's. What each is given is a copy: a write into it reaches no
// record.
func TestATaskIsFoundBesideAnotherOwnersOfItsID(t *testing.T) {
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "alice", "bob", "carol")
	ph := sharedtest.HoldPages(t, cn)
	id := newTestTask(t, ph, cn, "alice", "Alice's", true).ID
	sameIDTask(t, ph, cn, "bob", "Bob's", true, id)
	for user, want := range map[string]string{"alice": "Alice's", "bob": "Bob's", "carol": ""} {
		who, got := access.AsUser(user), map[string][]string{}
		add := func(how string, task *access.Task) {
			if got[how] = append(got[how], ""); task != nil {
				got[how][len(got[how])-1] = task.Title
				task.ID, task.Owner = "changed", access.Owner{}
			}
		}
		open, _ := cn.taskRecords(who)
		for _, r := range open {
			task := r.Task()
			add("records", &task)
		}
		for _, task := range cn.FindTasks(who, id[:8]) {
			add("FindTasks", task)
		}
		add("reference", cn.ResolveTaskRefs(who, []string{id})[id])
		add("reference by its start", cn.ResolveTaskRefs(who, []string{id[:8]})[id[:8]])
		add("TasksByID", cn.TasksByID(who, []string{id})[id])
		seen, gone := cn.TasksOfIDs(who, map[string]bool{id: true})
		if add("TasksOfIDs", seen[id]); gone[id] {
			t.Errorf("%s is told the task is gone", user)
		}
		add("WholeTaskByID", cn.WholeTaskByID(who, id))
		for _, how := range []string{"records", "FindTasks", "reference", "reference by its start", "TasksByID", "WholeTaskByID", "TasksOfIDs"} {
			if titles := strings.Join(got[how], ", "); titles != want {
				t.Errorf("%s, %s: %q, want %q", user, how, titles, want)
			}
		}
	}
}

// Who sees both tasks of an id has a record of each, and is given one by the
// id, the first, never told to give more of an id that is whole: the task a
// write by that id changes.
func TestWhoSeesTwoTasksOfAnIDIsGivenTheFirst(t *testing.T) {
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "alice", "bob")
	ph := sharedtest.HoldPages(t, cn)
	id := newTestTask(t, ph, cn, "alice", "Everyone's", false).ID
	sameIDTask(t, ph, cn, "bob", "Bob's", true, id)
	bob := access.AsUser("bob")
	if open, _ := cn.taskRecords(bob); len(open) != 2 {
		t.Errorf("%d records, want both", len(open))
	}
	seen, _ := cn.TasksOfIDs(bob, map[string]bool{id: true})
	if seen[id] == nil || seen[id].Title != "Everyone's" {
		t.Errorf("TasksOfIDs: %+v, want everyone's", seen[id])
	}
	for _, ref := range []string{id, id[:8]} {
		if got := cn.FindTasks(bob, ref); len(got) != 1 || got[0].Title != "Everyone's" {
			t.Errorf("%s: %d tasks, want everyone's alone", ref, len(got))
		}
	}
	if _, _, task, err := findForWriteSameID(cn, bob, id); err != nil || task.Title != "Everyone's" {
		t.Errorf("a write by the id: %+v, %v; want everyone's", task, err)
	}
}

// findForWriteSameID: the task a write of who's by id takes.
func findForWriteSameID(cn *Tasks, who access.Asker, id string) (active, closed []*access.Task, t *access.Task, err error) {
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	return cn.findForWriteLocked(who, id)
}

// While the open moves can't be told, a moved task's old copy can't be told
// from its new one: an id has one record then, whoever's, as the lists read
// each once.
func TestAnIDHasOneRecordWhileTheOpenMovesCantBeTold(t *testing.T) {
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "alice", "bob")
	ph := sharedtest.HoldPages(t, cn)
	id := newTestTask(t, ph, cn, "alice", "Everyone's", false).ID
	sameIDTask(t, ph, cn, "bob", "Bob's", true, id)
	was := cn.TaskFiles.OpenMoves
	titles := func() (out []string) {
		all, _, _ := cn.TaskRecords()
		for _, r := range all {
			out = append(out, r.task.Title)
		}
		return out
	}
	cn.TaskFiles.OpenMoves = func() ([]taskfiles.OpenMove, error) { return nil, errors.New("the sequences can't be listed") }
	if got := titles(); !slices.Equal(got, []string{"Everyone's"}) {
		t.Errorf("not told: %q, want one", got)
	}
	cn.TaskFiles.OpenMoves = was
	if got := titles(); !slices.Equal(got, []string{"Everyone's", "Bob's"}) {
		t.Errorf("told again: %q, want both", got)
	}
}
