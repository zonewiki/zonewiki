package content

import (
	"path/filepath"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// The task store's two hooks, which New hands access.NewAccess, are this
// content's own methods (catchUpTasks, carryTaskFiles), so that they follow
// the store the content is on: when its store is swapped, as NewWikiIn
// swaps NewWiki's, a task's files are carried in the new store's folder.
// A hook bound to another content would carry them in that content's.
func TestAContentsTaskStoreHooksAreItsOwn(t *testing.T) {
	cn := testContent(t, nil)
	st, err := store.NewIn(t.TempDir(), nil, "", func(store.Commit) {}, func() {}, func(_, _ *people.Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	old := cn.Store
	cn.Store, cn.Access.Store = st, st
	t.Cleanup(func() { cn.Store, cn.Access.Store = old, old })
	from := filepath.Join(st.Cfg.Data, filepath.FromSlash(place.TaskFilesFolder("", "t1")), "_assets", "a.png")
	storeByHandAt(t, cn, from, "a") // in the swapped store, cn's now
	writes, err := cn.TaskFiles.Carry([]taskfiles.Moved{{ID: "t1", From: "", To: taskmodel.SpaceOwner("dev")}})
	to := place.TaskFilesFolder(taskmodel.SpaceOwner("dev"), "t1") + "/_assets/a.png"
	if err != nil || len(writes) != 1 || writes[0].Rel != to || !writes[0].MayFail {
		t.Errorf("the carry is %+v, %v, want the move of a.png to %s: the hook doesn't see the swapped store's file, it isn't this content's", writes, err, to)
	}
}

// The other hook, the catch-up, is this content's too: called by the task
// store with a file a refused commit left as alice's draft, it commits that
// file in this content's git. One bound to another content would find no
// draft there and commit nothing.
func TestAContentsTaskStoreCatchUpIsItsOwn(t *testing.T) {
	cn := importOpContent(t)
	_, file := catchUpLeftover(t, cn)
	if err := cn.TaskFiles.CatchUp([]string{file}); err != nil {
		t.Fatal(err)
	}
	if left := must(cn.UncommittedFiles()); len(left) != 0 {
		t.Errorf("the task store's catch-up left %v uncommitted: the hook isn't this content's", left)
	}
}

// Its pages and its tasks rest on its one Shared (New): a store swapped on
// the content (as NewWikiIn swaps it) is the one both of them use, and the
// tasks' catch-up bound in New (TestAContentsTaskStoreCatchUpIsItsOwn) is
// of the tasks that rest on it. Two Shareds would each keep their own
// locks, caches and store.
func TestAContentsPagesAndTasksRestOnItsShared(t *testing.T) {
	cn := testContent(t, nil)
	if cn.Pages.Shared != cn.Shared || cn.Tasks.Shared != cn.Shared {
		t.Fatalf("the pages rest on %p, the tasks on %p, the content's own is %p: one Shared, or each has its own PagesMu and store", cn.Pages.Shared, cn.Tasks.Shared, cn.Shared)
	}
	old := cn.Store
	t.Cleanup(func() { cn.Store = old })
	st := &store.Store{}
	cn.Store = st
	if cn.Pages.Store != st || cn.Tasks.Store != st {
		t.Errorf("a store swapped on the content doesn't reach the pages or the tasks: they keep a store of their own")
	}
}
