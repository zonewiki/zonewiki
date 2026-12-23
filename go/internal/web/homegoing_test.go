package web

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/mcp"
	"zonewiki/internal/people"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki/wikitest"
)

// While the deletion for good of a user's home isn't finished, the note and
// task doors tell them that, not that their connection wasn't given it; a
// connection that wasn't is still told so, and nobody else hears of it.
func TestDoorsSayAHomeIsBeingDeleted(t *testing.T) {
	const going = "Your private pages, notes and tasks are being deleted for good: nothing can be written there until that is done."
	wikitest.Set(t, &people.ReloadEvery, 0)
	d := newHeldBackWiki(t)
	d.heldBack(`{"format": 2, "id": "00000000000000aa", "kind": "space", "user": "dana", "at": "", "key": "~/alice/home", "direction": "erase", "erase": {"owner": "alice"}, "stage": ""}`)
	d.form("/spaces", nil) // the intent taken up
	for door, call := range map[string][2]string{
		"note":         {"/api/notes", `{"title": "Milk", "content": "x"}`},
		"task":         {"/api/tasks", `{"title": "Milk"}`},
		"private list": {"/api/tasks/lists", `{"name": "seeds", "for": "private"}`},
		"assistant's":  {"/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"create_task","arguments":{"title":"Milk"}}}`},
	} {
		w := d.json(call[0], call[1])
		if body := w.Body.String(); !strings.Contains(body, going) || strings.Contains(body, "wasn't given") {
			t.Errorf("%s: %d %s", door, w.Code, body)
		}
	}
	alice := access.AsUser("alice")
	hers := taskmodel.UserOwner("alice")
	ungiven := alice
	ungiven.NoPrivate = true
	if err := d.wk.Access.MayPutAt(ungiven, hers); err == nil || !strings.HasPrefix(err.Error(), "This connection wasn't given your private pages") {
		t.Errorf("a connection without Private is told %q", err)
	}
	for door, err := range map[string]error{
		"a task put there": d.wk.Access.MayPutAt(alice, hers),
		"an undo":          d.wk.Tasks.MayUndoTask(alice, &tasklogic.TaskUndo{To: &access.Task{ID: "h1", Owner: hers}}, nil, nil),
	} {
		if err == nil || err.Error() != going {
			t.Errorf("%s: %v", door, err)
		}
	}
	if d.wk.Access.HomeGoing(access.AsUser("bob")) || !d.wk.Access.HomeGoing(alice) {
		t.Error("whose home is going is mixed up")
	}
	if said := mcp.For(d.wk).NotYours("~/alice/home/x", alice); !strings.Contains(said, "yours is being deleted for good") {
		t.Errorf("the assistant's words: %s", said)
	}
}
