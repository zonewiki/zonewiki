package news

// Who a task's mail tells (design row 12): TellMentioned, tellComment and
// TellAssigned mail only who sees the task (CanSeeTask, asked as the
// user, AsUser), and TellAssigned no one about a private task. Each check
// alone fails its test when its answer is ignored.

import (
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/taskmodel"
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
	wk.TellMentioned("alice", tellWhoTask("t1"), []string{"bob", "carol"})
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
	wk.TellAssigned("alice", nil, toBob, private, toCarol)
	if to := tellWhoTo(t, smtp, 1); len(to) != 1 || to[0] != "carol@example.org" {
		t.Errorf("mailed %v, want carol alone", to)
	}
}
