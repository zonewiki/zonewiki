package content

import (
	"path/filepath"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// The task store's two hooks, which New hands access.NewAccess, are this
// content's own methods (CatchUpTasks, carryTaskFiles), so that they follow
// the store the content is on: when its store is swapped, as NewWikiIn
// swaps NewWiki's, a task's files are carried in the new store's folder.
// A hook bound to another content would carry them in that content's.
func TestAContentsTaskStoreHooksAreItsOwn(t *testing.T) {
	cn := testContent(t, nil)
	st, err := store.NewIn(t.TempDir(), nil, "", func(store.Commit) {}, func(_, _ *people.Settings) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.StartFolder(st.Settings()); err != nil {
		t.Fatal(err)
	}
	old := cn.Store
	cn.Store, cn.Access.Store = st, st
	t.Cleanup(func() { cn.Store, cn.Access.Store = old, old })
	from := filepath.Join(st.Cfg.Data, filepath.FromSlash(layouttest.Uploads(layouttest.TaskFiles(place.OwnerFolder(taskmodel.SharedOwner()), "t1"), "a.png")))
	accesstest.ByHandAt(t, cn.Access, from, "a") // in the swapped store, cn's now
	writes, _, err := cn.TaskFiles.Carry([]taskfiles.Moved{{ID: "t1", From: taskmodel.SharedOwner(), To: taskmodel.SpaceOwner("dev")}})
	to := layouttest.TaskUpload(place.OwnerFolder(taskmodel.SpaceOwner("dev")), "t1", "a.png")
	// Across two stores on git a copy and the old file's removal, in
	// SQLite's one store a move.
	carried := err == nil && len(writes) == 2 && writes[0].Rel == to && writes[1].Rel == accesstest.Rel(cn.Access, from)
	if storetest.KeptWhole() {
		carried = err == nil && len(writes) == 1 && !writes[0].MayFail && writes[0].Rel == to && writes[0].From == accesstest.Rel(cn.Access, from)
	}
	if !carried {
		t.Errorf("the carry is %+v, %v, want a.png carried to %s: the hook doesn't see the swapped store's file, it isn't this content's", writes, err, to)
	}
}
