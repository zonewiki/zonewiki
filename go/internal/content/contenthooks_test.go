package content

import (
	"os"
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
	from := filepath.Join(st.Cfg.Data, filepath.FromSlash(place.TaskFilesFolder("", "t1")), "a.txt")
	if err := os.MkdirAll(filepath.Dir(from), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(from, []byte("a"), 0o666); err != nil {
		t.Fatal(err)
	}
	paths := cn.TaskFiles.Carry([]taskfiles.Moved{{ID: "t1", From: "", To: taskmodel.SpaceOwner("dev")}})
	to := filepath.Join(st.Cfg.Data, filepath.FromSlash(place.TaskFilesFolder(taskmodel.SpaceOwner("dev"), "t1")), "a.txt")
	if len(paths) != 2 || fileText(t, to) != "a" {
		t.Errorf("the carry went to %v, and the file isn't in the swapped store's %s: the hook isn't this content's", paths, to)
	}
}

// The other hook, the catch-up, is this content's too: called by the task
// store with a file a refused commit left as alice's draft, it commits that
// file in this content's git. One bound to another content would find no
// draft there and commit nothing.
func TestAContentsTaskStoreCatchUpIsItsOwn(t *testing.T) {
	cn := importOpContent(t)
	_, file := catchUpLeftover(t, cn)
	cn.TaskFiles.CatchUp([]string{file})
	if left := must(cn.UncommittedFiles()); len(left) != 0 {
		t.Errorf("the task store's catch-up left %v uncommitted: the hook isn't this content's", left)
	}
}
