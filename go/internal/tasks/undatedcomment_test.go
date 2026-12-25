package tasks

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/plaintest"
)

// A comment written into the task file by hand, without a time, stays over
// the task's next comment and over its comments sent back, as an undo sends
// them.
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
	putFile(t, cn, filepath.ToSlash(rel), []byte(byHand))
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
	sent, err := json.Marshal(seriesOpen(cn)[task.ID].Comments)
	if err != nil {
		t.Fatal(err)
	}
	seriesWrite(t, cn, task.ID, `{"comments": `+string(sent)+`}`)
	kept("its comments sent back", 2)
}
