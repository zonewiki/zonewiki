package tasks

import (
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// A start of a wiki without git, kept in a store per space, archives the closed tasks of an earlier
// month in every store: the main space's (a shared list's) and alice's
// home (her own, in no list), each into its month's archive, nothing
// left in this month's file.
func TestArchiveStoresStartWithoutGit(t *testing.T) {
	t.Parallel()
	if storetest.KeptWhole() {
		t.Skip("the wiki kept in another store: the stores split on disk")
	}
	cn := testTasks(t, map[string]string{"main/a": "# A\n", "~/alice/home/b": "# B\n"})
	cn.SplitStores([]storage.StoreKey{"main", "~/alice/home"})
	if cn.Cfg.Caps.History {
		t.Fatal("the fixture keeps a history: this is the start without git")
	}
	clock(t, cn, time.Date(2026, 12, 10, 12, 0, 0, 0, cn.Zone()))
	accesstest.Users(t, cn.Access, "alice")
	writeRegistry(t, cn, taskmodel.SharedOwner(), `{"lists": [{"name": "work"}]}`)
	shared, hers := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "work", "closed.json"), cn.TaskFiles.ClosedPath(taskmodel.UserOwner("alice"))
	for path, task := range map[string]*access.Task{
		shared: {ID: "s1", Title: "Shared done", List: "work", ClosedAt: "2026-02-01T10:00:00", CreatedAt: "2026-01-01T10:00:00"},
		hers:   {ID: "a1", Title: "Hers done", ClosedAt: "2026-03-01T10:00:00", CreatedAt: "2026-01-01T10:00:00"},
	} {
		if err := taskfiles.Write(path, []*access.Task{task}, false); err != nil {
			t.Fatal(err)
		}
		accesstest.Mirror(t, cn.Access, accesstest.Rel(cn.Access, path))
	}
	cn.FileEndedMonths()
	for archive, title := range map[string]string{
		cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "work", "closed-2026-02.json"): "Shared done",
		cn.TaskFiles.ArchivePath(taskmodel.UserOwner("alice"), "2026-03"):           "Hers done",
	} {
		if !accesstest.Has(cn.Access, archive) || !strings.Contains(accesstest.File(t, cn.Access, archive), title) {
			t.Errorf("%s isn't archived in %s", title, accesstest.Rel(cn.Access, archive))
		}
	}
	for _, path := range []string{shared, hers} {
		if accesstest.Has(cn.Access, path) && strings.Contains(accesstest.File(t, cn.Access, path), "done") {
			t.Errorf("%s still holds a task of an earlier month:\n%s", accesstest.Rel(cn.Access, path), accesstest.File(t, cn.Access, path))
		}
	}
}
