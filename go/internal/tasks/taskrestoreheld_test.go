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
	sha := headSHA(t, cn)
	alice := access.AsUser("alice")
	task := `{"id": "` + tasklogic.UUID4() + `", "title": "Sow the beans"}`
	theirs := sharedtest.HoldPages(t, other)
	if restored, err := cn.RestoreTasksOp(theirs, alice, []json.RawMessage{json.RawMessage(task)}); err == nil || restored != nil {
		t.Errorf("the restore: %v, %v", restored, err)
	}
	if ids, _, _, err := cn.ImportTasksOp(theirs, alice, json.RawMessage(`[`+task+`]`), "", "", "", ""); err == nil || ids != nil {
		t.Errorf("the import: %v, %v", ids, err)
	}
	if headSHA(t, cn) != sha {
		t.Error("a refused restore or import committed")
	}
}
