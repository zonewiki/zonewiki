package tasks

import (
	"path/filepath"
	"regexp"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/plaintest"
)

// A comment written into the task file by hand, without a time, stays over
// the task's next comment and over the undo of its own delete.
func TestACommentByHandWithoutATimeStays(t *testing.T) {
	t.Parallel()
	cn := seriesContent(t)
	alice := access.AsUser("alice")
	task := seriesTask(t, cn, `{"title": "Offer"}`)
	if _, err := cn.AddComment(alice, task.ID, "By hand", "Comment"); err != nil {
		t.Fatal(err)
	}
	path := cn.TaskFiles.OpenPath(task.Owner)
	rel, err := filepath.Rel(cn.Cfg.Data, path)
	if err != nil {
		t.Fatal(err)
	}
	byHand := regexp.MustCompile(`"at":[^{}]*"text"`).ReplaceAllString(plaintest.FileText(t, path), `"text"`)
	accesstest.PutFile(t, cn.Access, filepath.ToSlash(rel), []byte(byHand))
	kept := func(after string, n int) {
		t.Helper()
		if cs := seriesOpen(cn)[task.ID].Comments; len(cs) != n || cs[0].Text != "By hand" || cs[0].At != "" {
			t.Fatalf("after %s: %+v", after, cs)
		}
	}
	kept("the edit by hand", 1)
	if _, err := cn.AddComment(alice, task.ID, "Another", "Comment"); err != nil {
		t.Fatal(err)
	}
	kept("a comment", 2)
	undeleteComment(t, cn, alice, task.ID, seriesOpen(cn)[task.ID].Comments[0].ID)
	kept("its delete undone", 2)
}
