package web

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// The frozen test helpers keep the wiki in its store, whichever this run
// keeps it in (the tagged run: the SQLite store): New's pages and
// ImportOpWiki's home page read through the wiki's store; after GitOn,
// HeadSHA moves with a landing. GitOn makes no repository at the root:
// on git a repository per space, on the SQLite store none (that store
// keeps its own history, and a start of it sets up no git).
func TestWikitestHelpersKeepTheWikiInItsStore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pages := map[string]string{"main/a": "# A\n", "~/alice/home/n": "# N\n"}
	wk := wikitest.New(t, pages)
	wikitest.WithUsers(t, wk, "alice")
	for rel, want := range pages {
		if got, _, err := wk.Access.PageStore().Read(ctx, rel); err != nil || got != want {
			t.Errorf("New's page %s: %q, %v; want %q", rel, got, err, want)
		}
	}
	storetest.GitOn(t, wk.Store)
	if _, err := os.Lstat(filepath.Join(wk.Store.Cfg.Data, ".git")); !os.IsNotExist(err) {
		t.Errorf("GitOn made a repository at the wiki's root (%v)", err)
	}
	before := wikitest.HeadSHA(t, wk, "main")
	b := "# B\n"
	wikitest.LandTexts(t, wk, "alice", "Add b", map[string]*string{"main/b.md": &b})
	if after := wikitest.HeadSHA(t, wk, "main"); after == before {
		t.Errorf("HeadSHA after a landing is still %s", before)
	}
	op := wikitest.ImportOpWiki(t)
	if got, _, err := op.Access.PageStore().Read(ctx, "main/index"); err != nil || got != "# Home\n\nWelcome.\n" {
		t.Errorf("ImportOpWiki's home page: %q, %v", got, err)
	}
}
