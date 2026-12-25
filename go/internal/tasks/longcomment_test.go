package tasks

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/plaintest"
)

// A comment longer than one may be written here, put in the task file by
// hand, stays whole over the next writes of its task: a new comment, a
// field, and the undo of its own delete.
func TestALongCommentInTheFileStaysWhole(t *testing.T) {
	t.Parallel()
	cn := seriesContent(t)
	alice := access.AsUser("alice")
	task := seriesTask(t, cn, `{"title": "Offer"}`)
	if _, err := cn.AddComment(alice, task.ID, "By hand", "Comment"); err != nil {
		t.Fatal(err)
	}
	path, long := cn.TaskFiles.OpenPath(task.Owner), strings.Repeat("y", 3007)
	rel, err := filepath.Rel(cn.Cfg.Data, path)
	if err != nil {
		t.Fatal(err)
	}
	accesstest.PutFile(t, cn.Access, filepath.ToSlash(rel), []byte(strings.Replace(plaintest.FileText(t, path), "By hand", long, 1)))
	kept := func(after string) {
		t.Helper()
		if cs := seriesOpen(cn)[task.ID].Comments; len(cs) == 0 || cs[0].Text != long {
			t.Fatalf("after %s: %d comments, the first of %d characters", after, len(cs), len(cs[0].Text))
		}
	}
	kept("the edit by hand")
	if _, err := cn.AddComment(alice, task.ID, "Another", "Comment"); err != nil {
		t.Fatal(err)
	}
	kept("a comment")
	seriesWrite(t, cn, task.ID, `{"title": "Order"}`)
	kept("a new title")
	undeleteComment(t, cn, alice, task.ID, seriesOpen(cn)[task.ID].Comments[0].ID)
	kept("its delete undone")
}
