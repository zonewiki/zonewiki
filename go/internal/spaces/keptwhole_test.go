package spaces

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// A folder of no space's file can become a space's where one store keeps
// the wiki whole (SQLite), and never on git, whose space would have no
// repository there: nor while the table of git's stores refuses (the
// folder taken, not scanned yet), when they are named as the one "", as a
// wiki kept whole names its own.
func TestTakesFoldersIsTheOneStoresOnEveryStore(t *testing.T) {
	onDeleteStores(t, func(t *testing.T, sqlite bool) {
		if !sqlite {
			wk := addStrayWiki(t, spacesSpacedWikiOn(t, nil, "main"))
			if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, "stray"), 0o755); err != nil {
				t.Fatal(err)
			}
			for _, when := range []string{"the stores listed", "the table refusing"} {
				if wk.TakesFolders() {
					t.Errorf("%s: a git wiki takes a folder", when)
				}
				if _, err := wk.MakeSpaceOnHost("stray", entries(t, wk, "alice:owns"), true); err == nil {
					t.Errorf("%s: a space made on stray", when)
				}
				if err := os.WriteFile(filepath.Join(wk.Cfg.Data, filepath.FromSlash(store.FormatFileName)), []byte("4\n"), 0o666); err != nil {
					t.Fatal(err)
				}
				if err := wk.TakeFolder(wk.Cfg); err != nil {
					t.Fatal(err)
				}
			}
			if keys := wk.HistoryKeys(); len(keys) != 1 || keys[0] != storage.StoreKey("") {
				t.Fatalf("the table that refuses names %q, want the one \"\"", keys)
			}
			return
		}
		wk := addStrayWiki(t, spacesOnSQLite(t))
		page := "# P\n"
		spacesSQLiteLand(t, wk, "", layouttest.Space("stray", "page.md"), &page)
		if !wk.TakesFolders() {
			t.Error("a wiki kept whole takes no folder")
		}
		if _, err := wk.MakeSpaceOnHost("stray", entries(t, wk, "alice:owns"), false); !spacesRefusedWith(err, refusal.RefusedExists) {
			t.Errorf("made on stray unasked: %v", err)
		}
		if _, err := wk.MakeSpaceOnHost("stray", entries(t, wk, "alice:owns"), true); err != nil {
			t.Errorf("not made on stray: %v", err)
		}
	})
}
