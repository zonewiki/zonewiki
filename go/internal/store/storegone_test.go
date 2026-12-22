package store

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/storage"
)

// A store whose folder is empty, or not there, since it was set up (the
// volume mounted there went) is no space without pages: its listing, its
// reads and a write in it are refused, and the other stores answer; back
// in its place it answers again.
func TestAStoreWhoseFolderWentIsUnread(t *testing.T) {
	st := firstWriteStore(t, true)
	for _, key := range []string{"dev", "~/alice/journal"} {
		if _, err := firstWriteLand(t, st, key+"/p.md", "# kept\n"); err != nil {
			t.Fatal(err)
		}
	}
	pages := st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	list := func(in storage.Scope) (n int, err error) {
		err = pages.Names(t.Context(), in, func(string) bool { n++; return true })
		return n, err
	}
	if n, err := list(storage.Whole()); n != 2 || err != nil {
		t.Fatalf("all there: %d pages, %v", n, err)
	}
	dev, away := filepath.Join(st.Cfg.Data, "dev"), filepath.Join(t.TempDir(), "dev")
	if err := os.Rename(dev, away); err != nil {
		t.Fatal(err)
	}
	for _, what := range []string{"dev not there", "dev empty"} {
		if what == "dev empty" {
			if err := os.Mkdir(dev, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		_, err := list(storage.Under("dev"))
		storeWayRefused(t, what+", its listing", err)
		_, err = list(storage.Whole())
		storeWayRefused(t, what+", the whole's", err)
		_, _, err = pages.Read(t.Context(), "dev/p")
		storeWayRefused(t, what+", a read", err)
		_, err = firstWriteLand(t, st, "dev/new.md", "# New\n")
		storeWayRefused(t, what+", a write", err)
		if n, err := list(storage.Under("~/alice/journal")); n != 1 || err != nil {
			t.Errorf("%s: alice's journal has %d pages, %v", what, n, err)
		}
	}
	if err := os.Remove(dev); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(away, dev); err != nil {
		t.Fatal(err)
	}
	if n, err := list(storage.Whole()); n != 2 || err != nil {
		t.Errorf("dev back: %d pages, %v", n, err)
	}
}
