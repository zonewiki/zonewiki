package tasks

import (
	"os/exec"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// A full wiki (storage-max reached) still saves task writes, which are
// edits and never ask for room (Storage limit in docs/spec/users.md):
// a close into a list's first closed.json, a move into a list without a
// tasks.json, though each makes a file.
func TestAFullWikiStillWritesTasks(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "alice")
	storetest.GitOn(t, cn.Store)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	mustList(t, ph, cn, "alice", "hardware", false)
	milk := newTestTask(t, ph, cn, "alice", "Milk", false, "list", "shop")
	eggs := newTestTask(t, ph, cn, "alice", "Eggs", false, "list", "shop")
	accesstest.ForgetUsage(t, cn.Access)
	s := *cn.Settings()
	s.StorageMax = accesstest.UsedBytes(t, cn.Access, true) + 5
	cn.Current.Store(&s)
	set := func(id, key string, value any) error {
		data := jsonobj.Obj{}
		data.Set(key, value)
		_, err := cn.UpdateTask(access.AsUser("alice"), id, data, "")
		return err
	}
	if err := set(milk.ID, "completed", true); err != nil {
		t.Errorf("closed in a full wiki: %v", err)
	}
	if err := set(eggs.ID, "list", "hardware"); err != nil {
		t.Errorf("moved in a full wiki: %v", err)
	}
	for _, p := range []string{cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "shop", "closed.json"), cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "hardware", "tasks.json")} {
		if !accesstest.Has(cn.Access, p) {
			t.Errorf("%s: not there", p)
		}
	}
}
