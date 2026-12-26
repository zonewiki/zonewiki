package tasks

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskmodel"
)

// commentsHeld: the task's comments in its file, "id by: text" each.
func commentsHeld(t *testing.T, cn *Tasks, id string) string {
	t.Helper()
	var out []string
	for _, c := range cn.TaskFiles.Find(id).Comments {
		out = append(out, c.ID+" "+c.By+": "+c.Text)
	}
	return strings.Join(out, "|")
}

// A comment is its author's alone to edit, and its author's or its space's
// owners' (alice) to delete; refused, nothing is written. Each is one
// commit; the hook is told of the two edits, not of a delete or a refusal.
func TestACommentIsChangedByWhoMay(t *testing.T) {
	garden := taskmodel.SpaceOwner("garden")
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	cn := sameIDWiki(t, nil)
	storeTasksByHand(t, cn, cn.TaskFiles.PathIn(garden, "beds", "tasks.json"),
		&access.Task{ID: sameIDWritten, Title: "Water", List: "beds", Owner: garden, Comments: []Comment{
			{ID: "c1", At: "2026-01-02T10:00", By: "alice", Text: "Hers"}, {ID: "c2", At: "2026-01-02T10:00", By: "bob", Text: "His"}}})
	told := 0
	cn.hooks.TaskWritten = func(...TaskWrite) { told++ }
	commits := changeTaskCommits(cn)
	edit := func(who access.Asker, cid, text string) error {
		_, err := cn.EditComment(who, sameIDWritten, cid, nil, text)
		return err
	}
	del := func(who access.Asker, cid string) error {
		_, err := cn.DeleteComment(who, sameIDWritten, cid, nil, nil)
		return err
	}
	before := commentsHeld(t, cn, sameIDWritten)
	for what, got := range map[string]struct{ err, want error }{
		"bob edits alice's":   {edit(bob, "c1", "Changed"), errNotYourComment},
		"alice edits bob's":   {edit(alice, "c2", "Changed"), errNotYourComment},
		"bob deletes alice's": {del(bob, "c1"), errNotYourComment},
		"no such comment":     {del(bob, "c3"), refusal.ErrNotFound},
		"one who sees none":   {edit(access.AsUser("carol"), "c1", "Changed"), refusal.ErrNotFound},
	} {
		if !errors.Is(got.err, got.want) {
			t.Errorf("%s: %v, want %v", what, got.err, got.want)
		}
	}
	if err := edit(alice, "c1", " \n"); err == nil {
		t.Error("an empty text is taken")
	}
	if now := commentsHeld(t, cn, sameIDWritten); now != before || len(*commits) != 0 {
		t.Errorf("refused, and written: %s, %q", now, *commits)
	}
	if err := errors.Join(edit(bob, "c2", " Changed\r\n"), del(alice, "c2"), edit(alice, "c1", "New")); err != nil {
		t.Fatal(err)
	}
	if now := commentsHeld(t, cn, sameIDWritten); now != "c1 alice: New" {
		t.Error("left:", now)
	}
	if want := []string{"Edit task comment", "Delete task comment", "Edit task comment"}; !reflect.DeepEqual(*commits, want) || told != 2 {
		t.Errorf("commits %q, %d told", *commits, told)
	}
	// What each took away is known as Zonewiki's, so an import may bring it back.
	for _, c := range []Comment{{ID: "c2", By: "bob", Text: "His"}, {ID: "c2", By: "bob", Text: "Changed"}, {ID: "c1", By: "alice", Text: "Hers"}} {
		if !cn.seenBy.set[commentKey(sameIDWritten, c)] {
			t.Errorf("%s of %s is forgotten", c.Text, c.By)
		}
	}
}
