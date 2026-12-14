package web

import (
	"context"
	"io"
	"strings"
	"testing"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// suiteStoreText: the file at path, in the wiki's folder, as the wiki's
// store holds it: read from the disk on git (wikitest.FileText), from the
// store where the wiki is kept in another (store.OpenStore: a page
// through its pages, any other file through its files); "" when it can't
// be read.
func suiteStoreText(t *testing.T, wk *wiki.Wiki, path string) string {
	t.Helper()
	if store.OpenStore == nil {
		return wikitest.FileText(t, path)
	}
	rel, ok := wk.WikiRel(path)
	if !ok {
		t.Fatalf("%s is no file of the wiki", path)
	}
	if slug, page := strings.CutSuffix(rel, ".md"); page {
		text, _, err := wk.PageStore().Read(context.Background(), slug)
		if err != nil {
			return ""
		}
		return text
	}
	f, err := wk.FileStore().Open(context.Background(), rel)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		return ""
	}
	return string(b)
}

// suiteByHand: text put at path, in the wiki's folder, by a hand outside
// Zonewiki (wikitest.ByHand of its rel).
func suiteByHand(t *testing.T, wk *wiki.Wiki, path, text string) {
	t.Helper()
	rel, ok := wk.WikiRel(path)
	if !ok {
		t.Fatalf("%s is no file of the wiki", path)
	}
	wikitest.ByHand(t, wk, rel, &text)
}

// suitePageNow: the page's text written by hand, at a later mtime each
// time on git (wikitest.WritePageNow), through ByHand where the wiki is
// kept in another store.
func suitePageNow(t *testing.T, wk *wiki.Wiki, slug, text string) {
	t.Helper()
	if store.OpenStore == nil {
		wikitest.WritePageNow(t, wk, slug, text)
		return
	}
	wikitest.ByHand(t, wk, slug+".md", &text)
}
