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

// The host makes no space on a folder of no space's file, in any store:
// on git also while the table of its stores refuses (the folder taken, not
// scanned yet), when they are named as the one "", as a wiki kept whole
// (SQLite) names its own.
func TestNoSpaceIsMadeOnAFolderThereOnEveryStore(t *testing.T) {
	onDeleteStores(t, func(t *testing.T, sqlite bool) {
		if !sqlite {
			wk := addStrayWiki(t, spacesSpacedWikiOn(t, nil, "main"))
			if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, "stray"), 0o755); err != nil {
				t.Fatal(err)
			}
			for _, when := range []string{"the stores listed", "the table refusing"} {
				if _, err := wk.MakeSpaceOnHost("stray", entries(t, wk, "alice:owns")); err == nil {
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
		if _, err := wk.MakeSpaceOnHost("stray", entries(t, wk, "alice:owns")); !spacesRefusedWith(err, refusal.RefusedExists) {
			t.Errorf("made on stray: %v", err)
		}
	})
}
