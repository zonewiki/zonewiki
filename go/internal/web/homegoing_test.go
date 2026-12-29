package web

import (
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki"
)

// While the deletion for good of a user's home isn't finished, the note and
// task doors tell them that, not that their connection wasn't given it; a
// connection that wasn't is still told so, and nobody else hears of it. The
// sidebar takes no other private space for the default one.
func TestDoorsSayAHomeIsBeingDeleted(t *testing.T) {
	t.Parallel()
	const going = "Your personal space, with its pages, notes and Inbox, is being deleted for good: nothing can be written there until that is done. Your other private spaces aren't part of it."
	d := newHeldBackWiki(t)
	gitDoorSpaceFile(t, d.wk, "~alice/journal", "title = Journal\n")
	d.heldBack(`{"format": 2, "id": "00000000000000aa", "kind": "space", "user": "dana", "at": "", "key": "~/alice/home", "direction": "erase", "erase": {"owner": "alice"}, "stage": ""}`)
	d.wk.Store.LastLook = time.Time{}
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
	line := web(d.wk).spacesOf(&shared.Req{User: alice}, "wiki", wiki.Place{}).Private
	if line.Title != "Private" || len(line.Lines) != 1 || line.Lines[0].Label != "Journal" || len(line.Menu.Private) != 1 || line.Menu.Private[0].Default {
		t.Errorf("Private's line and the other private space's: %+v", line)
	}
}
