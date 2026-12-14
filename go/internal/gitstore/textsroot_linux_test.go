package gitstore

import (
	"context"
	"os"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// Texts reads every page through the root it opened once for the walk:
// the wiki's folder renamed away after the walk listed it leaves no page
// unread (a root opened again by its path for each page wouldn't be
// there).
func TestTextsReadsThroughTheRootOpenedOnce(t *testing.T) {
	files := map[string]string{}
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		files[n+".md"] = n
	}
	st := gitstoreWith(t, storagetest.Rules(), files)
	moved := st.root + "-moved"
	read := map[string]string{}
	err := st.Texts(context.Background(), storage.Whole(), func(p storage.PageInfo, text string) bool {
		if len(read) == 0 {
			if err := os.Rename(st.root, moved); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Rename(moved, st.root) })
		}
		read[p.Slug] = text
		return true
	})
	if err != nil || len(read) != len(files) {
		t.Fatalf("read %v, %v; want all %d pages", read, err, len(files))
	}
}
