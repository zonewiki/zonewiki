package mcp

import (
	"errors"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// sayLandedDisk: a store's own error, whose text names a folder of the server.
var sayLandedDisk = errors.New("write /srv/data/x: disk full")

// sayLandedWiki: underLockTask's wiki with bob, whose task writes with a
// message that starts with *at fail with fail: after they landed where
// the error says so (ErrNotCommitted, ErrTakeBack), else before. The
// messages of the writes tried are in *tried.
func sayLandedWiki(t *testing.T, at *string, fail error) (wk *wiki.Wiki, tl *Tools, task *access.Task, tried *[]string) {
	t.Helper()
	wk, tl, task = underLockTask(t, `{"title": "Report", "list": "general"}`)
	wikitest.WithUsers(t, wk, "alice", "bob")
	// Another on top of it, so that a move to the top is a change.
	if _, err := wk.Tasks.CreateTask(access.AsUser("alice"), underLockObj(t, `{"title": "Notes", "list": "general"}`), "Add"); err != nil {
		t.Fatal(err)
	}
	tried = &[]string{}
	land := wk.Access.TaskFiles.Land
	wk.Access.TaskFiles.Land = func(user, message string, in taskfiles.PartWords, tasks taskfiles.Touches, l storage.Landing) (storage.Landed, error) {
		subject, _, _ := strings.Cut(message, " (MCP)")
		*tried = append(*tried, subject)
		fails := *at != "" && strings.HasPrefix(message, *at)
		if fails && !errors.Is(fail, storage.ErrNotCommitted) && !errors.Is(fail, storage.ErrTakeBack) {
			return storage.Landed{}, fail
		}
		d, err := land(user, message, in, tasks, l)
		if fails && err == nil {
			err = fail
		}
		return d, err
	}
	return wk, tl, task, tried
}

// Storage failing at each write of a call: the answer starts with what
// landed before it, says of the write that failed what is known, and never
// the store's own text.
func TestUpdateTaskSaysWhatLandedWhereStorageFails(t *testing.T) {
	const one, both = `"title": "Plan", "assignee": "alice", "position": "top", "mine": true, "comment": "Called."`, "The fields were changed and the comment added"
	const batch = `"position": "top", "add_tags": ["new"]`
	for name, c := range map[string]struct {
		args, at string
		fail     error
		says     string // "" for the error itself, nothing said to be written
		title    string
		comments int
	}{
		"the fields":                {one, "Update task", sayLandedDisk, "", "Report", 0},
		"the fields, uncommitted":   {one, "Update task", storage.ErrNotCommitted, both + ", but not committed to the history, and the rest of the call wasn't tried", "Plan", 1},
		"the fields, in part":       {one, "Update task", storage.ErrTakeBack, "Saved in part, not committed: check it; the rest of the call wasn't tried", "Plan", 1},
		"the order":                 {one, "Reorder My tasks", sayLandedDisk, both + ", but not the rest: ", "Plan", 1},
		"the order, refused":        {one, "Reorder My tasks", storage.ErrChanged, both + ", but not the rest: ", "Plan", 1},
		"the order, uncommitted":    {one, "Reorder My tasks", storage.ErrNotCommitted, both + ", and so was the rest, but that isn't committed to the history", "Plan", 1},
		"the tags":                  {batch, "Tag tasks", sayLandedDisk, "The tasks were moved, but the rest failed, and it isn't known whether any of it was written", "Report", 0},
		"the tags, uncommitted":     {batch, "Tag tasks", storage.ErrNotCommitted, "The tasks were moved, and so was the rest, but that isn't committed to the history", "Report", 0},
		"the tags, in part":         {batch, "Tag tasks", storage.ErrTakeBack, "The tasks were moved, but the rest only in part, not committed", "Report", 0},
		"the batch's move":          {batch, "Reorder tasks", sayLandedDisk, "", "Report", 0},
		"the batch's move, no hist": {batch, "Reorder tasks", storage.ErrNotCommitted, "The tasks were moved, but not committed to the history, and the rest of the call wasn't tried", "Report", 0},
	} {
		t.Run(name, func(t *testing.T) {
			at := ""
			wk, tl, task, tried := sayLandedWiki(t, &at, c.fail)
			at = c.at
			id := `"id": "` + task.ID + `", `
			if c.args == batch {
				id = `"ids": ["` + task.ID + `"], `
			}
			_, err := tl.updateTaskTool(underLockObj(t, `{`+id+c.args+`}`), "", access.AsUser("alice"))
			at = ""
			if n := len(*tried); n == 0 || !strings.HasPrefix((*tried)[n-1], c.at) {
				t.Fatalf("tried %q, want the last to be the one that failed", *tried)
			}
			var te *toolError
			switch {
			case err == nil:
				t.Fatal("no error")
			case c.says == "" && (errors.As(err, &te) || !errors.Is(err, c.fail)):
				t.Errorf("the first write failed: %v", err)
			case c.says != "" && (!errors.As(err, &te) || !strings.HasPrefix(te.msg, c.says) || strings.Contains(te.msg, "/srv")):
				t.Errorf("said %q, want %q", err, c.says)
			}
			if now := underLockNow(t, wk, task.ID); now.Title != c.title || len(now.Comments) != c.comments {
				t.Errorf("written: %q, %d comments", now.Title, len(now.Comments))
			}
		})
	}
}

// A position in My tasks that the task won't have once its fields are
// written is refused before any of them is, and one it will have is given.
func TestUpdateTaskRefusesAPlaceInMyTasksBeforeItWrites(t *testing.T) {
	at := ""
	wk, tl, task, tried := sayLandedWiki(t, &at, nil)
	alice := access.AsUser("alice")
	other, err := wk.Tasks.CreateTask(alice, underLockObj(t, `{"title": "Letter", "list": "general", "assignee": "bob"}`), "Add")
	if err != nil {
		t.Fatal(err)
	}
	*tried = nil
	for _, args := range []string{
		`"assignee": "bob", "position": "top"`,
		`"assignee": "alice", "status": "done", "position": "top"`,
		`"assignee": "alice", "after": "` + other.ID + `"`,
	} {
		_, err := tl.updateTaskTool(underLockObj(t, `{"id": "`+task.ID+`", "title": "Plan", "mine": true, "comment": "Called.", `+args+`}`), "", alice)
		if err == nil || !strings.HasPrefix(err.Error(), "Only an open task that is in My tasks") {
			t.Errorf("%s: %v", args, err)
		}
	}
	if now := underLockNow(t, wk, task.ID); now.Title != "Report" || len(now.Comments) != 0 || len(*tried) != 0 {
		t.Errorf("written: %q, %d comments, %q", now.Title, len(now.Comments), *tried)
	}
	said, err := tl.updateTaskTool(underLockObj(t, `{"id": "`+task.ID+`", "assignee": "alice", "position": "top", "mine": true, "comment": "Called."}`), "", alice)
	if err != nil || !strings.HasPrefix(said, "Updated, comment added. ") || strings.Join(*tried, "|") != "Update task|Reorder My tasks" {
		t.Errorf("%v: %s; %q", err, said, *tried)
	}
}

// A comment is in the commit of what the call changes beside it.
func TestUpdateTaskWritesTheCommentWithTheRest(t *testing.T) {
	for args, want := range map[string]string{
		`"title": "Plan"`:   "Updated, comment added.|Update task",
		`"position": "top"`: "Moved, comment added.|Update task",
		`"summary": ""`:     "Comment added.|Comment on task",
	} {
		at := ""
		wk, tl, task, tried := sayLandedWiki(t, &at, nil)
		said, err := tl.updateTaskTool(underLockObj(t, `{"id": "`+task.ID+`", "comment": "Called.", `+args+`}`), "", access.AsUser("alice"))
		if err != nil {
			t.Fatal(err)
		}
		head, commits, _ := strings.Cut(want, "|")
		if !strings.HasPrefix(said, head) || strings.Join(*tried, "|") != commits || len(underLockNow(t, wk, task.ID).Comments) != 1 {
			t.Errorf("%s: %q; %s", args, *tried, said)
		}
	}
}

// Tags the user may not change on one of the tasks are refused before the
// move, not after it.
func TestUpdateTasksRefusesTagsBeforeItMoves(t *testing.T) {
	config := ""
	for _, name := range []string{"alice", "bob"} {
		config += "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n"
	}
	wk, _ := wikitest.ConfigWikiSpaces(t, config, map[string]string{"x": "members = bob:owns, alice:reads\n"})
	alice := access.AsUser("alice")
	theirs, err := wk.Tasks.CreateTask(access.AsUser("bob"), underLockObj(t, `{"title": "Report", "list": "x/general"}`), "Add")
	if err != nil {
		t.Fatal(err)
	}
	refused := wk.Tasks.TagsRefused(alice, theirs, []string{"new"}, nil)
	_, err = toolsFor(wk).updateTaskTool(underLockObj(t, `{"ids": ["`+theirs.ID+`"], "position": "top", "mine": true, "add_tags": ["new"]}`), "", alice)
	if refused == nil || err == nil || err.Error() != refused.Error() {
		t.Errorf("said %v, want %v", err, refused)
	}
}
