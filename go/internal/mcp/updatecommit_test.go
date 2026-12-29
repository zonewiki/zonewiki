package mcp

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// updateCommitWiki: underLockTask's wiki with bob, its task under another,
// and the messages of the task writes from now on.
func updateCommitWiki(t *testing.T) (wk *wiki.Wiki, tl *Tools, task *access.Task, commits *[]string) {
	t.Helper()
	wk, tl, task = underLockTask(t, `{"title": "Report", "list": "general"}`)
	wikitest.WithUsers(t, wk, "alice", "bob")
	// Another on top of it, so that a move to the top is a change.
	if _, err := wk.Tasks.CreateTask(access.AsUser("alice"), underLockObj(t, `{"title": "Notes", "list": "general"}`), "Add"); err != nil {
		t.Fatal(err)
	}
	commits = &[]string{}
	land := wk.Access.TaskFiles.Land
	wk.Access.TaskFiles.Land = func(user string, message commitwords.Subject, in taskfiles.PartWords, tasks taskfiles.Touches, l storage.Landing) (storage.Landed, error) {
		subject, _, _ := strings.Cut(string(message), " (MCP)")
		*commits = append(*commits, subject)
		return land(user, message, in, tasks, l)
	}
	return wk, tl, task, commits
}

// A call that would need two commits is refused with nothing written, in
// every combination that needs them, also where the first alone would be
// refused or asked; each half alone is one commit.
func TestUpdateTaskRefusesACallOfTwoCommits(t *testing.T) {
	alice := access.AsUser("alice")
	wk, tl, task, commits := updateCommitWiki(t)
	id, ids := `"id": "`+task.ID+`", `, `"ids": ["`+task.ID+`"], `
	call := func(args string) (string, error) {
		return tl.updateTaskTool(underLockObj(t, `{`+args+`}`), "", alice)
	}
	for _, with := range []string{`"title": "Plan"`, `"status": "done"`, `"comment": "Called."`, `"title": "Plan", "comment": "Called."`,
		`"add_tags": ["new"]`, `"list": ""`, `"assignee": "alice"`, `"follow": true`} {
		for _, pos := range []string{`"position": "top"`, `"position": "bottom"`, `"after": "` + task.ID + `"`, `"before": "` + task.ID + `"`} {
			if _, err := call(id + pos + `, "mine": true, ` + with); err == nil || !strings.HasPrefix(err.Error(), "A position with mine goes alone") {
				t.Errorf("%s with %s: %v", pos, with, err)
			}
		}
	}
	for _, tags := range []string{`"add_tags": ["new"]`, `"remove_tags": ["old"]`, `"add_tags": ["new"], "mine": true`} {
		if _, err := call(ids + `"position": "top", ` + tags); err == nil || !strings.HasPrefix(err.Error(), "With ids give tags or a position, not both") {
			t.Errorf("ids and a position with %s: %v", tags, err)
		}
	}
	if now := underLockNow(t, wk, task.ID); len(*commits) != 0 || now.Title != "Report" || len(now.Comments) != 0 || len(now.Tags) != 0 {
		t.Fatalf("written: %q; %+v", *commits, now)
	}
	for _, c := range []struct{ args, says, commit string }{
		{id + `"assignee": "alice", "position": "top", "mine": false`, "Updated. In the manual order of ", "Update task"},
		{id + `"position": "bottom"`, "Moved. In the manual order of ", "Reorder tasks"},
		{id + `"position": "top", "mine": true`, "Moved. ", "Reorder My tasks"},
		{ids + `"position": "top"`, "Moved 1 task in the manual order", "Reorder tasks"},
		{ids + `"add_tags": ["new"], "remove_tags": ["old"]`, "Tags changed on 1 of 1 task", "Tag tasks"},
	} {
		*commits = nil
		if said, err := call(c.args); err != nil || !strings.HasPrefix(said, c.says) || strings.Join(*commits, "|") != c.commit {
			t.Errorf("%s: %v: %s; %q", c.args, err, said, *commits)
		}
	}
}

// A comment is in the commit of what the call changes beside it.
func TestUpdateTaskWritesTheCommentWithTheRest(t *testing.T) {
	for args, want := range map[string]string{
		`"title": "Plan"`:   "Updated, comment added.|Update task",
		`"position": "top"`: "Moved, comment added.|Update task",
		`"summary": ""`:     "Comment added.|Comment on task",
	} {
		wk, tl, task, written := updateCommitWiki(t)
		said, err := tl.updateTaskTool(underLockObj(t, `{"id": "`+task.ID+`", "comment": "Called.", `+args+`}`), "", access.AsUser("alice"))
		if err != nil {
			t.Fatal(err)
		}
		head, commits, _ := strings.Cut(want, "|")
		if !strings.HasPrefix(said, head) || strings.Join(*written, "|") != commits || len(underLockNow(t, wk, task.ID).Comments) != 1 {
			t.Errorf("%s: %q; %s", args, *written, said)
		}
	}
}

// One undo of a call's commit takes back its fields, its status and its
// comment.
func TestUpdateTaskIsUndoneWithItsComment(t *testing.T) {
	wk, tl, task := underLockTask(t, `{"title": "Report", "list": "general", "due_date": "2099-01-05", "rec_type": "weekly"}`)
	alice := access.AsUser("alice")
	wk.Store.Cfg.Caps.History = true
	storetest.GitOn(t, wk.Store)
	if _, err := tl.updateTaskTool(underLockObj(t, `{"id": "`+task.ID+`", "title": "Plan", "status": "done", "comment": "Called."}`), "", alice); err != nil {
		t.Fatal(err)
	}
	if now := underLockNow(t, wk, task.ID); now.IsOpen() || len(now.Comments) != 1 {
		t.Fatalf("written: %+v", now)
	}
	at := wikitest.HeadSHA(t, wk, "main")
	if !storetest.KeptWhole() {
		at += "@main"
	}
	if said, failed := spacedToolsCall(t, wk, "undo_changes", map[string]any{"versions": []string{at}}, alice); failed {
		t.Fatal(said)
	}
	if now, open := underLockNow(t, wk, task.ID), wk.Access.TaskFiles.Open(alice); !now.IsOpen() || now.Title != "Report" || len(now.Comments) != 0 || len(open) != 1 {
		t.Errorf("undone: %+v; %d open", now, len(open))
	}
}

// A private task that goes to a space in the call takes the comment with
// it, once; where the move is cut in half it says so, and the task as it was
// stays private, the copy with the comment beside it; asked first, it stays private, without the comment.
func TestUpdateTaskMovesATaskWithItsComment(t *testing.T) {
	config := ""
	for _, name := range []string{"alice", "bob"} {
		config += "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n"
	}
	wk, _ := wikitest.ConfigWikiSpaces(t, config, map[string]string{"x": "members = bob:owns, alice:writes\n"})
	wk.Store.Cfg.Caps.History = true // a move between spaces needs it
	storetest.GitOn(t, wk.Store)
	alice, bob, tl := access.AsUser("alice"), access.AsUser("bob"), toolsFor(wk)
	if _, err := wk.Tasks.CreateTask(bob, underLockObj(t, `{"title": "Notes", "list": "x/general"}`), "Add"); err != nil {
		t.Fatal(err) // it makes the space's list
	}
	const own = "~/alice/home/_tasks/tasks.json"
	for _, cut := range []bool{false, true} {
		task, err := wk.Tasks.CreateTask(alice, underLockObj(t, `{"title": "Report", "list": ""}`), "Add")
		if err != nil {
			t.Fatal(err)
		}
		call := func(confirm string) error {
			_, err := tl.updateTaskTool(underLockObj(t, `{"id": "`+task.ID+`", "list": "x/general", "comment": "Called @bob", "assignee": "alice", "confirm": "`+confirm+`"}`), "", alice)
			return err
		}
		asked := call("")
		if asked == nil || !strings.HasPrefix(asked.Error(), "Not moved: ") {
			t.Fatalf("not asked: %v", asked)
		}
		if now := underLockNow(t, wk, task.ID); !now.Private() || len(now.Comments) != 0 {
			t.Errorf("asked: private %v, %d comments", now.Private(), len(now.Comments))
		}
		if cut {
			wikitest.FailSequencePart(wk, own)
		}
		err = call(fileNoteAcrossConfirm(asked))
		if cut && !storetest.KeptWhole() {
			if !errors.Is(err, taskfiles.ErrInBoth) {
				t.Errorf("cut: said %v, want %v", err, taskfiles.ErrInBoth)
			}
			if old := wikitest.FileText(t, filepath.Join(wk.Store.Cfg.Data, own)); !strings.Contains(old, task.ID) || strings.Contains(old, "Called") {
				t.Errorf("cut: alice's file holds %s", old)
			}
			if bobs := wk.Tasks.FindTasks(bob, task.ID); len(bobs) != 1 || len(bobs[0].Comments) != 1 {
				t.Errorf("cut: bob sees %+v", bobs)
			}
			break
		}
		if err != nil {
			t.Errorf("cut %v: said %v", cut, err)
		}
		now, bobs := underLockNow(t, wk, task.ID), wk.Tasks.FindTasks(bob, task.ID)
		if now.Private() || len(bobs) != 1 || len(now.Comments) != 1 {
			t.Errorf("cut %v: private %v, bob sees %d, %d comments", cut, now.Private(), len(bobs), len(now.Comments))
		}
	}
}
