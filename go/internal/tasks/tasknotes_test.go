package tasks

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/render"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/tasklogic"
)

// A checkbox of a task's notes is ticked and unticked by its key among
// theirs, the rest of the notes as they were; one that isn't there is
// refused, whatever state is asked for, and bob can't tick one of alice's private task.
func TestToggleNoteCheckTicksTheNthBoxAlone(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	made := newTestTask(t, ph, cn, "alice", "Errand", true, "description", "Before the boxes.\n- [ ] one\n- [ ] two\nAfter them.\n")
	id, notes := made.ID, made.Description
	keys := render.TaskLineKeys(notes, false, t.Logf)
	task, err := cn.ToggleNoteCheck(alice, id, keys[1], true)
	if err != nil {
		t.Fatal(err)
	}
	d := task.Description
	if !strings.Contains(d, "- [ ] one\n") || !strings.Contains(d, "[x] two") || !strings.HasPrefix(d, "Before the boxes.\n") || !strings.Contains(d, "After them.") {
		t.Errorf("ticked:\n%s", d)
	}
	if got := openByID(cn, "alice")[id].Description; got != d {
		t.Errorf("as written:\n%s", got)
	}
	head := headSHA(t, cn, "~/alice/home")
	for _, on := range []bool{true, false} {
		_, err := cn.ToggleNoteCheck(alice, id, "none", on)
		if want := refusal.RefuseAs(refusal.RefusedConflict, msgTaskCheckGone); err == nil || err.Error() != want.Error() || headSHA(t, cn, "~/alice/home") != head {
			t.Errorf("a box that isn't there: %v, wrote %v", err, headSHA(t, cn, "~/alice/home") != head)
		}
	}
	if _, err := cn.ToggleNoteCheck(access.AsUser("bob"), id, keys[0], true); err == nil {
		t.Error("bob ticks a box of alice's private task")
	}
	if got := openByID(cn, "alice")[id].Description; got != d || headSHA(t, cn, "~/alice/home") != head {
		t.Errorf("after bob:\n%s", got)
	}
	task, err = cn.ToggleNoteCheck(alice, id, keys[1], false)
	if err != nil || task.Description != notes {
		t.Errorf("unticked: %v\n%s", err, task.Description)
	}
}

// A box of a task's notes asked for ticked is ticked; asked again (the
// first answer was lost) it stays so, and nothing is committed.
func TestToggleNoteCheckToTheStateItHasCommitsNothing(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice, key := access.AsUser("alice"), render.TaskLineKeys("- [ ] one", false, t.Logf)[0]
	ph := sharedtest.HoldPages(t, cn)
	id := newTestTask(t, ph, cn, "alice", "Errand", true, "description", "- [ ] one\n").ID
	task, err := cn.ToggleNoteCheck(alice, id, key, true)
	if err != nil || !strings.HasPrefix(task.Description, "- [x] one") {
		t.Fatalf("ticked: %v, %+v", err, task)
	}
	ticked, head := task.Description, headSHA(t, cn, "~/alice/home")
	if task, err = cn.ToggleNoteCheck(alice, id, key, true); err != nil || task.Description != ticked {
		t.Errorf("ticked again: %v, %+v", err, task)
	}
	if got := headSHA(t, cn, "~/alice/home"); got != head {
		t.Errorf("ticked again: committed %s after %s", got, head)
	}
}

// Tags are added and taken off several tasks in one commit, case
// ignored: a tag a task has keeps its spelling, a new one is as given. Without ids or tags it is
// refused; a task bob can't write is never changed by his batch.
func TestTagTasksChangesTheTasksInOneCommit(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	a := newTestTask(t, ph, cn, "alice", "A", true).ID
	b := newTestTask(t, ph, cn, "alice", "B", false).ID
	if _, _, err := cn.TagTasks(alice, []string{a}, []string{"Home"}, nil, "Tag tasks", nil); err != nil {
		t.Fatal(err)
	}
	head := accesstest.Head(t, cn.Access)
	updated, changed, err := cn.TagTasks(alice, []string{a, b}, []string{"home", "Work"}, nil, "Tag tasks", nil)
	if err != nil || len(updated) != 2 || changed != 2 {
		t.Fatalf("tagged: %v, %d, changed %d", err, len(updated), changed)
	}
	tags := func(id string) []string { return openByID(cn, "alice")[id].Tags }
	if !slices.Equal(tags(a), []string{"Home", "Work"}) || !slices.Equal(tags(b), []string{"home", "Work"}) {
		t.Errorf("added: %q %q", tags(a), tags(b))
	}
	if !storeOneAfter(t, cn, head) {
		t.Errorf("not one commit after %s", head)
	}
	if _, _, err := cn.TagTasks(alice, []string{a}, nil, []string{"HOME"}, "Tag tasks", nil); err != nil || !slices.Equal(tags(a), []string{"Work"}) {
		t.Errorf("taken off: %v %q", err, tags(a))
	}
	if updated, changed, err := cn.TagTasks(alice, []string{a, b, "gone"}, []string{"HOME"}, nil, "Tag tasks", nil); err != nil || len(updated) != 2 || changed != 1 {
		t.Errorf("one had it, one is gone: %v, %d tasks, %d changed", err, len(updated), changed)
	}
	if _, _, err := cn.TagTasks(alice, []string{a}, nil, []string{"home"}, "Tag tasks", nil); err != nil {
		t.Error(err)
	}
	head, own := accesstest.Head(t, cn.Access), len(storeSubjectsOf(t, cn, "~/alice/home"))
	for what, c := range map[string]struct{ ids, add, remove []string }{
		"no ids":  {nil, []string{"x"}, nil},
		"no tags": {[]string{a}, nil, nil},
		"a blank": {[]string{a}, []string{" "}, nil},
	} {
		if _, _, err := cn.TagTasks(alice, c.ids, c.add, c.remove, "Tag tasks", nil); err == nil || !strings.Contains(err.Error(), string(msgTaskTagsMissing)) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if accesstest.Head(t, cn.Access) != head || len(storeSubjectsOf(t, cn, "~/alice/home")) != own {
		t.Error("a refused batch was committed")
	}
	if updated, _, err := cn.TagTasks(access.AsUser("bob"), []string{a}, []string{"bobs"}, nil, "Tag tasks", nil); err == nil && len(updated) != 0 {
		t.Errorf("bob tagged alice's private task: %+v", updated[0])
	}
	if !slices.Equal(tags(a), []string{"Work"}) {
		t.Errorf("alice's task after bob's batch: %q", tags(a))
	}
}

// A box ticked from notes drawn before they changed is found by its key; one
// that can't be told writes and commits nothing. Who may not write the task
// hears the same whether the box is there or not.
func TestToggleNoteCheckByTheKeyShown(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	shown := "- [ ] milk\n- [ ] milk\n- [ ] tea"
	made := newTestTask(t, sharedtest.HoldPages(t, cn), cn, "alice", "Errand", true, "description", "- [ ] new\n"+shown)
	keys, was, head := render.TaskLineKeys(shown, false, t.Logf), made.Description, headSHA(t, cn, "~/alice/home")
	for idx := range 2 {
		_, err := cn.ToggleNoteCheck(alice, made.ID, keys[idx], true)
		if want := refusal.RefuseAs(refusal.RefusedConflict, msgTaskCheckGone); err == nil || err.Error() != want.Error() {
			t.Errorf("twin %d: %v", idx, err)
		}
	}
	_, there := cn.ToggleNoteCheck(bob, made.ID, keys[2], true)
	_, gone := cn.ToggleNoteCheck(bob, made.ID, "none", true)
	if there == nil || gone == nil || there.Error() != gone.Error() || strings.Contains(gone.Error(), "notes") {
		t.Errorf("bob: %v, for a box that isn't there %v", there, gone)
	}
	if got := openByID(cn, "alice")[made.ID].Description; got != was || headSHA(t, cn, "~/alice/home") != head {
		t.Errorf("refused, but written: %q", got)
	}
	task, err := cn.ToggleNoteCheck(alice, made.ID, keys[2], true)
	if err != nil || !strings.HasPrefix(task.Description, "- [ ] new\n- [ ] milk\n- [ ] milk\n- [x] tea <!--d:") {
		t.Errorf("tea: %v, %+v", err, task)
	}
}

// What alice brought in with an import she may delete for good though
// others made it, while Zonewiki runs: before she brought it she may not,
// nor may she what bob brought; past tasklogic.BroughtMax the oldest is
// forgotten, and with it her leave.
func TestNoteBroughtLetsItsImporterDeleteAlone(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	task := newTestTask(t, ph, cn, "bob", "Bob's shared", false)
	other := newTestTask(t, ph, cn, "bob", "Another", false)
	if cn.MayDeleteTask(alice, task) {
		t.Fatal("alice may delete bob's shared task before any import")
	}
	cn.noteBrought("alice", []*access.Task{task})
	cn.noteBrought("bob", []*access.Task{other})
	if !cn.MayDeleteTask(alice, task) {
		t.Error("alice may not delete the task she brought")
	}
	if cn.MayDeleteTask(alice, other) {
		t.Error("alice may delete the task bob brought")
	}
	cn.noteBrought("alice", []*access.Task{task}) // again: still the oldest
	more := make([]*access.Task, tasklogic.BroughtMax-1)
	for i := range more {
		more[i] = &access.Task{ID: fmt.Sprintf("t%05d", i), Owner: task.Owner}
	}
	cn.noteBrought("alice", more)
	if cn.MayDeleteTask(alice, task) || len(cn.Brought.By) != tasklogic.BroughtMax {
		t.Errorf("past the most kept: %v, %d kept", cn.MayDeleteTask(alice, task), len(cn.Brought.By))
	}
}
