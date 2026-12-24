package tasks

import (
	"context"
	"testing"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
)

// The other hook, the catch-up, is this content's too: called by the task
// store with a file a refused commit left as alice's draft, it commits that
// file in this content's git. One bound to another content would find no
// draft there and commit nothing.
func TestAContentsTaskStoreCatchUpIsItsOwn(t *testing.T) {
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	_, file := catchUpLeftover(t, ph, cn)
	if err := cn.TaskFiles.CatchUp([]string{file}); err != nil {
		t.Fatal(err)
	}
	if left := plaintest.Must(cn.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Whole()})); len(left) != 0 {
		t.Errorf("the task store's catch-up left %v uncommitted: the hook isn't this content's", left)
	}
}
