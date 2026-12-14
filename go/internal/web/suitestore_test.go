package web

import (
	"context"
	"io"
	"strings"
	"testing"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// suiteOnSQLite: the wikis of web's tests are kept in the SQLite store
// (store.OpenStore), in the build with the tag sqlitestore
// (suitestore_sqlite_test.go).
var suiteOnSQLite bool

// suiteStoreText: the file at path, in the wiki's folder, as the wiki's
// store holds it: read from the disk on git (wikitest.FileText), from the
// store where the wiki is kept in another (suiteOnSQLite: a page
// through its pages, any other file through its files); "" when it can't
// be read.
func suiteStoreText(t *testing.T, wk *wiki.Wiki, path string) string {
	t.Helper()
	if !suiteOnSQLite {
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
	f, err := wk.TaskFiles.Storage().Open(context.Background(), rel) // the wiki's files, as the task files read them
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
	if !suiteOnSQLite {
		wikitest.WritePageNow(t, wk, slug, text)
		return
	}
	wikitest.ByHand(t, wk, slug+".md", &text)
}
