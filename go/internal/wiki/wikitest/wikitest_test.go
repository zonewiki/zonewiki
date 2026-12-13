package wikitest

import (
	"context"
	"testing"
	"zonewiki/internal/store"
)

// ByHand puts a page in the wiki past its operations and takes it out
// again, whichever store keeps it: the wiki's store then reads the text,
// and then no page. OnDiskOnly skips a test only where the wiki is kept
// in another store (store.OpenStore, set under the tag sqlitestore).
func TestByHandPutsAPageInTheWikisStore(t *testing.T) {
	wk := New(t, nil)
	text := "# By hand\n"
	ByHand(t, wk, "notes/hand.md", &text)
	if got, _, err := wk.PageStore().Read(context.Background(), "notes/hand"); err != nil || got != text {
		t.Fatalf("read %q, %v: want %q", got, err, text)
	}
	ByHand(t, wk, "notes/hand.md", nil)
	if _, _, err := wk.PageStore().Read(context.Background(), "notes/hand"); err == nil {
		t.Fatal("a page removed by hand still reads")
	}
	skipped := false
	t.Run("disk", func(t *testing.T) {
		defer func() { skipped = t.Skipped() }()
		OnDiskOnly(t, "a test of OnDiskOnly")
	})
	if skipped != (store.OpenStore != nil) {
		t.Errorf("OnDiskOnly skipped %v with another store %v", skipped, store.OpenStore != nil)
	}
}
