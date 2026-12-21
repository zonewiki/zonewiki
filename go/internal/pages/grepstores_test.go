package pages

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// grepStoresWiki: a git wiki on SpaceStores (main, alice's home, bob's
// home, each its store and folder) with users alice and bob, its pages
// these rels and texts written on disk.
func grepStoresWiki(t *testing.T, files map[string]string) *Pages {
	t.Helper()
	cn := testPages(t, nil)
	keys := []storage.StoreKey{"main", "~/alice/home", "~/bob/home"}
	for _, k := range keys {
		if err := os.MkdirAll(filepath.Join(cn.Cfg.Data, filepath.FromSlash(string(k))), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for rel, text := range files {
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cn.SplitStores(place.SpaceStores, keys)
	withUsers(t, cn, "alice", "bob")
	cn.Cfg.Caps.History = true
	return cn
}

// On a wiki kept in a store per space the grep is each store's git grep
// (look-ahead, which Go's RE2 refuses, matches), told what the asker
// sees: another user's private page is never a hit, nor read.
func TestGrepOnSpaceStoresIsGitsOverWhatTheAskerSees(t *testing.T) {
	if store.OpenerInUse() != nil {
		t.Skip("the SQLite store keeps a wiki whole, in one store")
	}
	t.Parallel()
	cn := grepStoresWiki(t, map[string]string{
		"main/a.md":                "# A\nneedle!\n",
		"~/alice/home/mine.md":     "needle! hers\n",
		"~/bob/home/secret.md":     "needle! his\n",
		"main/notes/hay.md":        "needle?\n",
		"~/bob/home/deep/other.md": "needle!\n",
	})
	if cn.GrepsWithGo() {
		t.Fatal("a git wiki on SpaceStores greps with Go")
	}
	hits, err := cn.GrepPages(access.AsUser("alice"), "needle(?=!)", false)
	if got := fmt.Sprint(hits); err != nil || got != "[{main/a 2 needle!} {~/alice/home/mine 1 needle! hers}]" {
		t.Errorf("alice's grep: %s, %v", got, err)
	}
	hits, err = cn.GrepPages(access.AsUser("bob"), "NEEDLE(?=! H)", true)
	if got := fmt.Sprint(hits); err != nil || got != "[{~/bob/home/secret 1 needle! his}]" {
		t.Errorf("bob's grep: %s, %v", got, err)
	}
}
