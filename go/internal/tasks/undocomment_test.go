package tasks

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// deletedComment: who's delete of the comment cid of the task id, and the
// write its undo sends.
func deletedComment(t *testing.T, cn *Tasks, who access.Asker, id, cid string) jsonobj.Obj {
	t.Helper()
	undos := tasklogic.Undos{}
	if _, err := cn.DeleteComment(who, id, cid, undos); err != nil {
		t.Fatal(err)
	}
	return undoFieldsOf(t, undos, place.ParseTaskRef(id).ID, "")
}

// undeleteComment deletes the comment cid of the task id and undoes that.
func undeleteComment(t *testing.T, cn *Tasks, who access.Asker, id, cid string) {
	t.Helper()
	if _, err := cn.UpdateTask(who, id, deletedComment(t, cn, who, id, cid), ""); err != nil {
		t.Fatal(err)
	}
}

// undoCommentWiki: a task of the space garden (alice owns it, bob writes)
// with a comment of each of them and one by no one.
func undoCommentWiki(t *testing.T) *Tasks {
	garden := taskmodel.SpaceOwner("garden")
	cn := sameIDWiki(t, nil)
	storeTasksByHand(t, cn, cn.TaskFiles.PathIn(garden, "beds", "tasks.json"),
		&access.Task{ID: sameIDWritten, Title: "Water", List: "beds", Owner: garden, Comments: []Comment{
			{ID: "c1", At: "2026-01-02T10:00", By: "alice", Text: "Hers"}, {ID: "c2", At: "2026-01-02T10:00", By: "bob", Text: "His"},
			{ID: "c3", At: "2026-01-02T10:00", Text: "No one's"}}})
	return cn
}

// The undo of a comment's delete puts back that one at its place, and leaves
// what was added, changed or deleted since, by anyone, also where who undoes
// owns the space.
func TestTheUndoOfACommentsDeleteTouchesNoOther(t *testing.T) {
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	for name, c := range map[string]struct {
		who       access.Asker
		cid, want string
	}{
		"its author, a writer": {bob, "c2", "c1 alice: Hers, more|c2 bob: His|c3 : Changed|? bob: Bob's|? alice: Alice's"},
		"an owner, bob's":      {alice, "c2", "c1 alice: Hers, more|c2 bob: His|c3 : Changed|? bob: Bob's|? alice: Alice's"},
	} {
		t.Run(name, func(t *testing.T) {
			cn := undoCommentWiki(t)
			undo := deletedComment(t, cn, c.who, sameIDWritten, c.cid)
			_, err1 := cn.AddComment(bob, sameIDWritten, "Bob's", "")
			_, err2 := cn.AddComment(alice, sameIDWritten, "Alice's", "")
			_, err3 := cn.EditComment(alice, sameIDWritten, "c1", nil, "Hers, more")
			_, err4 := cn.EditComment(bob, sameIDWritten, "c3", nil, "Changed")
			for _, err := range []error{err1, err2, err3, err4} {
				if err != nil {
					t.Fatal(err)
				}
			}
			for range 2 { // sent twice, it comes back once
				undos := tasklogic.Undos{}
				back, err := cn.ChangeTask(c.who, sameIDWritten, tasklogic.TaskChange{Data: undo, Undos: undos})
				if err != nil {
					t.Fatal(err)
				}
				if u := undos.Of(back); u.Undo != nil || u.Kept != nil {
					t.Errorf("answered %+v", u)
				}
				got := commentsHeld(t, cn, sameIDWritten)
				for _, added := range cn.TaskFiles.Find(sameIDWritten).Comments[3:] {
					got = strings.Replace(got, added.ID, "?", 1)
				}
				if got != c.want {
					t.Errorf("%s\nwant %s", got, c.want)
				}
			}
		})
	}
}

// A comment changed after its undo keeps the change when that is sent again,
// and the answer names it as left. A batch puts one back as a single write.
func TestTheUndoOfACommentsDeleteSentAgain(t *testing.T) {
	bob := access.AsUser("bob")
	cn := undoCommentWiki(t)
	undo := deletedComment(t, cn, bob, sameIDWritten, "c2")
	undo.Set("id", sameIDWritten)
	if _, _, err := cn.ChangeTasks(bob, []jsonobj.Obj{undo}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.EditComment(bob, sameIDWritten, "c2", nil, "His, more"); err != nil {
		t.Fatal(err)
	}
	undos := tasklogic.Undos{}
	if _, _, err := cn.ChangeTasks(bob, []jsonobj.Obj{undo}, undos); err != nil {
		t.Fatal(err)
	}
	if kept := undoneOf(undos, sameIDWritten).Kept; len(kept) != 1 || kept[0] != "comment" {
		t.Errorf("kept %q", kept)
	}
	if now := commentsHeld(t, cn, sameIDWritten); now != "c1 alice: Hers|c2 bob: His, more|c3 : No one's" {
		t.Error(now)
	}
}

// A comment deleted from each of two owners' tasks of one id comes back to
// each: the second delete doesn't forget the first.
func TestACommentDeletedFromBothCopiesComesBack(t *testing.T) {
	alice, main, inbox := access.AsUser("alice"), taskmodel.SharedOwner(), taskmodel.UserOwner("alice")
	comment := func(text string) string { // changed in one since the copy was made
		return `,"comments":[{"id":"c1","at":"2026-01-02T10:00","by":"alice","text":"` + text + `"}]`
	}
	cn := sameIDWiki(t, []sameIDPut{{main, "tasks", sameIDWritten, comment("Hers")}, {inbox, "tasks", sameIDWritten, comment("Hers, more")}})
	undos := map[string]jsonobj.Obj{}
	for _, o := range []access.Owner{main, inbox} {
		name := place.TaskRefText(sameIDWritten, o)
		undos[name] = deletedComment(t, cn, alice, name, "c1")
	}
	for name, undo := range undos {
		if back, err := cn.UpdateTask(alice, name, undo, ""); err != nil || len(back.Comments) != 1 {
			t.Errorf("%s: %v, %+v", name, err, back)
		}
	}
}

// An undo writes no comment but the one its sender deleted there, to the
// letter: not in another's name, with other words, another time or place, on
// another task, nor one that someone else took away.
func TestAnUndoForgesNoComment(t *testing.T) {
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	cn := undoCommentWiki(t)
	undo := deletedComment(t, cn, bob, sameIDWritten, "c2")
	other, err := cn.CreateTask(bob, changeTaskData(`{"title": "Other", "list": "garden/beds"}`), "")
	if err != nil {
		t.Fatal(err)
	}
	refused := func(what string, who access.Asker, id string, data jsonobj.Obj) {
		t.Helper()
		if _, err := cn.UpdateTask(who, id, data, ""); err == nil {
			t.Errorf("%s: taken", what)
		}
	}
	refused("bob's own delete, by alice", alice, sameIDWritten, undo)
	refused("on another task", bob, other.ID, undo)
	for key, value := range map[string]string{"id": "c9", "at": "2020-01-01T10:00", "by": "alice", "text": "Forged", "after": "c3"} {
		var u map[string]map[string]string
		if err := json.Unmarshal(undo["undo"], &u); err != nil {
			t.Fatal(err)
		}
		u["comment"][key] = value
		data := jsonobj.Obj{}
		data.Set("undo", u)
		refused("another "+key, bob, sameIDWritten, data)
	}
	refused("the list sent whole", alice, sameIDWritten, changeTaskData(`{"comments": []}`))
	if now := commentsHeld(t, cn, sameIDWritten); now != "c1 alice: Hers|c3 : No one's" {
		t.Error(now)
	}
	if got := commentsHeld(t, cn, other.ID); got != "" {
		t.Error("on the other task:", got)
	}
}

// The undo of a delete is good until the comment is deleted anew: one that its
// author took away since doesn't come back by an older undo of the space's
// owner; the author's own still does.
func TestAnOldUndoBringsBackNoCommentDeletedSince(t *testing.T) {
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	cn := undoCommentWiki(t)
	old := deletedComment(t, cn, alice, sameIDWritten, "c2")
	if _, err := cn.UpdateTask(alice, sameIDWritten, old, ""); err != nil {
		t.Fatal(err)
	}
	his := deletedComment(t, cn, bob, sameIDWritten, "c2")
	if _, err := cn.UpdateTask(alice, sameIDWritten, old, ""); err == nil {
		t.Error("alice's old undo: taken")
	}
	if now := commentsHeld(t, cn, sameIDWritten); now != "c1 alice: Hers|c3 : No one's" {
		t.Error(now)
	}
	if _, err := cn.UpdateTask(bob, sameIDWritten, his, ""); err != nil {
		t.Error("bob's undo:", err)
	}
}

// Whatever takes a comment off its task, alone or with the task, uses up the
// undo of an earlier delete of it, so none brings it back once the task is
// there without it; that of a comment that wasn't on the task then is still
// good.
func TestAWriteThatTakesACommentAwayEndsTheUndosOfItsDeletes(t *testing.T) {
	type step = func(t *testing.T, cn *Tasks, was *access.Task) // was: the task as it was at first
	garden, yard, alice := taskmodel.SpaceOwner("garden"), taskmodel.SpaceOwner("yard"), access.AsUser("alice")
	ref := place.TaskRefText(sameIDWritten, garden)
	undoTo := func(title string) step { // an undo in Changes, to the task before bob's comment
		return func(t *testing.T, cn *Tasks, was *access.Task) {
			to := was.Clone()
			to.Title, to.Comments = title, slices.DeleteFunc(to.Comments, func(c Comment) bool { return c.ID == "c2" })
			undoInChanges(t, cn, alice, &tasklogic.TaskUndo{ID: sameIDWritten, Left: cn.TaskFiles.Find(sameIDWritten), To: to})
		}
	}
	undoMade := func(t *testing.T, cn *Tasks, _ *access.Task) { // of the change that made the task
		undoInChanges(t, cn, alice, &tasklogic.TaskUndo{ID: sameIDWritten, Left: cn.TaskFiles.Find(sameIDWritten)})
	}
	copied := func(t *testing.T, cn *Tasks, was *access.Task) { // the space yard has the task too
		theirs := was.Clone()
		theirs.Owner, theirs.List = yard, "plots"
		storeTasksByHand(t, cn, cn.TaskFiles.PathIn(yard, "plots", "tasks.json"), theirs)
	}
	deleted := func(t *testing.T, cn *Tasks, _ *access.Task) {
		if err := cn.DeleteTask(alice, sameIDWritten, "Delete"); err != nil {
			t.Fatal(err)
		}
	}
	moved := func(from, to access.Owner) step {
		return func(t *testing.T, cn *Tasks, _ *access.Task) {
			cn.WithPagesLocked(func(ph shared.PagesHeld) {
				if _, err := cn.MoveListTo(ph, alice, tasksyntax.ListInfo{Name: "beds", Owner: from}, to, "Move", "", nil, nil); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
	deletedThere := func(t *testing.T, cn *Tasks, _ *access.Task) {
		accesstest.WriteSpace(t, cn.Access, "yard", "members = alice:writes, bob:writes\n")
		deletedComment(t, cn, access.AsUser("bob"), sameIDWritten, "c2")
	}
	for name, c := range map[string]struct {
		open  bool // alice's delete isn't undone before the steps, and can be after them
		steps []step
	}{
		"an undo in Changes":                     {false, []step{undoTo("Water")}},
		"an undo in Changes, of one of two":      {false, []step{copied, undoTo("Water")}},
		"an undo in Changes, of the whole task":  {false, []step{undoMade, undoTo("Water")}},
		"the task's delete":                      {false, []step{deleted, undoTo("Water")}},
		"a move, and bob's delete there":         {false, []step{moved(garden, yard), deletedThere, moved(yard, garden)}},
		"open, an undo in Changes of the title":  {true, []step{undoTo("Before")}},
		"open, the task's delete, and it's back": {true, []step{deleted, undoTo("Water")}},
		"open, a move and one back":              {true, []step{moved(garden, yard), moved(yard, garden)}},
	} {
		t.Run(name, func(t *testing.T) {
			cn := undoCommentWiki(t)
			was := cn.TaskFiles.Find(sameIDWritten).Clone()
			old := deletedComment(t, cn, alice, ref, "c2")
			if !c.open {
				if _, err := cn.UpdateTask(alice, ref, old, ""); err != nil {
					t.Fatal(err)
				}
			}
			for _, do := range c.steps {
				do(t, cn, was)
			}
			want := "c1 alice: Hers|c3 : No one's"
			if now := commentsHeld(t, cn, sameIDWritten); now != want {
				t.Fatalf("before alice's undo: %s", now)
			}
			if c.open {
				want = "c1 alice: Hers|c2 bob: His|c3 : No one's"
			}
			if _, err := cn.UpdateTask(alice, ref, old, ""); (err == nil) != c.open {
				t.Errorf("alice's undo: %v", err)
			}
			if now := commentsHeld(t, cn, sameIDWritten); now != want {
				t.Errorf("%s\nwant %s", now, want)
			}
		})
	}
}

// undoInChanges: who's undo in Changes of u, written as one of tasks alone is.
func undoInChanges(t *testing.T, cn *Tasks, who access.Asker, u *tasklogic.TaskUndo) {
	t.Helper()
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	tw, err := cn.TaskUndoLocked(who, []*tasklogic.TaskUndo{u})
	if err != nil {
		t.Fatal(err)
	}
	if err := cn.TaskFiles.WriteBothLocked(who, tw.Active, tw.Closed, "Undo"); err != nil {
		t.Fatal(err)
	}
}

// A comment's text can't pass for the other parts of what Zonewiki remembers
// of it, whatever characters it has: nobody deletes their own and gets back
// one in another's name.
func TestACommentsTextForgesNoOtherComment(t *testing.T) {
	bob := access.AsUser("bob")
	cn := undoCommentWiki(t)
	made, err := cn.AddComment(bob, sameIDWritten, "alice\x00\x00Forged", "")
	if err != nil {
		t.Fatal(err)
	}
	c := made.Comments[len(made.Comments)-1]
	deletedComment(t, cn, bob, sameIDWritten, c.ID)
	// The parts joined by NUL, read one place further on.
	data := jsonobj.Obj{}
	data.Set("undo", tasklogic.Undo{Comment: &tasklogic.DeletedComment{ID: c.ID + "\x00" + c.At + "\x00bob", At: "c3", By: "alice", Text: "Forged"}})
	if _, err := cn.UpdateTask(bob, sameIDWritten, data, ""); err == nil {
		t.Error("a comment by alice: taken")
	}
	if now := commentsHeld(t, cn, sameIDWritten); now != "c1 alice: Hers|c2 bob: His|c3 : No one's" {
		t.Errorf("%q", now)
	}
}

// Who may no longer write where the task is puts back no comment there, nor
// who no longer sees it.
func TestTheUndoOfACommentsDeleteAsksWhoMayWriteNow(t *testing.T) {
	bob := access.AsUser("bob")
	for _, members := range []string{"alice:owns, bob:reads", "alice:owns"} {
		cn := undoCommentWiki(t)
		undo := deletedComment(t, cn, bob, sameIDWritten, "c2")
		accesstest.WriteSpace(t, cn.Access, "garden", "members = "+members+"\n")
		if _, err := cn.UpdateTask(bob, sameIDWritten, undo, ""); err == nil {
			t.Errorf("%s: taken", members)
		}
		if _, _, err := cn.ChangeTasks(bob, []jsonobj.Obj{{"id": []byte(`"` + sameIDWritten + `"`), "undo": undo["undo"]}}, nil); err == nil && members != "alice:owns" {
			t.Errorf("%s, in a batch: taken", members)
		}
		if now := commentsHeld(t, cn, sameIDWritten); now != "c1 alice: Hers|c3 : No one's" {
			t.Errorf("%s: %s", members, now)
		}
	}
}

// Another task imported under the id of one deleted for good gets no comment
// by the undo of a comment's delete on that one: an owner would have bob's
// words under what he never saw. Nor does the task itself, imported back.
func TestTheUndoOfACommentsDeleteKnowsATaskOfATakenID(t *testing.T) {
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	for _, title := range []string{"Water", "Sell the garden"} {
		cn := undoCommentWiki(t)
		made, err := cn.CreateTask(alice, changeTaskData(`{"title": "Water", "list": "garden/beds"}`), "")
		if err != nil {
			t.Fatal(err)
		}
		task, err := cn.AddComment(bob, made.ID, "Yes", "")
		if err != nil {
			t.Fatal(err)
		}
		undo := deletedComment(t, cn, alice, made.ID, task.Comments[0].ID)
		if err := cn.DeleteTask(alice, made.ID, ""); err != nil {
			t.Fatal(err)
		}
		snap := jsonobj.Obj{}
		for k, v := range map[string]string{"id": made.ID, "title": title, "list": "garden/beds", "created_at": made.CreatedAt, "created_by": "alice"} {
			snap.Set(k, v)
		}
		file, err := json.Marshal([]jsonobj.Obj{snap})
		if err != nil {
			t.Fatal(err)
		}
		if got, err := cn.ImportTasksOp(sharedtest.HoldPages(t, cn), alice, file, "", "", "", ""); err != nil || len(got.IDs) != 1 {
			t.Fatalf("the import: %+v, %v", got, err)
		}
		if _, err := cn.UpdateTask(alice, made.ID, undo, ""); err == nil {
			t.Errorf("%s: the undo is taken", title)
		}
		if now := commentsHeld(t, cn, made.ID); now != "" {
			t.Errorf("%s: %q", title, now)
		}
	}
}

// Of two comments alike in all but the id, each deleted, neither delete
// forgets the other's, also with what Zonewiki remembers full: both come back.
func TestTheUndosOfTwoCommentsAlike(t *testing.T) {
	bob := access.AsUser("bob")
	cn := undoCommentWiki(t)
	cn.seenBy.Lock()
	for i := range seenByMax {
		cn.rememberLocked(strconv.Itoa(i))
	}
	cn.seenBy.Unlock()
	var ids []string
	for range 2 {
		task, err := cn.AddComment(bob, sameIDWritten, "Same", "")
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, task.Comments[len(task.Comments)-1].ID)
	}
	before := commentsHeld(t, cn, sameIDWritten)
	first, second := deletedComment(t, cn, bob, sameIDWritten, ids[0]), deletedComment(t, cn, bob, sameIDWritten, ids[1])
	for _, undo := range []jsonobj.Obj{second, first} {
		if _, err := cn.UpdateTask(bob, sameIDWritten, undo, ""); err != nil {
			t.Error(err)
		}
	}
	if now := commentsHeld(t, cn, sameIDWritten); now != before {
		t.Errorf("%s\nwant %s", now, before)
	}
}
