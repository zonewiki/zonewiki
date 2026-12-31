package news

// Who a task's mail tells (design row 12): tellMentioned, tellComment and
// tellAssigned mail only who sees the task (CanSeeTask, asked as the
// user, AsUser), and tellAssigned no one about a private task. Each check
// alone fails its test when its answer is ignored.

import (
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasks"
)

// tellWhoWiki: test news with alice and carol in dev, bob in ops, each
// with an address and every task mail on, and a mail server.
func tellWhoWiki(t *testing.T) (*newsWiki, *newsSMTP) {
	t.Helper()
	wk := testNews(t, nil)
	newsWithGroups(t, wk, nil, "alice:dev", "carol:dev", "bob:ops")
	for name, u := range wk.Settings().Users {
		u.Email = name + "@example.org"
	}
	smtp := newsStartSMTP(t)
	newsSet(t, &wk.Cfg.Mail, smtp.config("none"))
	for _, name := range []string{"alice", "bob", "carol"} {
		newsMailOn(t, wk, name, "mentioned,comments,assigned")
	}
	return wk, smtp
}

// tellWhoTo: whom the server took mail for, by address, once the mails
// sent number want, and a moment more for one that shouldn't have come.
func tellWhoTo(t *testing.T, smtp *newsSMTP, want int) []string {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if n, _ := smtp.mailsSent(); n >= want {
			break
		}
	}
	time.Sleep(200 * time.Millisecond)
	smtp.mu.Lock()
	defer smtp.mu.Unlock()
	var to []string
	for _, c := range smtp.commands {
		if a, ok := strings.CutPrefix(strings.ToUpper(c), "RCPT TO:"); ok {
			to = append(to, strings.ToLower(strings.Trim(a, "<> ")))
		}
	}
	return to
}

// tellWhoTask: an open task of dev's, which bob (in ops) doesn't see.
func tellWhoTask(id string) *access.Task {
	return &access.Task{ID: id, Title: "Dev's " + id, Owner: taskmodel.SpaceOwner("dev"), List: "work"}
}

// A mention tells only who sees the task: carol, in dev, not bob.
func TestAMentionIsMailedToWhoSeesTheTask(t *testing.T) {
	t.Parallel()
	wk, smtp := tellWhoWiki(t)
	wk.tellMentioned("alice", tellWhoTask("t1"), []string{"bob", "carol"})
	if to := tellWhoTo(t, smtp, 1); len(to) != 1 || to[0] != "carol@example.org" {
		t.Errorf("mailed %v, want carol alone", to)
	}
}

// A comment tells who made the task only where they see it: bob made it
// once (its list narrowed since), carol has it.
func TestACommentIsMailedToWhoSeesTheTask(t *testing.T) {
	t.Parallel()
	wk, smtp := tellWhoWiki(t)
	task := tellWhoTask("t2")
	task.CreatedBy, task.Assignee = "bob", "carol"
	wk.tellComment("alice", task, "Done?", nil)
	if to := tellWhoTo(t, smtp, 1); len(to) != 1 || to[0] != "carol@example.org" {
		t.Errorf("mailed %v, want carol alone", to)
	}
}

// A task given is mailed only to who sees it, and never one that is
// private: of dev's tasks, carol's is told and bob's not; bob's own
// private task, which alice set to him, not either.
func TestATaskGivenIsMailedToWhoSeesItAndNotPrivate(t *testing.T) {
	t.Parallel()
	wk, smtp := tellWhoWiki(t)
	toCarol, toBob := tellWhoTask("t3"), tellWhoTask("t4")
	toCarol.Assignee, toBob.Assignee = "carol", "bob"
	private := &access.Task{ID: "t5", Title: "Bob's own", Owner: taskmodel.UserOwner("bob"), Assignee: "bob"}
	wk.tellAssigned(tasks.TaskWrite{By: "alice", Task: toBob}, tasks.TaskWrite{By: "alice", Task: private}, tasks.TaskWrite{By: "alice", Task: toCarol})
	if to := tellWhoTo(t, smtp, 1); len(to) != 1 || to[0] != "carol@example.org" {
		t.Errorf("mailed %v, want carol alone", to)
	}
}

// Several tasks given in one write are one mail to who has them now, and
// each task's mention is told beside it.
func TestTasksGivenInOneWriteAreOneMail(t *testing.T) {
	t.Parallel()
	wk, smtp := tellWhoWiki(t)
	var writes []tasks.TaskWrite
	for _, id := range []string{"t6", "t7"} {
		task := tellWhoTask(id)
		task.Assignee = "carol"
		writes = append(writes, tasks.TaskWrite{By: "alice", Task: task, Before: tasks.AssignedBefore{id: ""}})
	}
	kept := tellWhoTask("t8")
	kept.Assignee = "carol"
	writes = append(writes, tasks.TaskWrite{By: "alice", Task: kept, Before: tasks.AssignedBefore{"t8": "carol"}, Named: []string{"carol"}})
	wk.TaskWritten(writes...)
	if to := tellWhoTo(t, smtp, 2); len(to) != 2 || to[0] != "carol@example.org" || to[1] != "carol@example.org" {
		t.Errorf("mailed %v, want carol twice: what she was given, and the mention", to)
	}
}

// Two copies of one task (one id, two spaces) changed in one write are told
// each by who had that copy, in either order: the one carol is given, not the
// one she had, and nothing to bob of the copy he is given but doesn't see.
func TestCopiesOfATaskAreToldEachByWhoHadIt(t *testing.T) {
	t.Parallel()
	for _, hadFirst := range []bool{true, false} {
		wk, smtp := tellWhoWiki(t)
		copies := func(id, name string) []tasks.TaskWrite {
			devs, mains := tellWhoTask(id), &access.Task{ID: id, Title: "Main's " + id, Owner: taskmodel.SharedOwner(), List: "board"}
			devs.Assignee, mains.Assignee = name, name
			had, given := devs, mains
			if name == "bob" { // who sees main's alone
				had, given = mains, devs
			}
			writes := []tasks.TaskWrite{{By: "alice", Task: had, Before: tasks.AssignedBefore{id: name}}, {By: "alice", Task: given, Before: tasks.AssignedBefore{id: ""}}}
			if !hadFirst {
				slices.Reverse(writes)
			}
			return writes
		}
		wk.TaskWritten(append(copies("t10", "carol"), copies("t11", "bob")...)...)
		to := tellWhoTo(t, smtp, 1)
		smtp.mu.Lock()
		if len(to) != 1 || to[0] != "carol@example.org" || !strings.Contains(smtp.data, "gave you a task: Main's t10") {
			t.Errorf("the one had first %v: mailed %v, want carol alone, of main's: %s", hadFirst, to, smtp.data)
		}
		smtp.mu.Unlock()
	}
}

// An edit of a comment mails who it names now, with its text, and no one
// else: no "alice commented" to who has or follows the task.
func TestACommentsEditIsMailedToWhoItNamesNow(t *testing.T) {
	t.Parallel()
	wk, smtp := tellWhoWiki(t)
	task := tellWhoTask("t9")
	task.Assignee, task.Followers = "carol", []string{"carol"}
	edit := tasks.TaskWrite{By: "alice", Task: task, Comment: "Done, see the file", Commented: true, Edited: true}
	wk.TaskWritten(edit)
	if to := tellWhoTo(t, smtp, 0); len(to) != 0 {
		t.Fatalf("an edit that names no one is mailed to %v", to)
	}
	edit.Named = []string{"bob", "carol"} // (bob doesn't see the task)
	wk.TaskWritten(edit)
	if to := tellWhoTo(t, smtp, 1); len(to) != 1 || to[0] != "carol@example.org" {
		t.Errorf("mailed %v, want carol alone", to)
	}
	smtp.mu.Lock()
	defer smtp.mu.Unlock()
	if !strings.Contains(smtp.data, "alice mentioned you") || !strings.Contains(smtp.data, "Done, see the file") {
		t.Errorf("the mail: %s", smtp.data)
	}
}
