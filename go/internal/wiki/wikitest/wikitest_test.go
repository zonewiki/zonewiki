package wikitest

import (
	"context"
	"testing"
	"zonewiki/internal/store"
)

// ByHand puts a page in the wiki past its operations and takes it out
// again, whichever store keeps it: the wiki's store then reads the text,
// and then no page. OnDiskOnly skips a test only where the wiki is kept
// in another store (store.OpenerInUse(), set under the tag sqlitestore).
func TestByHandPutsAPageInTheWikisStore(t *testing.T) {
	wk := New(t, nil)
	text := "# By hand\n"
	ByHand(t, wk, "notes/hand.md", &text)
	if got, _, err := wk.Access.PageStore().Read(context.Background(), "notes/hand"); err != nil || got != text {
		t.Fatalf("read %q, %v: want %q", got, err, text)
	}
	ByHand(t, wk, "notes/hand.md", nil)
	if _, _, err := wk.Access.PageStore().Read(context.Background(), "notes/hand"); err == nil {
		t.Fatal("a page removed by hand still reads")
	}
	skipped := false
	t.Run("disk", func(t *testing.T) {
		defer func() { skipped = t.Skipped() }()
		OnDiskOnly(t, "a test of OnDiskOnly")
	})
	notYet := false
	t.Run("not yet", func(t *testing.T) {
		defer func() { notYet = t.Skipped() }()
		NotYetOnSQLite(t, "a test of NotYetOnSQLite")
	})
	if notYet != (store.OpenerInUse() != nil) {
		t.Errorf("NotYetOnSQLite skipped %v with another store %v", notYet, store.OpenerInUse() != nil)
	}
	if skipped != (store.OpenerInUse() != nil) {
		t.Errorf("OnDiskOnly skipped %v with another store %v", skipped, store.OpenerInUse() != nil)
	}
}

// LandTexts lands pages and removes one through the wiki's store,
// whichever keeps it: the store then reads the texts, and no page where
// one was removed.
func TestLandTextsLandsThroughTheWikisStore(t *testing.T) {
	wk := New(t, map[string]string{"gone": "# Gone\n"})
	a, b := "# A\n", "# B\n"
	LandTexts(t, wk, "alice", "Save", map[string]*string{"notes/a.md": &a, "notes/b.md": &b, "gone.md": nil})
	for slug, want := range map[string]string{"notes/a": a, "notes/b": b} {
		if got, _, err := wk.Access.PageStore().Read(context.Background(), slug); err != nil || got != want {
			t.Errorf("%s: read %q, %v: want %q", slug, got, err, want)
		}
	}
	if _, _, err := wk.Access.PageStore().Read(context.Background(), "gone"); err == nil {
		t.Error("a page LandTexts removed still reads")
	}
}
