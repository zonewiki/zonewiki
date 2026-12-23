package tasks

import (
	"encoding/json"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/tasklogic"
)

// A restore and an import refuse another wiki's page lock: nothing is
// put back, nothing committed.
func TestARestoreOrImportRefusesAnotherWikisLock(t *testing.T) {
	cn, other := importOpContent(t), importOpContent(t)
	sha := headSHA(t, cn, "~/alice/home")
	alice := access.AsUser("alice")
	task := `{"id": "` + tasklogic.UUID4() + `", "title": "Sow the beans"}`
	theirs := sharedtest.HoldPages(t, other)
	if restored, err := cn.RestoreTasksOp(theirs, alice, []json.RawMessage{json.RawMessage(task)}); err == nil || restored != nil {
		t.Errorf("the restore: %v, %v", restored, err)
	}
	if got, err := cn.ImportTasksOp(theirs, alice, json.RawMessage(`[`+task+`]`), "", "", "", ""); err == nil || got.IDs != nil {
		t.Errorf("the import: %v, %v", got.IDs, err)
	}
	if headSHA(t, cn, "~/alice/home") != sha {
		t.Error("a refused restore or import committed")
	}
}

// Making a list and applying a list's delete refuse another wiki's page
// lock: no list made, none deleted, nothing committed.
func TestListOpsRefuseAnotherWikisLock(t *testing.T) {
	cn, other := importOpContent(t), importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	sha := headSHA(t, cn, "main")
	alice := access.AsUser("alice")
	theirs := sharedtest.HoldPages(t, other)
	if _, err := cn.CreateListOp(theirs, alice, "market", false, false, "", ""); err == nil {
		t.Error("a list made under another wiki's lock")
	}
	cn.TaskFiles.Lock()
	l, _, err := cn.ListDeleteAsked(alice, "shop", "")
	if err != nil {
		cn.TaskFiles.Unlock()
		t.Fatal(err)
	}
	plan, err := cn.PlanListDelete(alice, l, nil, false, "")
	if err != nil {
		cn.TaskFiles.Unlock()
		t.Fatal(err)
	}
	_, err = cn.ApplyListDelete(theirs, alice, plan, "")
	cn.TaskFiles.Unlock()
	if err == nil {
		t.Error("a list deleted under another wiki's lock")
	}
	if headSHA(t, cn, "main") != sha {
		t.Error("a refused list op committed")
	}
}

// Every exported method of Tasks that takes a PagesHeld refuses another
// wiki's value by its own first check, before it reads or writes
// anything (sharedtest.EveryTakerRefuses).
func TestEveryTasksTakerRefusesAnotherWikisLock(t *testing.T) {
	t.Parallel()
	tk, other := testTasks(t, nil), testTasks(t, nil)
	if n := sharedtest.EveryTakerRefuses(t, tk, sharedtest.HoldPages(t, other)); n < 15 {
		t.Errorf("%d takers of a PagesHeld called, under the 15 of today (Tasks' own 10 and Shared's 5): the reflection misses some", n)
	}
}
